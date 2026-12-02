package orders_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/thelunardi/inscreve-aqui/internal/orders"
	"github.com/thelunardi/inscreve-aqui/internal/registrations"
)

// makeDue faz o prazo do pedido ter vencido há um minuto.
func (f fixture) makeDue(t *testing.T, orderID int64) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE orders SET expires_at = now() - interval '1 minute' WHERE id = $1`, orderID); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) expire(t *testing.T, limit int) orders.ExpireResult {
	t.Helper()
	res, err := f.orders.ExpireDue(context.Background(), limit)
	if err != nil {
		t.Fatalf("ExpireDue: %v", err)
	}
	return res
}

func TestExpireDue(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 10)
	due, err := f.place(1, participant(1, cat), participant(2, cat))
	if err != nil {
		t.Fatal(err)
	}
	notDue, err := f.place(2, participant(3, cat))
	if err != nil {
		t.Fatal(err)
	}
	f.makeDue(t, due.ID)

	if res := f.expire(t, 100); res.Expired != 1 || res.Failed != 0 {
		t.Fatalf("result = %+v, want 1 expired", res)
	}

	got, err := f.orders.GetOrderByCode(context.Background(), due.Code)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != orders.StatusExpired {
		t.Fatalf("status = %s, want expired", got.Status)
	}
	for _, r := range got.Registrations {
		if r.Status != registrations.StatusCanceled {
			t.Fatalf("registration %d status = %s, want canceled", r.ID, r.Status)
		}
	}
	if taken := f.slotsTaken(t, cat); taken != 1 {
		t.Fatalf("slots taken = %d, want 1 (only the order still in time)", taken)
	}
	if n := f.count(t, `SELECT count(*) FROM order_status_history WHERE order_id = $1 AND from_status = 'awaiting_payment' AND to_status = 'expired' AND actor = 'expiration_job'`, due.ID); n != 1 {
		t.Fatalf("order expiration history rows = %d, want 1", n)
	}

	stillOpen, err := f.orders.GetOrderByCode(context.Background(), notDue.Code)
	if err != nil {
		t.Fatal(err)
	}
	if stillOpen.Status != orders.StatusAwaitingPayment {
		t.Fatalf("order in time: status = %s, want awaiting_payment", stillOpen.Status)
	}

	// Os CPFs do pedido expirado podem comprar de novo.
	if _, err := f.place(3, participant(1, cat)); err != nil {
		t.Fatalf("new order with released cpf: %v", err)
	}
	// Nada mais vencido: uma nova rodada não faz nada.
	if res := f.expire(t, 100); res.Expired != 0 {
		t.Fatalf("second run expired %d orders, want 0", res.Expired)
	}
}

func TestExpireDueIgnoresPaidOrders(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 10)
	o, err := f.place(1, participant(1, cat))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE orders SET status = 'paid', paid_at = now(), expires_at = now() - interval '1 minute' WHERE id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	if res := f.expire(t, 100); res.Expired != 0 {
		t.Fatalf("expired %d orders, want 0", res.Expired)
	}
}

func TestExpireDueRespectsLimit(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 10)
	for i := 1; i <= 3; i++ {
		o, err := f.place(i, participant(i, cat))
		if err != nil {
			t.Fatal(err)
		}
		f.makeDue(t, o.ID)
	}
	if res := f.expire(t, 2); res.Expired != 2 {
		t.Fatalf("expired %d, want 2", res.Expired)
	}
	if res := f.expire(t, 2); res.Expired != 1 {
		t.Fatalf("second run expired %d, want 1", res.Expired)
	}
}

// TestFailingOrderDoesNotBlockOthers: um pedido que não pode ser expirado é
// pulado e reportado, e os outros expiram normalmente.
func TestFailingOrderDoesNotBlockOthers(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 10)
	var ids []int64
	for i := 1; i <= 3; i++ {
		o, err := f.place(i, participant(i, cat))
		if err != nil {
			t.Fatal(err)
		}
		f.makeDue(t, o.ID)
		ids = append(ids, o.ID)
	}
	// Estado inconsistente de propósito: uma inscrição confirmada em um
	// pedido não pago. Cancelá-la é uma transição inválida.
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE registrations SET status = 'confirmed', bib_number = 1 WHERE order_id = $1`, ids[0]); err != nil {
		t.Fatal(err)
	}

	res, err := f.orders.ExpireDue(context.Background(), 100)
	if res.Expired != 2 || res.Failed != 1 {
		t.Fatalf("result = %+v, want 2 expired and 1 failed", res)
	}
	if !errors.Is(err, registrations.ErrInvalidTransition) {
		t.Fatalf("err = %v, want it to report %v", err, registrations.ErrInvalidTransition)
	}
	// O pedido com problema ficou intacto, com a vaga ainda reservada.
	if taken := f.slotsTaken(t, cat); taken != 1 {
		t.Fatalf("slots taken = %d, want 1", taken)
	}
}

// TestConcurrentWorkersExpireEachOrderOnce: vários workers ao mesmo tempo
// expiram cada pedido exatamente uma vez (SKIP LOCKED).
func TestConcurrentWorkersExpireEachOrderOnce(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 100)
	const total = 20
	for i := 1; i <= total; i++ {
		o, err := f.place(i, participant(i, cat))
		if err != nil {
			t.Fatal(err)
		}
		f.makeDue(t, o.ID)
	}

	const workers = 4
	results := make([]orders.ExpireResult, workers)
	errs := concurrently(workers, func(i int) error {
		var err error
		results[i], err = f.orders.ExpireDue(context.Background(), 100)
		return err
	})
	expired := 0
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
		expired += results[i].Expired
	}
	if expired != total {
		t.Fatalf("workers expired %d orders in total, want %d", expired, total)
	}
	if n := f.count(t, `SELECT count(*) FROM order_status_history WHERE to_status = 'expired'`); n != total {
		t.Fatalf("%d expiration history rows, want %d (one per order)", n, total)
	}
	if taken := f.slotsTaken(t, cat); taken != 0 {
		t.Fatalf("slots taken = %d, want 0", taken)
	}
}

// TestExpireWhileSameCPFBuysAgain: a pessoa compra de novo, com o mesmo CPF,
// no momento em que o pedido antigo expira. Não pode haver deadlock: o novo
// pedido passa (se a expiração terminou antes) ou recebe
// ErrCPFAlreadyRegistered (se a inscrição antiga ainda estava ativa).
func TestExpireWhileSameCPFBuysAgain(t *testing.T) {
	t.Parallel()
	f := setup(t)
	cat := f.category(t, "40 km", 9000, 1000)

	const rounds = 30
	for round := 1; round <= rounds; round++ {
		old, err := f.place(round, participant(round, cat))
		if err != nil {
			t.Fatal(err)
		}
		f.makeDue(t, old.ID)

		errs := concurrently(2, func(i int) error {
			if i == 0 {
				_, err := f.orders.ExpireDue(context.Background(), 1)
				return err
			}
			_, err := f.place(1000+round, participant(round, cat))
			if errors.Is(err, registrations.ErrCPFAlreadyRegistered) {
				return nil
			}
			return err
		})
		for _, err := range errs {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "40P01" {
				t.Fatalf("round %d: deadlock: %v", round, err)
			}
			if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
	}
}
