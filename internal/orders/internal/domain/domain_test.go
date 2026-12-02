package domain_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/orders/internal/domain"
)

var now = time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)

const testCode = "K7QM-3XPT"

func validParams() domain.NewOrderParams {
	return domain.NewOrderParams{
		EventID:        1,
		Buyer:          domain.Buyer{Name: "Comprador Teste", Email: "comprador@example.com"},
		IdempotencyKey: "6F1C1F9E-0000-4000-8000-000000000001",
		ItemPrices:     []int64{9000, 12000},
	}
}

func TestNewOrder(t *testing.T) {
	o, err := domain.NewOrder(validParams(), testCode, now)
	if err != nil {
		t.Fatal(err)
	}
	if o.TotalCents != 21000 || o.Status != domain.StatusAwaitingPayment || !o.PaidAt.IsZero() {
		t.Fatalf("order = %+v", o)
	}
	if !o.ExpiresAt.Equal(now.Add(30 * time.Minute)) {
		t.Fatalf("ExpiresAt = %v, want now + 30 minutes", o.ExpiresAt)
	}
	if o.IdempotencyKey != "6f1c1f9e-0000-4000-8000-000000000001" {
		t.Fatalf("IdempotencyKey = %q, want lowercase", o.IdempotencyKey)
	}
}

func TestNewOrderErrors(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(p *domain.NewOrderParams)
		wantErr error
	}{
		{name: "blank buyer name", modify: func(p *domain.NewOrderParams) { p.Buyer.Name = " " }, wantErr: domain.ErrInvalidBuyerName},
		{name: "invalid email", modify: func(p *domain.NewOrderParams) { p.Buyer.Email = "comprador" }, wantErr: domain.ErrInvalidBuyerEmail},
		{name: "email with display name", modify: func(p *domain.NewOrderParams) { p.Buyer.Email = "Fulano <a@example.com>" }, wantErr: domain.ErrInvalidBuyerEmail},
		{name: "email without domain dot", modify: func(p *domain.NewOrderParams) { p.Buyer.Email = "a@localhost" }, wantErr: domain.ErrInvalidBuyerEmail},
		{name: "idempotency key not a uuid", modify: func(p *domain.NewOrderParams) { p.IdempotencyKey = "abc" }, wantErr: domain.ErrInvalidIdempotencyKey},
		{name: "no participants", modify: func(p *domain.NewOrderParams) { p.ItemPrices = nil }, wantErr: domain.ErrNoParticipants},
		{name: "11 participants", modify: func(p *domain.NewOrderParams) { p.ItemPrices = make([]int64, 11) }, wantErr: domain.ErrTooManyParticipants},
		{name: "free item", modify: func(p *domain.NewOrderParams) { p.ItemPrices = []int64{0} }, wantErr: domain.ErrInvalidItemPrice},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validParams()
			tt.modify(&p)
			if _, err := domain.NewOrder(p, testCode, now); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
	if _, err := domain.NewOrder(validParams(), "bad", now); !errors.Is(err, domain.ErrInvalidCode) {
		t.Fatalf("bad code: err = %v, want %v", err, domain.ErrInvalidCode)
	}
}

func TestNewCode(t *testing.T) {
	format := regexp.MustCompile(`^[2-9A-HJKMNP-Z]{4}-[2-9A-HJKMNP-Z]{4}$`)
	seen := map[string]bool{}
	for range 1000 {
		code, err := domain.NewCode()
		if err != nil {
			t.Fatal(err)
		}
		if !format.MatchString(code) || strings.ContainsAny(code, "01OIL") {
			t.Fatalf("code %q has an invalid format", code)
		}
		seen[code] = true
	}
	if len(seen) < 999 {
		t.Fatalf("only %d distinct codes in 1000", len(seen))
	}
}

func TestNormalizeCode(t *testing.T) {
	for _, in := range []string{"K7QM-3XPT", "k7qm3xpt", " k7qm-3xpt "} {
		if got, err := domain.NormalizeCode(in); err != nil || got != testCode {
			t.Errorf("NormalizeCode(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"K7QM-3XP", "K7QM-3XP0", ""} {
		if _, err := domain.NormalizeCode(in); !errors.Is(err, domain.ErrInvalidCode) {
			t.Errorf("NormalizeCode(%q): err = %v, want %v", in, err, domain.ErrInvalidCode)
		}
	}
}

func TestTransitions(t *testing.T) {
	newOrder := func() domain.Order {
		o, err := domain.NewOrder(validParams(), testCode, now)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}

	o := newOrder()
	if err := o.MarkPaid(now.Add(time.Minute)); err != nil || o.Status != domain.StatusPaid || o.PaidAt.IsZero() {
		t.Fatalf("mark paid: err = %v, order = %+v", err, o)
	}
	if err := o.MarkPaid(now); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("pay twice: err = %v", err)
	}
	if err := o.Expire(now.Add(time.Hour)); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("expire paid: err = %v", err)
	}

	o = newOrder()
	if err := o.Expire(now.Add(29 * time.Minute)); !errors.Is(err, domain.ErrNotExpiredYet) {
		t.Fatalf("expire early: err = %v", err)
	}
	if err := o.Expire(now.Add(30 * time.Minute)); err != nil || o.Status != domain.StatusExpired {
		t.Fatalf("expire: err = %v, status = %s", err, o.Status)
	}
	if err := o.MarkPaid(now); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("pay expired: err = %v", err)
	}
}
