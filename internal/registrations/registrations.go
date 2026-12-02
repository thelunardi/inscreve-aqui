// Package registrations é a API pública do módulo de inscrições.
//
// Uma inscrição é uma pessoa em um evento (ADR-0002). Este módulo é o único
// dono das tabelas registrations e registration_status_history (ADR-0011) e
// não depende de outros módulos: recebe os IDs de pedido e evento de quem chama.
package registrations

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/registrations/internal/app"
	"github.com/thelunardi/inscreve-aqui/internal/registrations/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/registrations/internal/postgres"
)

// Tipos expostos, apelidos dos tipos de domínio (ADR-0008).
type (
	Registration     = domain.Registration
	NewParticipant   = domain.NewParticipant
	Status           = domain.Status
	CPF              = domain.CPF
	ParticipantError = domain.ParticipantError
)

// Status de inscrição.
const (
	StatusReserved  = domain.StatusReserved
	StatusConfirmed = domain.StatusConfirmed
	StatusCanceled  = domain.StatusCanceled
)

// ShirtSizes são os tamanhos de camiseta aceitos.
var ShirtSizes = domain.ShirtSizes

// Erros expostos, comparáveis com errors.Is. Erros de um participante vêm em
// um *ParticipantError, que indica a posição dele no pedido.
var (
	ErrNoParticipants         = domain.ErrNoParticipants
	ErrInvalidParticipantName = domain.ErrInvalidParticipantName
	ErrInvalidCPF             = domain.ErrInvalidCPF
	ErrInvalidBirthDate       = domain.ErrInvalidBirthDate
	ErrInvalidShirtSize       = domain.ErrInvalidShirtSize
	ErrInvalidCategory        = domain.ErrInvalidCategory
	ErrDuplicateCPFInOrder    = domain.ErrDuplicateCPFInOrder
	ErrCPFAlreadyRegistered   = domain.ErrCPFAlreadyRegistered
	ErrInvalidTransition      = domain.ErrInvalidTransition
)

// Module é a fachada do módulo registrations.
type Module struct {
	svc *app.Service
}

// New monta o módulo sobre pool.
func New(pool *pgxpool.Pool) *Module {
	return &Module{svc: app.NewService(postgres.NewRepository(pool), time.Now)}
}

// Validate verifica os dados dos participantes sem gravar nada.
func (m *Module) Validate(participants []NewParticipant) error {
	return m.svc.Validate(participants)
}

// CreateReserved cria as inscrições reservadas de um pedido, dentro da
// transação tx de quem chama. actor identifica quem causou a criação (ex.: "buyer").
func (m *Module) CreateReserved(ctx context.Context, tx db.Tx, orderID, eventID int64, participants []NewParticipant, actor string) ([]Registration, error) {
	return m.svc.CreateReserved(ctx, tx, orderID, eventID, participants, actor)
}

// ListByOrder lista as inscrições de um pedido.
func (m *Module) ListByOrder(ctx context.Context, orderID int64) ([]Registration, error) {
	return m.svc.ListByOrder(ctx, orderID)
}

// ListByOrderInTx lista as inscrições de um pedido dentro da transação tx de
// quem chama. Dentro de uma transação, use esta versão em vez de ListByOrder.
func (m *Module) ListByOrderInTx(ctx context.Context, tx db.Tx, orderID int64) ([]Registration, error) {
	return m.svc.ListByOrderInTx(ctx, tx, orderID)
}

// CancelByOrder cancela as inscrições reservadas de um pedido, dentro da
// transação tx de quem chama, e devolve as que foram canceladas.
func (m *Module) CancelByOrder(ctx context.Context, tx db.Tx, orderID int64, actor string) ([]Registration, error) {
	return m.svc.CancelByOrder(ctx, tx, orderID, actor)
}
