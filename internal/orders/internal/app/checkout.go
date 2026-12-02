// Package app contém os casos de uso do módulo orders (ADR-0008). O checkout
// orquestra os módulos events e registrations pela API pública deles, em uma
// única transação.
package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/events"
	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/registrations"
)

// ActorBuyer identifica, no histórico, mudanças causadas pelo comprador.
const ActorBuyer = "buyer"

// maxCodeAttempts limita as tentativas quando o código sorteado já existe.
const maxCodeAttempts = 3

// Repository é a porta de persistência de pedidos.
type Repository interface {
	Insert(ctx context.Context, tx db.Tx, o domain.Order, actor string) (saved domain.Order, created bool, err error)
	GetByCode(ctx context.Context, code string) (domain.Order, error)
	LockNextDue(ctx context.Context, tx db.Tx, now time.Time, skip []int64) (o domain.Order, found bool, err error)
	UpdateStatus(ctx context.Context, tx db.Tx, o domain.Order, from domain.Status, actor string) error
}

// Events é o que o checkout usa do módulo events. É satisfeito por *events.Module.
type Events interface {
	GetEvent(ctx context.Context, id int64) (events.EventDetails, error)
	ReserveSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error
	ReleaseSlots(ctx context.Context, tx db.Tx, categoryID int64, n int) error
}

// Registrations é o que o checkout usa do módulo registrations. É satisfeito
// por *registrations.Module.
type Registrations interface {
	Validate(participants []registrations.NewParticipant) error
	CreateReserved(ctx context.Context, tx db.Tx, orderID, eventID int64, participants []registrations.NewParticipant, actor string) ([]registrations.Registration, error)
	ListByOrder(ctx context.Context, orderID int64) ([]registrations.Registration, error)
	ListByOrderInTx(ctx context.Context, tx db.Tx, orderID int64) ([]registrations.Registration, error)
	CancelByOrder(ctx context.Context, tx db.Tx, orderID int64, actor string) ([]registrations.Registration, error)
}

// Transactor abre transações. É satisfeito por *db.Transactor.
type Transactor interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error
}

// PlaceOrderParams são os dados enviados no checkout.
type PlaceOrderParams struct {
	EventID int64
	Buyer   domain.Buyer
	// IdempotencyKey é gerada pelo frontend a cada tentativa de checkout.
	IdempotencyKey string
	Participants   []registrations.NewParticipant
}

// OrderDetails é um pedido com as suas inscrições, para o comprovante.
type OrderDetails struct {
	domain.Order
	Registrations []registrations.Registration
}

// Service implementa os casos de uso do módulo orders.
type Service struct {
	repo          Repository
	events        Events
	registrations Registrations
	tx            Transactor
	now           func() time.Time
	newCode       func() (string, error)
}

// NewService cria um Service. now fornece o instante atual e newCode sorteia
// códigos de pedido; em produção, time.Now e domain.NewCode.
func NewService(repo Repository, ev Events, regs Registrations, tx Transactor, now func() time.Time, newCode func() (string, error)) *Service {
	return &Service{repo: repo, events: ev, registrations: regs, tx: tx, now: now, newCode: newCode}
}

// PlaceOrder é o checkout: cria o pedido, reserva as vagas e cria as
// inscrições reservadas em uma única transação. Se qualquer passo falhar,
// nada é gravado.
//
// Repetir a chamada com a mesma chave de idempotência devolve o pedido já
// criado, sem reservar vagas de novo, mesmo que os dados sejam diferentes.
func (s *Service) PlaceOrder(ctx context.Context, p PlaceOrderParams) (OrderDetails, error) {
	// Validações sem banco primeiro: um formulário inválido não abre transação.
	if err := s.registrations.Validate(p.Participants); err != nil {
		return OrderDetails{}, err
	}
	ev, err := s.events.GetEvent(ctx, p.EventID)
	if err != nil {
		return OrderDetails{}, err
	}
	now := s.now()
	if ev.HasStarted(now) {
		return OrderDetails{}, domain.ErrEventClosed
	}
	prices, err := itemPrices(ev, p.Participants)
	if err != nil {
		return OrderDetails{}, err
	}

	for attempt := 1; ; attempt++ {
		code, err := s.newCode()
		if err != nil {
			return OrderDetails{}, fmt.Errorf("generate order code: %w", err)
		}
		order, err := domain.NewOrder(domain.NewOrderParams{
			EventID:        p.EventID,
			Buyer:          p.Buyer,
			IdempotencyKey: p.IdempotencyKey,
			ItemPrices:     prices,
		}, code, now)
		if err != nil {
			return OrderDetails{}, err
		}

		details, err := s.placeInTx(ctx, order, p.Participants)
		if errors.Is(err, domain.ErrCodeTaken) && attempt < maxCodeAttempts {
			continue
		}
		return details, err
	}
}

