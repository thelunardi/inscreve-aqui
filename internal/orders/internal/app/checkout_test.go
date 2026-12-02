package app_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/events"
	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/app"
	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/domain"
	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/postgres"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db/dbtest"
	"github.com/thelunardi/inscreve-aqui/internal/platform/fake"
	"github.com/thelunardi/inscreve-aqui/internal/registrations"
)

// sequence devolve os códigos na ordem dada, simulando sorteios repetidos.
func sequence(codes ...string) func() (string, error) {
	i := 0
	return func() (string, error) {
		if i >= len(codes) {
			return "", errors.New("no more codes")
		}
		code := codes[i]
		i++
		return code, nil
	}
}

func TestCodeCollisionIsRetried(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := dbtest.New(t)
	ev := events.New(pool)
	e, err := ev.CreateEvent(ctx, events.NewEventParams{Name: "Pedal Teste", Location: "Cidade Teste", StartsAt: time.Now().Add(30 * 24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	c, err := ev.AddCategory(ctx, e.ID, events.NewCategoryParams{Name: "40 km", PriceCents: 9000, Capacity: 10})
	if err != nil {
		t.Fatal(err)
	}

	newService := func(codes func() (string, error)) *app.Service {
		return app.NewService(postgres.NewRepository(pool), ev, registrations.New(pool), db.NewTransactor(pool), time.Now, codes)
	}
	place := func(svc *app.Service, n int) (app.OrderDetails, error) {
		return svc.PlaceOrder(ctx, app.PlaceOrderParams{
			EventID:        e.ID,
			Buyer:          domain.Buyer{Name: "Comprador Teste", Email: "comprador@example.com"},
			IdempotencyKey: fmt.Sprintf("00000000-0000-4000-8000-%012d", n),
			Participants: []registrations.NewParticipant{{
				CategoryID: c.ID, Name: "Participante", CPF: fake.CPF(n), BirthDate: time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC),
			}},
		})
	}

	if _, err := place(newService(sequence("AAAA-AAAA")), 1); err != nil {
		t.Fatal(err)
	}

	// O primeiro sorteio colide com o pedido anterior; o segundo é usado.
	o, err := place(newService(sequence("AAAA-AAAA", "BBBB-BBBB")), 2)
	if err != nil {
		t.Fatalf("retry after collision: %v", err)
	}
	if o.Code != "BBBB-BBBB" || len(o.Registrations) != 1 {
		t.Fatalf("order = %+v, want code BBBB-BBBB with 1 registration", o.Order)
	}

	// Três colisões seguidas: desiste e devolve o erro.
	_, err = place(newService(sequence("AAAA-AAAA", "BBBB-BBBB", "AAAA-AAAA")), 3)
	if !errors.Is(err, domain.ErrCodeTaken) {
		t.Fatalf("err = %v, want %v after 3 collisions", err, domain.ErrCodeTaken)
	}
}
