// Package app contém os casos de uso do módulo events (ADR-0008). Depende do
// domínio e de interfaces declaradas aqui; não conhece SQL nem HTTP.
package app

import (
	"context"
	"fmt"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/events/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
)

// Repository é a porta de persistência de que os casos de uso precisam.
// Escritas recebem a transação de quem chama (Unit of Work).
type Repository interface {
	CreateEvent(ctx context.Context, tx db.Tx, e domain.Event) (domain.Event, error)
	GetEvent(ctx context.Context, id int64) (domain.Event, error)
	ListEvents(ctx context.Context) ([]domain.Event, error)
	CreateCategory(ctx context.Context, tx db.Tx, c domain.Category) (domain.Category, error)
	ListCategories(ctx context.Context, eventID int64) ([]domain.Category, error)
	ReserveSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error
	ReleaseSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error
	AllocateBibNumbers(ctx context.Context, tx db.Tx, eventID int64, n int) (int, error)
}

// Transactor abre transações. É satisfeito por *db.Transactor.
type Transactor interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error
}

// EventDetails é um evento com as suas categorias, para exibição.
type EventDetails struct {
	domain.Event
	Categories []domain.Category
}

// Service implementa os casos de uso do módulo events.
type Service struct {
	repo Repository
	tx   Transactor
	now  func() time.Time
}

// NewService cria um Service. now fornece o instante atual; em produção, time.Now.
func NewService(repo Repository, tx Transactor, now func() time.Time) *Service {
	return &Service{repo: repo, tx: tx, now: now}
}

// CreateEvent valida e grava um evento novo.
func (s *Service) CreateEvent(ctx context.Context, p domain.NewEventParams) (domain.Event, error) {
	e, err := domain.NewEvent(p, s.now())
	if err != nil {
		return domain.Event{}, err
	}
	err = s.tx.WithinTx(ctx, func(ctx context.Context, tx db.Tx) error {
		e, err = s.repo.CreateEvent(ctx, tx, e)
		return err
	})
	if err != nil {
		return domain.Event{}, fmt.Errorf("create event: %w", err)
	}
	return e, nil
}

// AddCategory cria uma categoria no evento eventID.
func (s *Service) AddCategory(ctx context.Context, eventID int64, p domain.NewCategoryParams) (domain.Category, error) {
	e, err := s.repo.GetEvent(ctx, eventID)
	if err != nil {
		return domain.Category{}, err
	}
	c, err := e.NewCategory(p, s.now())
	if err != nil {
		return domain.Category{}, err
	}
	err = s.tx.WithinTx(ctx, func(ctx context.Context, tx db.Tx) error {
		c, err = s.repo.CreateCategory(ctx, tx, c)
		return err
	})
	if err != nil {
		return domain.Category{}, fmt.Errorf("add category to event %d: %w", eventID, err)
	}
	return c, nil
}

// GetEvent devolve o evento id com as suas categorias.
func (s *Service) GetEvent(ctx context.Context, id int64) (EventDetails, error) {
	e, err := s.repo.GetEvent(ctx, id)
	if err != nil {
		return EventDetails{}, err
	}
	categories, err := s.repo.ListCategories(ctx, id)
	if err != nil {
		return EventDetails{}, err
	}
	return EventDetails{Event: e, Categories: categories}, nil
}

// ListEvents lista todos os eventos, pela data de início.
func (s *Service) ListEvents(ctx context.Context) ([]domain.Event, error) {
	return s.repo.ListEvents(ctx)
}

// ReserveSlots reserva n vagas na categoria dentro da transação tx de quem
// chama, como a criação de um pedido. Devolve domain.ErrSoldOut se faltarem vagas.
func (s *Service) ReserveSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error {
	if err := domain.ValidateQuantity(n); err != nil {
		return err
	}
	return s.repo.ReserveSlots(ctx, tx, categoryID, n)
}

// ReleaseSlots devolve n vagas à categoria dentro da transação tx de quem
// chama, como a expiração de um pedido.
func (s *Service) ReleaseSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error {
	if err := domain.ValidateQuantity(n); err != nil {
		return err
	}
	return s.repo.ReleaseSlots(ctx, tx, categoryID, n)
}

// AllocateBibNumbers reserva n números de peito consecutivos no evento,
// dentro da transação tx de quem chama, e devolve o primeiro.
func (s *Service) AllocateBibNumbers(ctx context.Context, tx db.Tx, eventID int64, n int) (int, error) {
	if err := domain.ValidateQuantity(n); err != nil {
		return 0, err
	}
	return s.repo.AllocateBibNumbers(ctx, tx, eventID, n)
}
