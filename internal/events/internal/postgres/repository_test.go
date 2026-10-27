package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/events/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/events/internal/postgres"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db/dbtest"
)

type fixture struct {
	repo *postgres.Repository
	tr   *db.Transactor
}

func setup(t *testing.T) fixture {
	t.Helper()
	pool := dbtest.New(t)
	return fixture{repo: postgres.NewRepository(pool), tr: db.NewTransactor(pool)}
}

// inTx roda fn em uma transação que é confirmada se fn não devolver erro.
func (f fixture) inTx(t *testing.T, fn func(ctx context.Context, tx db.Tx) error) error {
	t.Helper()
	return f.tr.WithinTx(context.Background(), fn)
}

func (f fixture) event(t *testing.T) domain.Event {
	t.Helper()
	e, err := domain.NewEvent(domain.NewEventParams{
		Name:     "Pedal Teste",
		Location: "Cidade Teste",
		StartsAt: time.Now().Add(30 * 24 * time.Hour),
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	err = f.inTx(t, func(ctx context.Context, tx db.Tx) error {
		e, err = f.repo.CreateEvent(ctx, tx, e)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (f fixture) category(t *testing.T, e domain.Event, name string, capacity int) domain.Category {
	t.Helper()
	c, err := e.NewCategory(domain.NewCategoryParams{Name: name, PriceCents: 5000, Capacity: capacity}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	err = f.inTx(t, func(ctx context.Context, tx db.Tx) error {
		c, err = f.repo.CreateCategory(ctx, tx, c)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEventRoundTrip(t *testing.T) {
	t.Parallel()
	f := setup(t)
	created := f.event(t)

	got, err := f.repo.GetEvent(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == 0 || got.CreatedAt.IsZero() {
		t.Fatalf("event not persisted with ID and CreatedAt: %+v", got)
	}
	if got.Name != created.Name || got.Location != created.Location || got.Timezone != domain.DefaultTimezone {
		t.Fatalf("got %+v, want %+v", got, created)
	}
	if !got.StartsAt.Equal(created.StartsAt) {
		t.Fatalf("StartsAt = %v, want %v", got.StartsAt, created.StartsAt)
	}

	list, err := f.repo.ListEvents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("ListEvents = %+v, want only event %d", list, created.ID)
	}
}

func TestGetEventNotFound(t *testing.T) {
	t.Parallel()
	f := setup(t)
	if _, err := f.repo.GetEvent(context.Background(), 999); !errors.Is(err, domain.ErrEventNotFound) {
		t.Fatalf("err = %v, want %v", err, domain.ErrEventNotFound)
	}
}

func TestCreateCategoryErrors(t *testing.T) {
	t.Parallel()
	f := setup(t)
	e := f.event(t)
	f.category(t, e, "40 km", 10)

	duplicate, err := e.NewCategory(domain.NewCategoryParams{Name: "40 km", PriceCents: 5000, Capacity: 10}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	err = f.inTx(t, func(ctx context.Context, tx db.Tx) error {
		_, err := f.repo.CreateCategory(ctx, tx, duplicate)
		return err
	})
	if !errors.Is(err, domain.ErrCategoryNameTaken) {
		t.Fatalf("duplicate name: err = %v, want %v", err, domain.ErrCategoryNameTaken)
	}

	orphan := duplicate
	orphan.EventID = 999
	orphan.Name = "80 km"
	err = f.inTx(t, func(ctx context.Context, tx db.Tx) error {
		_, err := f.repo.CreateCategory(ctx, tx, orphan)
		return err
	})
	if !errors.Is(err, domain.ErrEventNotFound) {
		t.Fatalf("unknown event: err = %v, want %v", err, domain.ErrEventNotFound)
	}

	list, err := f.repo.ListCategories(context.Background(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("%d categories, want 1", len(list))
	}
}

func TestReserveAndReleaseSlots(t *testing.T) {
	t.Parallel()
	f := setup(t)
	e := f.event(t)
	c := f.category(t, e, "40 km", 3)

	reserve := func(categoryID int64, n int) error {
		return f.inTx(t, func(ctx context.Context, tx db.Tx) error {
			return f.repo.ReserveSlots(ctx, tx, categoryID, n)
		})
	}
	release := func(categoryID int64, n int) error {
		return f.inTx(t, func(ctx context.Context, tx db.Tx) error {
			return f.repo.ReleaseSlots(ctx, tx, categoryID, n)
		})
	}

	if err := reserve(c.ID, 2); err != nil {
		t.Fatalf("reserve 2: %v", err)
	}
	if err := reserve(c.ID, 2); !errors.Is(err, domain.ErrSoldOut) {
		t.Fatalf("reserve 2 more: err = %v, want %v", err, domain.ErrSoldOut)
	}
	if err := reserve(999, 1); !errors.Is(err, domain.ErrCategoryNotFound) {
		t.Fatalf("unknown category: err = %v, want %v", err, domain.ErrCategoryNotFound)
	}
	if err := release(c.ID, 1); err != nil {
		t.Fatalf("release 1: %v", err)
	}
	if err := release(c.ID, 5); err == nil || errors.Is(err, domain.ErrCategoryNotFound) {
		t.Fatalf("release more than taken: err = %v, want a non-domain error", err)
	}

	if got := slotsTaken(t, f, e.ID, c.ID); got != 1 {
		t.Fatalf("slots taken = %d, want 1", got)
	}
}

func TestReserveRolledBackWithTransaction(t *testing.T) {
	t.Parallel()
	f := setup(t)
	e := f.event(t)
	c := f.category(t, e, "40 km", 3)
	errLater := errors.New("a later step of the order failed")

	err := f.inTx(t, func(ctx context.Context, tx db.Tx) error {
		if err := f.repo.ReserveSlots(ctx, tx, c.ID, 2); err != nil {
			return err
		}
		return errLater
	})
	if !errors.Is(err, errLater) {
		t.Fatalf("err = %v, want %v", err, errLater)
	}
	if got := slotsTaken(t, f, e.ID, c.ID); got != 0 {
		t.Fatalf("slots taken = %d, want 0 after rollback", got)
	}
}

func TestAllocateBibNumbers(t *testing.T) {
	t.Parallel()
	f := setup(t)
	e := f.event(t)

	allocate := func(eventID int64, n int) (first int, err error) {
		err = f.inTx(t, func(ctx context.Context, tx db.Tx) error {
			first, err = f.repo.AllocateBibNumbers(ctx, tx, eventID, n)
			return err
		})
		return first, err
	}

	if first, err := allocate(e.ID, 3); err != nil || first != 1 {
		t.Fatalf("first block: first = %d, err = %v, want 1", first, err)
	}
	if first, err := allocate(e.ID, 2); err != nil || first != 4 {
		t.Fatalf("second block: first = %d, err = %v, want 4", first, err)
	}
	if _, err := allocate(999, 1); !errors.Is(err, domain.ErrEventNotFound) {
		t.Fatalf("unknown event: err = %v, want %v", err, domain.ErrEventNotFound)
	}
}

func slotsTaken(t *testing.T, f fixture, eventID, categoryID int64) int {
	t.Helper()
	list, err := f.repo.ListCategories(context.Background(), eventID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == categoryID {
			return c.SlotsTaken
		}
	}
	t.Fatalf("category %d not found", categoryID)
	return 0
}
