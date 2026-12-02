// Package orders é a API pública do módulo de pedidos.
//
// Um pedido é a transação de compra (ADR-0002). O checkout cria o pedido,
// reserva as vagas no módulo events e cria as inscrições no módulo
// registrations em uma única transação. Este módulo é o único dono das tabelas
// orders e order_status_history (ADR-0011).
package orders

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thelunardi/inscreve-aqui/internal/events"
	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/app"
	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/postgres"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/registrations"
)

// Tipos expostos, apelidos dos tipos de domínio e de app (ADR-0008).
type (
	Order            = domain.Order
	Buyer            = domain.Buyer
	Status           = domain.Status
	PlaceOrderParams = app.PlaceOrderParams
	OrderDetails     = app.OrderDetails
	ExpireResult     = app.ExpireResult
)

// Status de pedido.
const (
	StatusAwaitingPayment = domain.StatusAwaitingPayment
	StatusPaid            = domain.StatusPaid
	StatusExpired         = domain.StatusExpired
)

// Limites do checkout.
const (
	ReservationTTL  = domain.ReservationTTL
	MaxParticipants = domain.MaxParticipants
)

// Erros expostos, comparáveis com errors.Is. O checkout também devolve erros
// dos módulos events (ex.: events.ErrEventNotFound, events.ErrSoldOut) e
// registrations (ex.: registrations.ErrCPFAlreadyRegistered, dentro de um
// *registrations.ParticipantError).
var (
	ErrInvalidBuyerName      = domain.ErrInvalidBuyerName
	ErrInvalidBuyerEmail     = domain.ErrInvalidBuyerEmail
	ErrInvalidIdempotencyKey = domain.ErrInvalidIdempotencyKey
	ErrNoParticipants        = domain.ErrNoParticipants
	ErrTooManyParticipants   = domain.ErrTooManyParticipants
	ErrOrderNotFound         = domain.ErrOrderNotFound
	ErrEventClosed           = domain.ErrEventClosed
	ErrCategoryNotInEvent    = domain.ErrCategoryNotInEvent
)

// Module é a fachada do módulo orders.
type Module struct {
	svc *app.Service
}

// New monta o módulo sobre pool, usando os módulos events e registrations.
func New(pool *pgxpool.Pool, ev *events.Module, regs *registrations.Module) *Module {
	return &Module{svc: app.NewService(
		postgres.NewRepository(pool), ev, regs, db.NewTransactor(pool), time.Now, domain.NewCode,
	)}
}

// PlaceOrder é o checkout. Veja app.Service.PlaceOrder.
func (m *Module) PlaceOrder(ctx context.Context, p PlaceOrderParams) (OrderDetails, error) {
	return m.svc.PlaceOrder(ctx, p)
}

// GetOrderByCode devolve o pedido e as suas inscrições pelo código do
// comprovante. Aceita o código em minúsculas e sem hífen.
func (m *Module) GetOrderByCode(ctx context.Context, code string) (OrderDetails, error) {
	return m.svc.GetOrderByCode(ctx, code)
}

// ExpireDue expira até limit pedidos não pagos com prazo vencido, devolvendo
// as vagas e cancelando as inscrições. Seguro para vários workers ao mesmo
// tempo. Veja app.Service.ExpireDue.
func (m *Module) ExpireDue(ctx context.Context, limit int) (ExpireResult, error) {
	return m.svc.ExpireDue(ctx, limit)
}
