// Package postgres é o adaptador de banco do módulo orders (ADR-0008,
// ADR-0009). É o único pacote do módulo com SQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/postgres/sqlcgen"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
)

const constraintCode = "uq_orders_code"

// Repository implementa as portas de app sobre o PostgreSQL.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository cria um Repository sobre pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Insert grava o pedido e a primeira linha do histórico, dentro de tx.
//
// Se já existe um pedido com a mesma chave de idempotência, não grava nada e
// devolve o pedido existente com created == false (ADR-0003). Devolve
// domain.ErrCodeTaken se o código sorteado já estiver em uso; nesse caso a
// transação fica abortada e precisa ser refeita.
func (r *Repository) Insert(ctx context.Context, tx db.Tx, o domain.Order, actor string) (saved domain.Order, created bool, err error) {
	q := sqlcgen.New(db.PgxTx(tx))
	row, err := q.InsertOrder(ctx, sqlcgen.InsertOrderParams{
		Code:           o.Code,
		EventID:        o.EventID,
		BuyerName:      o.Buyer.Name,
		BuyerEmail:     o.Buyer.Email,
		TotalCents:     o.TotalCents,
		IdempotencyKey: o.IdempotencyKey,
		ExpiresAt:      o.ExpiresAt,
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		existing, err := q.GetOrderByIdempotencyKey(ctx, o.IdempotencyKey)
		if err != nil {
			return domain.Order{}, false, fmt.Errorf("get order by idempotency key: %w", err)
		}
		return toOrder(existing), false, nil
	case db.IsUniqueViolation(err, constraintCode):
		return domain.Order{}, false, domain.ErrCodeTaken
	case err != nil:
		return domain.Order{}, false, fmt.Errorf("insert order: %w", err)
	}

	err = q.InsertStatusHistory(ctx, sqlcgen.InsertStatusHistoryParams{
		OrderID:  row.ID,
		ToStatus: row.Status,
		Actor:    actor,
	})
	if err != nil {
		return domain.Order{}, false, fmt.Errorf("insert history of order %d: %w", row.ID, err)
	}
	return toOrder(row), true, nil
}

// GetByCode busca um pedido pelo código público, já normalizado.
func (r *Repository) GetByCode(ctx context.Context, code string) (domain.Order, error) {
	row, err := sqlcgen.New(r.pool).GetOrderByCode(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	if err != nil {
		return domain.Order{}, fmt.Errorf("get order by code: %w", err)
	}
	return toOrder(row), nil
}

// LockNextDue trava, dentro de tx, o próximo pedido aguardando pagamento com
// prazo vencido em now, ignorando os IDs em skip e pedidos travados por
// outras transações. found é false quando não há nenhum.
func (r *Repository) LockNextDue(ctx context.Context, tx db.Tx, now time.Time, skip []int64) (o domain.Order, found bool, err error) {
	if skip == nil {
		skip = []int64{}
	}
	row, err := sqlcgen.New(db.PgxTx(tx)).LockNextDueOrder(ctx, sqlcgen.LockNextDueOrderParams{Now: now, SkipIds: skip})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Order{}, false, nil
	}
	if err != nil {
		return domain.Order{}, false, fmt.Errorf("lock next due order: %w", err)
	}
	return toOrder(row), true, nil
}

// UpdateStatus grava o status de o, que estava em from, e uma linha de
// histórico, dentro de tx.
func (r *Repository) UpdateStatus(ctx context.Context, tx db.Tx, o domain.Order, from domain.Status, actor string) error {
	q := sqlcgen.New(db.PgxTx(tx))
	var paidAt *time.Time
	if !o.PaidAt.IsZero() {
		paidAt = &o.PaidAt
	}
	affected, err := q.UpdateOrderStatus(ctx, sqlcgen.UpdateOrderStatusParams{
		ID:         o.ID,
		Status:     string(o.Status),
		PaidAt:     paidAt,
		FromStatus: string(from),
	})
	if err != nil {
		return fmt.Errorf("update order %d to %s: %w", o.ID, o.Status, err)
	}
	if affected == 0 {
		return fmt.Errorf("update order %d to %s: status is no longer %s", o.ID, o.Status, from)
	}
	fromStatus := string(from)
	err = q.InsertStatusHistory(ctx, sqlcgen.InsertStatusHistoryParams{
		OrderID:    o.ID,
		FromStatus: &fromStatus,
		ToStatus:   string(o.Status),
		Actor:      actor,
	})
	if err != nil {
		return fmt.Errorf("insert history of order %d: %w", o.ID, err)
	}
	return nil
}

func toOrder(row sqlcgen.Order) domain.Order {
	o := domain.Order{
		ID:             row.ID,
		Code:           row.Code,
		EventID:        row.EventID,
		Buyer:          domain.Buyer{Name: row.BuyerName, Email: row.BuyerEmail},
		TotalCents:     row.TotalCents,
		Status:         domain.Status(row.Status),
		IdempotencyKey: row.IdempotencyKey,
		ExpiresAt:      row.ExpiresAt,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
	if row.PaidAt != nil {
		o.PaidAt = *row.PaidAt
	}
	return o
}
