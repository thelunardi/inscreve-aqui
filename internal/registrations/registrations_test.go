package registrations_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thelunardi/inscreve-aqui/internal/events"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db/dbtest"
	"github.com/thelunardi/inscreve-aqui/internal/platform/fake"
	"github.com/thelunardi/inscreve-aqui/internal/registrations"
)

type fixture struct {
	pool       *pgxpool.Pool
	m          *registrations.Module
	tr         *db.Transactor
	eventID    int64
	categoryID int64
}

func setup(t *testing.T) fixture {
	t.Helper()
	pool := dbtest.New(t)
	ctx := context.Background()
	ev := events.New(pool)
	e, err := ev.CreateEvent(ctx, events.NewEventParams{Name: "Pedal Teste", Location: "Cidade Teste", StartsAt: time.Now().Add(30 * 24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	c, err := ev.AddCategory(ctx, e.ID, events.NewCategoryParams{Name: "40 km", PriceCents: 9000, Capacity: 100})
	if err != nil {
		t.Fatal(err)
	}
	return fixture{pool: pool, m: registrations.New(pool), tr: db.NewTransactor(pool), eventID: e.ID, categoryID: c.ID}
}

// order insere um pedido direto no banco: o módulo orders é quem cria pedidos,
// mas este teste não pode depender dele (registrations não importa orders).
func (f fixture) order(t *testing.T, n int) int64 {
	t.Helper()
	var id int64
	err := f.pool.QueryRow(context.Background(), `
		INSERT INTO orders (event_id, code, buyer_name, buyer_email, total_cents, idempotency_key, expires_at)
		VALUES ($1, $2, 'Comprador Teste', 'comprador@example.com', 9000, $3, now() + interval '30 minutes')
		RETURNING id`,
		f.eventID, fmt.Sprintf("TEST-%04d", n), fmt.Sprintf("00000000-0000-4000-8000-%012d", n),
	).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f fixture) participant(n int) registrations.NewParticipant {
	return registrations.NewParticipant{
		CategoryID: f.categoryID,
		Name:       fmt.Sprintf("Participante %d", n),
		CPF:        fake.CPF(n),
		BirthDate:  time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func (f fixture) create(t *testing.T, orderID int64, ps ...registrations.NewParticipant) ([]registrations.Registration, error) {
	t.Helper()
	var regs []registrations.Registration
	err := f.tr.WithinTx(context.Background(), func(ctx context.Context, tx db.Tx) error {
		var err error
		regs, err = f.m.CreateReserved(ctx, tx, orderID, f.eventID, ps, "buyer")
		return err
	})
	return regs, err
}

func TestCreateReservedWithHistory(t *testing.T) {
	t.Parallel()
	f := setup(t)
	orderID := f.order(t, 1)

	regs, err := f.create(t, orderID, f.participant(1), f.participant(2))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range regs {
		if r.ID == 0 || r.Status != registrations.StatusReserved || r.BibNumber != 0 {
			t.Fatalf("registration = %+v, want persisted and reserved", r)
		}
	}

	var history int
	err = f.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM registration_status_history h
		  JOIN registrations r ON r.id = h.registration_id
		 WHERE r.order_id = $1 AND h.from_status IS NULL AND h.to_status = 'reserved' AND h.actor = 'buyer'`,
		orderID).Scan(&history)
	if err != nil {
		t.Fatal(err)
	}
	if history != 2 {
		t.Fatalf("history rows = %d, want 2", history)
	}

	listed, err := f.m.ListByOrder(context.Background(), orderID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].CPF.Digits() != fake.CPF(1) {
		t.Fatalf("ListByOrder returned %d registrations", len(listed))
	}
}

func TestCPFAlreadyRegisteredInAnotherOrder(t *testing.T) {
	t.Parallel()
	f := setup(t)
	if _, err := f.create(t, f.order(t, 1), f.participant(1)); err != nil {
		t.Fatal(err)
	}

	secondOrder := f.order(t, 2)
	_, err := f.create(t, secondOrder, f.participant(2), f.participant(1))
	if !errors.Is(err, registrations.ErrCPFAlreadyRegistered) {
		t.Fatalf("err = %v, want %v", err, registrations.ErrCPFAlreadyRegistered)
	}
	var pe *registrations.ParticipantError
	if !errors.As(err, &pe) || pe.Index != 1 {
		t.Fatalf("err = %v, want ParticipantError for the second participant", err)
	}
	if containsCPF(err.Error()) {
		t.Fatalf("error message exposes a cpf: %v", err)
	}

	// A transação foi desfeita: o primeiro participante do pedido também não ficou.
	listed, err := f.m.ListByOrder(context.Background(), secondOrder)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Fatalf("%d registrations left after rollback, want 0", len(listed))
	}
}

func TestCategoryFromAnotherEvent(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ctx := context.Background()
	ev := events.New(f.pool)
	other, err := ev.CreateEvent(ctx, events.NewEventParams{Name: "Outro Pedal", Location: "Cidade Teste", StartsAt: time.Now().Add(60 * 24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	otherCategory, err := ev.AddCategory(ctx, other.ID, events.NewCategoryParams{Name: "40 km", PriceCents: 9000, Capacity: 100})
	if err != nil {
		t.Fatal(err)
	}
	p := f.participant(1)
	p.CategoryID = otherCategory.ID

	_, err = f.create(t, f.order(t, 1), p)
	if !errors.Is(err, registrations.ErrInvalidCategory) {
		t.Fatalf("err = %v, want %v", err, registrations.ErrInvalidCategory)
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	f := setup(t)
	if err := f.m.Validate([]registrations.NewParticipant{f.participant(1)}); err != nil {
		t.Fatalf("valid participant: %v", err)
	}
	bad := f.participant(2)
	bad.CPF = "123"
	if err := f.m.Validate([]registrations.NewParticipant{bad}); !errors.Is(err, registrations.ErrInvalidCPF) {
		t.Fatalf("err = %v, want %v", err, registrations.ErrInvalidCPF)
	}
}

func containsCPF(s string) bool {
	for n := 1; n <= 2; n++ {
		if strings.Contains(s, fake.CPF(n)) {
			return true
		}
	}
	return false
}

func TestCancelByOrder(t *testing.T) {
	t.Parallel()
	f := setup(t)
	orderID := f.order(t, 1)
	if _, err := f.create(t, orderID, f.participant(1), f.participant(2)); err != nil {
		t.Fatal(err)
	}

	cancel := func() ([]registrations.Registration, error) {
		var canceled []registrations.Registration
		err := f.tr.WithinTx(context.Background(), func(ctx context.Context, tx db.Tx) error {
			var err error
			canceled, err = f.m.CancelByOrder(ctx, tx, orderID, "expiration_job")
			return err
		})
		return canceled, err
	}

	canceled, err := cancel()
	if err != nil {
		t.Fatal(err)
	}
	if len(canceled) != 2 || canceled[0].Status != registrations.StatusCanceled {
		t.Fatalf("canceled = %+v, want 2 canceled registrations", canceled)
	}
	var history int
	err = f.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM registration_status_history h
		  JOIN registrations r ON r.id = h.registration_id
		 WHERE r.order_id = $1 AND h.from_status = 'reserved' AND h.to_status = 'canceled' AND h.actor = 'expiration_job'`,
		orderID).Scan(&history)
	if err != nil {
		t.Fatal(err)
	}
	if history != 2 {
		t.Fatalf("cancel history rows = %d, want 2", history)
	}

	// Repetir não faz nada: as inscrições já estão canceladas.
	if again, err := cancel(); err != nil || len(again) != 0 {
		t.Fatalf("second cancel: %d canceled, err = %v, want 0 and nil", len(again), err)
	}

	// O CPF fica livre para uma nova inscrição no mesmo evento.
	if _, err := f.create(t, f.order(t, 2), f.participant(1)); err != nil {
		t.Fatalf("new registration after cancel: %v", err)
	}
}

func TestCancelByOrderRefusesConfirmed(t *testing.T) {
	t.Parallel()
	f := setup(t)
	orderID := f.order(t, 1)
	regs, err := f.create(t, orderID, f.participant(1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE registrations SET status = 'confirmed', bib_number = 1 WHERE id = $1`, regs[0].ID); err != nil {
		t.Fatal(err)
	}

	err = f.tr.WithinTx(context.Background(), func(ctx context.Context, tx db.Tx) error {
		_, err := f.m.CancelByOrder(ctx, tx, orderID, "expiration_job")
		return err
	})
	if !errors.Is(err, registrations.ErrInvalidTransition) {
		t.Fatalf("err = %v, want %v", err, registrations.ErrInvalidTransition)
	}
}
