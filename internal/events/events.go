// Package events é a API pública do módulo de eventos e categorias.
//
// Outros módulos e os comandos em cmd/ só importam este pacote; o restante do
// módulo fica em internal/ e o compilador impede o acesso (ADR-0008).
// Este módulo é o único dono das tabelas events e categories (ADR-0011).
package events

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thelunardi/inscreve-aqui/internal/events/internal/app"
	"github.com/thelunardi/inscreve-aqui/internal/events/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/events/internal/postgres"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
)

// Tipos expostos. São apelidos dos tipos de domínio, sem conversão (ADR-0008).
type (
	Event             = domain.Event
	Category          = domain.Category
	NewEventParams    = domain.NewEventParams
	NewCategoryParams = domain.NewCategoryParams
	EventDetails      = app.EventDetails
)

// Erros expostos, comparáveis com errors.Is.
var (
	ErrInvalidName         = domain.ErrInvalidName
	ErrInvalidLocation     = domain.ErrInvalidLocation
	ErrInvalidDescription  = domain.ErrInvalidDescription
	ErrInvalidTimezone     = domain.ErrInvalidTimezone
	ErrStartsInPast        = domain.ErrStartsInPast
	ErrEventAlreadyStarted = domain.ErrEventAlreadyStarted
	ErrEventNotFound       = domain.ErrEventNotFound
	ErrInvalidCategoryName = domain.ErrInvalidCategoryName
	ErrInvalidPrice        = domain.ErrInvalidPrice
	ErrInvalidCapacity     = domain.ErrInvalidCapacity
	ErrCategoryNameTaken   = domain.ErrCategoryNameTaken
	ErrCategoryNotFound    = domain.ErrCategoryNotFound
	ErrInvalidQuantity     = domain.ErrInvalidQuantity
	ErrSoldOut             = domain.ErrSoldOut
)

// Module é a fachada do módulo events.
type Module struct {
	svc *app.Service
}

// New monta o módulo sobre pool.
func New(pool *pgxpool.Pool) *Module {
	return &Module{
		svc: app.NewService(postgres.NewRepository(pool), db.NewTransactor(pool), time.Now),
	}
}

// CreateEvent cria um evento.
func (m *Module) CreateEvent(ctx context.Context, p NewEventParams) (Event, error) {
	return m.svc.CreateEvent(ctx, p)
}

// AddCategory cria uma categoria no evento eventID.
func (m *Module) AddCategory(ctx context.Context, eventID int64, p NewCategoryParams) (Category, error) {
	return m.svc.AddCategory(ctx, eventID, p)
}

// GetEvent devolve um evento com as suas categorias.
func (m *Module) GetEvent(ctx context.Context, id int64) (EventDetails, error) {
	return m.svc.GetEvent(ctx, id)
}

// ListEvents lista todos os eventos, pela data de início.
func (m *Module) ListEvents(ctx context.Context) ([]Event, error) {
	return m.svc.ListEvents(ctx)
}

// ReserveSlots reserva n vagas na categoria, dentro da transação tx de quem
// chama (ADR-0004). Devolve ErrSoldOut se faltarem vagas.
func (m *Module) ReserveSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error {
	return m.svc.ReserveSlots(ctx, tx, categoryID, n)
}

// ReleaseSlots devolve n vagas à categoria, dentro da transação tx de quem chama.
func (m *Module) ReleaseSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error {
	return m.svc.ReleaseSlots(ctx, tx, categoryID, n)
}

// AllocateBibNumbers reserva n números de peito consecutivos no evento,
// dentro da transação tx de quem chama, e devolve o primeiro.
func (m *Module) AllocateBibNumbers(ctx context.Context, tx db.Tx, eventID int64, n int) (int, error) {
	return m.svc.AllocateBibNumbers(ctx, tx, eventID, n)
}
