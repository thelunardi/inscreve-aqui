// Package postgres é o adaptador de banco do módulo registrations (ADR-0008,
// ADR-0009). É o único pacote do módulo com SQL.
package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/registrations/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/registrations/internal/postgres/sqlcgen"
)

// Nomes de restrições do schema traduzidas em erros de domínio.
const (
	constraintEventCPF = "uq_registrations_event_cpf"
	constraintCategory = "fk_registrations_category"
)

// Repository implementa as portas de app sobre o PostgreSQL.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository cria um Repository sobre pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// CreateReserved grava as inscrições e uma linha de histórico para cada uma,
// dentro de tx. As inserções são feitas uma a uma para que um CPF já inscrito
// seja reportado com a posição do participante, sem expor o número.
func (r *Repository) CreateReserved(ctx context.Context, tx db.Tx, regs []domain.Registration, actor string) ([]domain.Registration, error) {
	q := sqlcgen.New(db.PgxTx(tx))
	created := make([]domain.Registration, len(regs))
	for i, reg := range regs {
		row, err := q.CreateRegistration(ctx, sqlcgen.CreateRegistrationParams{
			OrderID:    reg.OrderID,
			EventID:    reg.EventID,
			CategoryID: reg.CategoryID,
			Name:       reg.Name,
			Cpf:        reg.CPF.Digits(),
			BirthDate:  reg.BirthDate,
			ShirtSize:  nullable(reg.ShirtSize),
		})
		switch {
		case db.IsUniqueViolation(err, constraintEventCPF):
			return nil, &domain.ParticipantError{Index: i, Err: domain.ErrCPFAlreadyRegistered}
		case db.IsForeignKeyViolation(err, constraintCategory):
			// A categoria não existe ou é de outro evento.
			return nil, &domain.ParticipantError{Index: i, Err: domain.ErrInvalidCategory}
		case err != nil:
			return nil, fmt.Errorf("create registration %d of order %d: %w", i+1, reg.OrderID, err)
		}

		err = q.InsertStatusHistory(ctx, sqlcgen.InsertStatusHistoryParams{
			RegistrationID: row.ID,
			ToStatus:       row.Status,
			Actor:          actor,
		})
		if err != nil {
			return nil, fmt.Errorf("insert history of registration %d: %w", row.ID, err)
		}

		if created[i], err = toRegistration(row); err != nil {
			return nil, err
		}
	}
	return created, nil
}

// ListByOrder lista as inscrições de um pedido, na ordem em que foram criadas.
func (r *Repository) ListByOrder(ctx context.Context, orderID int64) ([]domain.Registration, error) {
	return listByOrder(ctx, sqlcgen.New(r.pool), orderID)
}

// ListByOrderInTx é como ListByOrder, mas lê dentro de tx. Quem está em uma
// transação deve usar esta versão: pedir uma segunda conexão ao pool enquanto
// segura a da transação pode esgotar o pool e travar todas as transações.
func (r *Repository) ListByOrderInTx(ctx context.Context, tx db.Tx, orderID int64) ([]domain.Registration, error) {
	return listByOrder(ctx, sqlcgen.New(db.PgxTx(tx)), orderID)
}

func listByOrder(ctx context.Context, q *sqlcgen.Queries, orderID int64) ([]domain.Registration, error) {
	rows, err := q.ListRegistrationsByOrder(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("list registrations of order %d: %w", orderID, err)
	}
	regs := make([]domain.Registration, len(rows))
	for i, row := range rows {
		if regs[i], err = toRegistration(row); err != nil {
			return nil, err
		}
	}
	return regs, nil
}

// LockByOrder busca e trava as inscrições de um pedido até o fim de tx.
func (r *Repository) LockByOrder(ctx context.Context, tx db.Tx, orderID int64) ([]domain.Registration, error) {
	rows, err := sqlcgen.New(db.PgxTx(tx)).LockRegistrationsByOrder(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("lock registrations of order %d: %w", orderID, err)
	}
	regs := make([]domain.Registration, len(rows))
	for i, row := range rows {
		if regs[i], err = toRegistration(row); err != nil {
			return nil, err
		}
	}
	return regs, nil
}

// UpdateStatus grava o status e o número de peito de reg, que estava em from,
// e uma linha de histórico, dentro de tx.
func (r *Repository) UpdateStatus(ctx context.Context, tx db.Tx, reg domain.Registration, from domain.Status, actor string) error {
	q := sqlcgen.New(db.PgxTx(tx))
	var bib *int32
	if reg.BibNumber > 0 {
		b := int32(reg.BibNumber)
		bib = &b
	}
	affected, err := q.UpdateRegistrationStatus(ctx, sqlcgen.UpdateRegistrationStatusParams{
		ID:         reg.ID,
		Status:     string(reg.Status),
		BibNumber:  bib,
		FromStatus: string(from),
	})
	if err != nil {
		return fmt.Errorf("update registration %d to %s: %w", reg.ID, reg.Status, err)
	}
	if affected == 0 {
		return fmt.Errorf("update registration %d to %s: status is no longer %s", reg.ID, reg.Status, from)
	}
	fromStatus := string(from)
	err = q.InsertStatusHistory(ctx, sqlcgen.InsertStatusHistoryParams{
		RegistrationID: reg.ID,
		FromStatus:     &fromStatus,
		ToStatus:       string(reg.Status),
		Actor:          actor,
	})
	if err != nil {
		return fmt.Errorf("insert history of registration %d: %w", reg.ID, err)
	}
	return nil
}

func toRegistration(row sqlcgen.Registration) (domain.Registration, error) {
	cpf, err := domain.ParseCPF(row.Cpf)
	if err != nil {
		// Não inclui o valor: CPF é dado pessoal.
		return domain.Registration{}, fmt.Errorf("registration %d has an invalid cpf in the database", row.ID)
	}
	reg := domain.Registration{
		ID:         row.ID,
		OrderID:    row.OrderID,
		EventID:    row.EventID,
		CategoryID: row.CategoryID,
		Name:       row.Name,
		CPF:        cpf,
		BirthDate:  row.BirthDate,
		Status:     domain.Status(row.Status),
		CreatedAt:  row.CreatedAt,
		UpdatedAt:  row.UpdatedAt,
	}
	if row.ShirtSize != nil {
		reg.ShirtSize = *row.ShirtSize
	}
	if row.BibNumber != nil {
		reg.BibNumber = int(*row.BibNumber)
	}
	return reg, nil
}

// nullable converte texto vazio em NULL.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
