// Package postgres é o adaptador de banco do módulo events (ADR-0008, ADR-0009).
// É o único pacote do módulo com SQL; os tipos gerados pelo sqlc são
// convertidos em entidades de domínio antes de sair daqui.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thelunardi/inscreve-aqui/internal/events/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/events/internal/postgres/sqlcgen"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
)

// Nomes de restrições do schema traduzidas em erros de domínio.
const (
	constraintCategoryName  = "uq_categories_event_name"
	constraintCategoryEvent = "categories_event_id_fkey"
)

// Repository implementa as portas de app sobre o PostgreSQL.
// Escritas recebem a transação de quem chama; leituras usam o pool.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository cria um Repository sobre pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) read() *sqlcgen.Queries { return sqlcgen.New(r.pool) }

func write(tx db.Tx) *sqlcgen.Queries { return sqlcgen.New(db.PgxTx(tx)) }

// CreateEvent grava e e devolve o evento com ID e data de criação.
func (r *Repository) CreateEvent(ctx context.Context, tx db.Tx, e domain.Event) (domain.Event, error) {
	row, err := write(tx).CreateEvent(ctx, sqlcgen.CreateEventParams{
		Name:        e.Name,
		Description: e.Description,
		Location:    e.Location,
		StartsAt:    e.StartsAt,
		Timezone:    e.Timezone,
	})
	if err != nil {
		return domain.Event{}, fmt.Errorf("create event: %w", err)
	}
	return toEvent(row), nil
}

// GetEvent busca um evento pelo ID.
func (r *Repository) GetEvent(ctx context.Context, id int64) (domain.Event, error) {
	row, err := r.read().GetEvent(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Event{}, domain.ErrEventNotFound
	}
	if err != nil {
		return domain.Event{}, fmt.Errorf("get event %d: %w", id, err)
	}
	return toEvent(row), nil
}

// ListEvents lista todos os eventos, pela data de início.
func (r *Repository) ListEvents(ctx context.Context) ([]domain.Event, error) {
	rows, err := r.read().ListEvents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	events := make([]domain.Event, len(rows))
	for i, row := range rows {
		events[i] = toEvent(row)
	}
	return events, nil
}

// CreateCategory grava c e devolve a categoria com ID e data de criação.
func (r *Repository) CreateCategory(ctx context.Context, tx db.Tx, c domain.Category) (domain.Category, error) {
	row, err := write(tx).CreateCategory(ctx, sqlcgen.CreateCategoryParams{
		EventID:    c.EventID,
		Name:       c.Name,
		PriceCents: c.PriceCents,
		Capacity:   int32(c.Capacity),
	})
	switch {
	case db.IsUniqueViolation(err, constraintCategoryName):
		return domain.Category{}, domain.ErrCategoryNameTaken
	case db.IsForeignKeyViolation(err, constraintCategoryEvent):
		return domain.Category{}, domain.ErrEventNotFound
	case err != nil:
		return domain.Category{}, fmt.Errorf("create category for event %d: %w", c.EventID, err)
	}
	return toCategory(row), nil
}

// ListCategories lista as categorias de um evento, em ordem de criação.
func (r *Repository) ListCategories(ctx context.Context, eventID int64) ([]domain.Category, error) {
	rows, err := r.read().ListCategoriesByEvent(ctx, eventID)
	if err != nil {
		return nil, fmt.Errorf("list categories of event %d: %w", eventID, err)
	}
	categories := make([]domain.Category, len(rows))
	for i, row := range rows {
		categories[i] = toCategory(row)
	}
	return categories, nil
}

// ReserveSlots reserva n vagas na categoria com o UPDATE atômico do ADR-0004.
// Devolve ErrSoldOut se não houver vagas suficientes.
func (r *Repository) ReserveSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error {
	q := write(tx)
	affected, err := q.ReserveSlots(ctx, sqlcgen.ReserveSlotsParams{ID: categoryID, Quantity: int32(n)})
	if err != nil {
		return fmt.Errorf("reserve %d slots in category %d: %w", n, categoryID, err)
	}
	if affected == 0 {
		return categoryMissingOr(ctx, q, categoryID, domain.ErrSoldOut)
	}
	return nil
}

// ReleaseSlots devolve n vagas à categoria, ex.: quando um pedido expira.
func (r *Repository) ReleaseSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error {
	q := write(tx)
	affected, err := q.ReleaseSlots(ctx, sqlcgen.ReleaseSlotsParams{ID: categoryID, Quantity: int32(n)})
	if err != nil {
		return fmt.Errorf("release %d slots in category %d: %w", n, categoryID, err)
	}
	if affected == 0 {
		// Liberar mais vagas do que as ocupadas é um erro de programação,
		// não uma situação de negócio.
		return categoryMissingOr(ctx, q, categoryID,
			fmt.Errorf("release %d slots in category %d: more than taken", n, categoryID))
	}
	return nil
}

// AllocateBibNumbers reserva n números de peito consecutivos no evento e
// devolve o primeiro. O contador só aumenta, então números nunca se repetem.
func (r *Repository) AllocateBibNumbers(ctx context.Context, tx db.Tx, eventID int64, n int) (int, error) {
	last, err := write(tx).AllocateBibNumbers(ctx, sqlcgen.AllocateBibNumbersParams{ID: eventID, Quantity: int32(n)})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrEventNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("allocate %d bib numbers in event %d: %w", n, eventID, err)
	}
	return int(last) - n + 1, nil
}

// categoryMissingOr devolve ErrCategoryNotFound se a categoria não existe e
// otherwise caso contrário. Usado quando um UPDATE condicional não afeta linhas.
func categoryMissingOr(ctx context.Context, q *sqlcgen.Queries, categoryID int64, otherwise error) error {
	exists, err := q.CategoryExists(ctx, categoryID)
	if err != nil {
		return fmt.Errorf("check category %d: %w", categoryID, err)
	}
	if !exists {
		return domain.ErrCategoryNotFound
	}
	return otherwise
}

func toEvent(row sqlcgen.Event) domain.Event {
	return domain.Event{
		ID:          row.ID,
		Name:        row.Name,
		Description: row.Description,
		Location:    row.Location,
		StartsAt:    row.StartsAt,
		Timezone:    row.Timezone,
		CreatedAt:   row.CreatedAt,
	}
}

func toCategory(row sqlcgen.Category) domain.Category {
	return domain.Category{
		ID:         row.ID,
		EventID:    row.EventID,
		Name:       row.Name,
		PriceCents: row.PriceCents,
		Capacity:   int(row.Capacity),
		SlotsTaken: int(row.SlotsTaken),
		CreatedAt:  row.CreatedAt,
	}
}