func (s *Service) placeInTx(ctx context.Context, order domain.Order, participants []registrations.NewParticipant) (OrderDetails, error) {
	var details OrderDetails
	var created bool
	err := s.tx.WithinTx(ctx, func(ctx context.Context, tx db.Tx) error {
		saved, isNew, err := s.repo.Insert(ctx, tx, order, ActorBuyer)
		if err != nil {
			return err
		}
		details.Order, created = saved, isNew
		if !created {
			// Reenvio: o pedido e as inscrições já existem.
			return nil
		}

		categoryIDs := make([]int64, len(participants))
		for i, p := range participants {
			categoryIDs[i] = p.CategoryID
		}
		for _, r := range slotRequests(categoryIDs) {
			if err := s.events.ReserveSlots(ctx, tx, r.categoryID, r.quantity); err != nil {
				return err
			}
		}

		details.Registrations, err = s.registrations.CreateReserved(ctx, tx, saved.ID, saved.EventID, participants, ActorBuyer)
		return err
	})
	if err != nil {
		return OrderDetails{}, err
	}
	if !created {
		if details.Registrations, err = s.registrations.ListByOrder(ctx, details.ID); err != nil {
			return OrderDetails{}, err
		}
	}
	return details, nil
}

// GetOrderByCode devolve o pedido com as suas inscrições, para o comprovante.
func (s *Service) GetOrderByCode(ctx context.Context, code string) (OrderDetails, error) {
	normalized, err := domain.NormalizeCode(code)
	if err != nil {
		return OrderDetails{}, domain.ErrOrderNotFound
	}
	order, err := s.repo.GetByCode(ctx, normalized)
	if err != nil {
		return OrderDetails{}, err
	}
	regs, err := s.registrations.ListByOrder(ctx, order.ID)
	if err != nil {
		return OrderDetails{}, err
	}
	return OrderDetails{Order: order, Registrations: regs}, nil
}

// itemPrices devolve o preço da categoria de cada participante, verificando
// que todas pertencem ao evento.
func itemPrices(ev events.EventDetails, participants []registrations.NewParticipant) ([]int64, error) {
	priceByCategory := make(map[int64]int64, len(ev.Categories))
	for _, c := range ev.Categories {
		priceByCategory[c.ID] = c.PriceCents
	}
	prices := make([]int64, len(participants))
	for i, p := range participants {
		price, ok := priceByCategory[p.CategoryID]
		if !ok {
			return nil, &registrations.ParticipantError{Index: i, Err: domain.ErrCategoryNotInEvent}
		}
		prices[i] = price
	}
	return prices, nil
}

type slotRequest struct {
	categoryID int64
	quantity   int
}

// slotRequests conta as vagas por categoria (uma por item de categoryIDs) e as
// devolve em ordem crescente de ID de categoria.
//
// Toda operação que trava categorias (reserva no checkout, devolução na
// expiração) usa esta ordem. A ordem fixa evita deadlock: sem ela, um pedido
// que trava as categorias A e B e outro que trava B e A podem ficar cada um
// esperando o lock do outro.
func slotRequests(categoryIDs []int64) []slotRequest {
	counts := make(map[int64]int)
	for _, id := range categoryIDs {
		counts[id]++
	}
	ids := make([]int64, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	requests := make([]slotRequest, len(ids))
	for i, id := range ids {
		requests[i] = slotRequest{categoryID: id, quantity: counts[id]}
	}
	return requests
}
