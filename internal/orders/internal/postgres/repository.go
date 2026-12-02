// Package postgres é o adaptador de banco do módulo orders (ADR-0008,
// ADR-0009). É o único pacote do módulo com SQL.
package postgres

import (
	"context"
	"errors"
	"fmt"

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
