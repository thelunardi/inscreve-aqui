// Package app contém os casos de uso do módulo registrations (ADR-0008).
package app

import (
	"context"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/registrations/internal/domain"
)

// Repository é a porta de persistência de que os casos de uso precisam.
type Repository interface {
	CreateReserved(ctx context.Context, tx db.Tx, regs []domain.Registration, actor string) ([]domain.Registration, error)
	ListByOrder(ctx context.Context, orderID int64) ([]domain.Registration, error)
}

// Service implementa os casos de uso do módulo registrations.
type Service struct {
	repo Repository
	now  func() time.Time
}

// NewService cria um Service. now fornece o instante atual; em produção, time.Now.
func NewService(repo Repository, now func() time.Time) *Service {
	return &Service{repo: repo, now: now}
}

// Validate verifica os dados dos participantes sem gravar nada, para que o
// checkout falhe antes de abrir a transação.
func (s *Service) Validate(participants []domain.NewParticipant) error {
	_, err := domain.NewRegistrations(0, 0, participants, s.now())
	return err
}

// CreateReserved cria as inscrições reservadas de um pedido, dentro da
// transação tx de quem chama (o checkout do módulo orders).
func (s *Service) CreateReserved(ctx context.Context, tx db.Tx, orderID, eventID int64, participants []domain.NewParticipant, actor string) ([]domain.Registration, error) {
	regs, err := domain.NewRegistrations(orderID, eventID, participants, s.now())
	if err != nil {
		return nil, err
	}
	return s.repo.CreateReserved(ctx, tx, regs, actor)
}

// ListByOrder lista as inscrições de um pedido.
func (s *Service) ListByOrder(ctx context.Context, orderID int64) ([]domain.Registration, error) {
	return s.repo.ListByOrder(ctx, orderID)
}
