package events_test

// Testes do módulo pela API pública, como outro módulo o usaria.

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thelunardi/inscreve-aqui/internal/events"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db/dbtest"
)

func setup(t *testing.T) (*events.Module, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	return events.New(pool), pool
}

func createEvent(t *testing.T, m *events.Module) events.Event {
	t.Helper()
	e, err := m.CreateEvent(context.Background(), events.NewEventParams{
		Name:        "Pedal da Serra",
		Description: "Pedal com apoio e hidratação.",
		Location:    "Cidade Teste",
		StartsAt:    time.Now().Add(30 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestCreateEventWithCategories(t *testing.T) {
	t.Parallel()
	m, _ := setup(t)
	ctx := context.Background()
	e := createEvent(t, m)

	for _, name := range []string{"40 km", "80 km"} {
		if _, err := m.AddCategory(ctx, e.ID, events.NewCategoryParams{Name: name, PriceCents: 9000, Capacity: 100}); err != nil {
			t.Fatalf("add %s: %v", name, err)
		}
	}
	_, err := m.AddCategory(ctx, e.ID, events.NewCategoryParams{Name: "40 km", PriceCents: 9000, Capacity: 100})
	if !errors.Is(err, events.ErrCategoryNameTaken) {
		t.Fatalf("duplicate category: err = %v, want %v", err, events.ErrCategoryNameTaken)
	}

	details, err := m.GetEvent(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if details.Name != "Pedal da Serra" || len(details.Categories) != 2 {
		t.Fatalf("details = %+v, want event with 2 categories", details)
	}
}

func TestValidationErrorsReachCaller(t *testing.T) {
	t.Parallel()
	m, _ := setup(t)
	ctx := context.Background()

	_, err := m.CreateEvent(ctx, events.NewEventParams{Name: "Pedal", Location: "Cidade Teste", StartsAt: time.Now().Add(-time.Hour)})
	if !errors.Is(err, events.ErrStartsInPast) {
		t.Fatalf("past event: err = %v, want %v", err, events.ErrStartsInPast)
	}
	_, err = m.AddCategory(ctx, 999, events.NewCategoryParams{Name: "40 km", PriceCents: 9000, Capacity: 10})
	if !errors.Is(err, events.ErrEventNotFound) {
		t.Fatalf("unknown event: err = %v, want %v", err, events.ErrEventNotFound)
	}
	e := createEvent(t, m)
	_, err = m.AddCategory(ctx, e.ID, events.NewCategoryParams{Name: "40 km", PriceCents: 0, Capacity: 10})
	if !errors.Is(err, events.ErrInvalidPrice) {
		t.Fatalf("free category: err = %v, want %v", err, events.ErrInvalidPrice)
	}
}

// TestLastSlotsThroughModule é o teste obrigatório do CLAUDE.md: várias
// requisições disputando as últimas vagas, cada uma na sua transação, como
// fará a criação de pedidos.
func TestLastSlotsThroughModule(t *testing.T) {
	t.Parallel()
	m, pool := setup(t)
	ctx := context.Background()
	e := createEvent(t, m)
	const capacity = 5
	c, err := m.AddCategory(ctx, e.ID, events.NewCategoryParams{Name: "40 km", PriceCents: 9000, Capacity: capacity})
	if err != nil {
		t.Fatal(err)
	}
	tr := db.NewTransactor(pool)

	const attempts = 20
	errs := make([]error, attempts)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = tr.WithinTx(ctx, func(ctx context.Context, tx db.Tx) error {
				return m.ReserveSlots(ctx, tx, c.ID, 1)
			})
		}()
	}
	close(start)
	wg.Wait()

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

	details, err := m.GetEvent(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := details.Categories[0].AvailableSlots(); got != 0 {
		t.Fatalf("available slots = %d, want 0", got)
	}
}

func TestInvalidQuantity(t *testing.T) {
	t.Parallel()
	m, pool := setup(t)
	err := db.NewTransactor(pool).WithinTx(context.Background(), func(ctx context.Context, tx db.Tx) error {
		return m.ReserveSlots(ctx, tx, 1, 0)
	})
	if !errors.Is(err, events.ErrInvalidQuantity) {
		t.Fatalf("err = %v, want %v", err, events.ErrInvalidQuantity)
	}
}
