package orders_test

// Testes do checkout pela API pública, contra um PostgreSQL real.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thelunardi/inscreve-aqui/internal/events"
	"github.com/thelunardi/inscreve-aqui/internal/orders"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db/dbtest"
	"github.com/thelunardi/inscreve-aqui/internal/platform/fake"
	"github.com/thelunardi/inscreve-aqui/internal/registrations"
)

type fixture struct {
	pool    *pgxpool.Pool
	events  *events.Module
	orders  *orders.Module
	eventID int64
}

func setup(t *testing.T) fixture {
	t.Helper()
	pool := dbtest.New(t)
	ev := events.New(pool)
	e, err := ev.CreateEvent(context.Background(), events.NewEventParams{
		Name: "Pedal Teste", Location: "Cidade Teste", StartsAt: time.Now().Add(30 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	return fixture{pool: pool, events: ev, orders: orders.New(pool, ev, registrations.New(pool)), eventID: e.ID}
}

func (f fixture) category(t *testing.T, name string, priceCents int64, capacity int) int64 {
	t.Helper()
	c, err := f.events.AddCategory(context.Background(), f.eventID, events.NewCategoryParams{Name: name, PriceCents: priceCents, Capacity: capacity})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func participant(n int, categoryID int64) registrations.NewParticipant {
	return registrations.NewParticipant{
		CategoryID: categoryID,
		Name:       fmt.Sprintf("Participante %d", n),
		CPF:        fake.CPF(n),
		BirthDate:  time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func key(n int) string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
}

func (f fixture) place(keyN int, participants ...registrations.NewParticipant) (orders.OrderDetails, error) {
	return f.orders.PlaceOrder(context.Background(), orders.PlaceOrderParams{
		EventID:        f.eventID,
		Buyer:          orders.Buyer{Name: "Comprador Teste", Email: "comprador@example.com"},
		IdempotencyKey: key(keyN),
		Participants:   participants,
	})
}

func (f fixture) slotsTaken(t *testing.T, categoryID int64) int {
	t.Helper()
	details, err := f.events.GetEvent(context.Background(), f.eventID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range details.Categories {
		if c.ID == categoryID {
			return c.SlotsTaken
		}
	}
	t.Fatalf("category %d not found", categoryID)
	return 0
}

func (f fixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPlaceOrder(t *testing.T) {
	t.Parallel()
	f := setup(t)
	short := f.category(t, "40 km", 9000, 10)
	long := f.category(t, "80 km", 12000, 10)

	got, err := f.place(1, participant(1, short), participant(2, long), participant(3, short))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != orders.StatusAwaitingPayment || got.TotalCents != 30000 || len(got.Registrations) != 3 {
		t.Fatalf("order = %+v", got.Order)
	}
	if f.slotsTaken(t, short) != 2 || f.slotsTaken(t, long) != 1 {
		t.Fatalf("slots taken: short = %d, long = %d, want 2 and 1", f.slotsTaken(t, short), f.slotsTaken(t, long))
	}
	if n := f.count(t, `SELECT count(*) FROM order_status_history WHERE order_id = $1 AND to_status = 'awaiting_payment' AND actor = 'buyer'`, got.ID); n != 1 {
		t.Fatalf("order history rows = %d, want 1", n)
	}

	receipt, err := f.orders.GetOrderByCode(context.Background(), strings.ToLower(strings.ReplaceAll(got.Code, "-", "")))
	if err != nil {
		t.Fatal(err)
	}
	if receipt.ID != got.ID || len(receipt.Registrations) != 3 {
		t.Fatalf("receipt = %+v", receipt.Order)
	}
	if _, err := f.orders.GetOrderByCode(context.Background(), "ZZZZ-ZZZZ"); !errors.Is(err, orders.ErrOrderNotFound) {
		t.Fatalf("unknown code: err = %v, want %v", err, orders.ErrOrderNotFound)
	}
}

func TestResubmitReturnsSameOrder(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 10)

	first, err := f.place(1, participant(1, cat), participant(2, cat))
	if err != nil {
		t.Fatal(err)
	}
	// Mesma chave, dados diferentes: devolve o pedido original.
	second, err := f.place(1, participant(3, cat))
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || len(second.Registrations) != 2 {
		t.Fatalf("resubmit returned order %d with %d registrations, want order %d with 2", second.ID, len(second.Registrations), first.ID)
	}
	if got := f.slotsTaken(t, cat); got != 2 {
		t.Fatalf("slots taken = %d, want 2", got)
	}
}

// concurrently roda fn(i) n vezes em goroutines liberadas ao mesmo tempo.
func concurrently(n int, fn func(i int) error) []error {
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = fn(i)
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

// TestDoubleSubmitConcurrently simula o duplo clique: vários envios simultâneos
// com a mesma chave geram um único pedido.
func TestDoubleSubmitConcurrently(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 10)

	const submits = 10
	ids := make([]int64, submits)
	errs := concurrently(submits, func(i int) error {
		o, err := f.place(1, participant(1, cat), participant(2, cat))
		ids[i] = o.ID
		return err
	})
	for i, err := range errs {
		if err != nil {
			t.Fatalf("submit %d: %v", i, err)
		}
		if ids[i] != ids[0] {
			t.Fatalf("submit %d got order %d, want %d", i, ids[i], ids[0])
		}
	}
	if n := f.count(t, `SELECT count(*) FROM orders`); n != 1 {
		t.Fatalf("%d orders, want 1", n)
	}
	if got := f.slotsTaken(t, cat); got != 2 {
		t.Fatalf("slots taken = %d, want 2", got)
	}
}

// TestSameCPFConcurrently é teste obrigatório do CLAUDE.md: pedidos diferentes
// e simultâneos com o mesmo CPF no mesmo evento; só um pode passar.
func TestSameCPFConcurrently(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 100)

	const attempts = 10
	errs := concurrently(attempts, func(i int) error {
		_, err := f.place(i+1, participant(1, cat))
		return err
	})
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, registrations.ErrCPFAlreadyRegistered):
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d orders with the same cpf succeeded, want 1", ok)
	}
	// As reservas dos pedidos recusados foram desfeitas junto com eles.
	if got := f.slotsTaken(t, cat); got != 1 {
		t.Fatalf("slots taken = %d, want 1", got)
	}
	if n := f.count(t, `SELECT count(*) FROM orders`); n != 1 {
		t.Fatalf("%d orders, want 1", n)
	}
}

// TestLastSlotsConcurrently é teste obrigatório do CLAUDE.md: vários checkouts
// disputando as últimas vagas de uma categoria.
func TestLastSlotsConcurrently(t *testing.T) {
	t.Parallel()
	f := setup(t)
	const capacity = 5
	cat := f.category(t, "40 km", 9000, capacity)

	const attempts = 20
	errs := concurrently(attempts, func(i int) error {
		_, err := f.place(i+1, participant(i+1, cat))
		return err
	})
	ok, soldOut := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, events.ErrSoldOut):
			soldOut++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if ok != capacity || soldOut != attempts-capacity {
		t.Fatalf("ok = %d, sold out = %d, want %d and %d", ok, soldOut, capacity, attempts-capacity)
	}
	if n := f.count(t, `SELECT count(*) FROM registrations WHERE category_id = $1`, cat); n != capacity {
		t.Fatalf("%d registrations, want %d", n, capacity)
	}
}

// TestOppositeCategoryOrderDoesNotDeadlock: pedidos simultâneos com as mesmas
// duas categorias em ordens opostas. Sem a reserva em ordem fixa de categoria,
// eles poderiam travar um esperando o outro.
func TestOppositeCategoryOrderDoesNotDeadlock(t *testing.T) {
	t.Parallel()
	f := setup(t)
	a := f.category(t, "40 km", 9000, 100)
	b := f.category(t, "80 km", 12000, 100)

	const attempts = 20
	errs := concurrently(attempts, func(i int) error {
		first, second := a, b
		if i%2 == 1 {
			first, second = b, a
		}
		_, err := f.place(i+1, participant(2*i+1, first), participant(2*i+2, second))
		return err
	})
	for i, err := range errs {
		if err != nil {
			t.Fatalf("order %d: %v", i, err)
		}
	}
	if f.slotsTaken(t, a) != attempts || f.slotsTaken(t, b) != attempts {
		t.Fatalf("slots taken: a = %d, b = %d, want %d each", f.slotsTaken(t, a), f.slotsTaken(t, b), attempts)
	}
}

func TestFailedCheckoutLeavesNothing(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 10)
	if _, err := f.place(1, participant(1, cat)); err != nil {
		t.Fatal(err)
	}

	// O segundo participante já está inscrito: o pedido inteiro é recusado.
	_, err := f.place(2, participant(2, cat), participant(1, cat))
	var pe *registrations.ParticipantError
	if !errors.As(err, &pe) || pe.Index != 1 || !errors.Is(err, registrations.ErrCPFAlreadyRegistered) {
		t.Fatalf("err = %v, want ErrCPFAlreadyRegistered for the second participant", err)
	}
	if n := f.count(t, `SELECT count(*) FROM orders`); n != 1 {
		t.Fatalf("%d orders, want 1", n)
	}
	if got := f.slotsTaken(t, cat); got != 1 {
		t.Fatalf("slots taken = %d, want 1", got)
	}
}

func TestCheckoutValidation(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 10)

	foreign := cat + 1000 // categoria que não pertence ao evento

	tests := []struct {
		name    string
		place   func() error
		wantErr error
	}{
		{name: "category not in event", wantErr: orders.ErrCategoryNotInEvent, place: func() error {
			_, err := f.place(1, participant(1, cat), participant(2, foreign))
			return err
		}},
		{name: "invalid participant", wantErr: registrations.ErrInvalidCPF, place: func() error {
			p := participant(1, cat)
			p.CPF = "123"
			_, err := f.place(2, p)
			return err
		}},
		{name: "too many participants", wantErr: orders.ErrTooManyParticipants, place: func() error {
			ps := make([]registrations.NewParticipant, orders.MaxParticipants+1)
			for i := range ps {
				ps[i] = participant(i+1, cat)
			}
			_, err := f.place(3, ps...)
			return err
		}},
		{name: "invalid buyer email", wantErr: orders.ErrInvalidBuyerEmail, place: func() error {
			_, err := f.orders.PlaceOrder(context.Background(), orders.PlaceOrderParams{
				EventID: f.eventID, Buyer: orders.Buyer{Name: "Comprador", Email: "x"},
				IdempotencyKey: key(4), Participants: []registrations.NewParticipant{participant(1, cat)},
			})
			return err
		}},
		{name: "unknown event", wantErr: events.ErrEventNotFound, place: func() error {
			_, err := f.orders.PlaceOrder(context.Background(), orders.PlaceOrderParams{
				EventID: 999, Buyer: orders.Buyer{Name: "Comprador", Email: "c@example.com"},
				IdempotencyKey: key(5), Participants: []registrations.NewParticipant{participant(1, cat)},
			})
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.place(); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
	if n := f.count(t, `SELECT count(*) FROM orders`); n != 0 {
		t.Fatalf("%d orders after failed checkouts, want 0", n)
	}
}
