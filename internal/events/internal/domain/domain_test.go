package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/events/internal/domain"
)

var now = time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)

func validEventParams() domain.NewEventParams {
	return domain.NewEventParams{
		Name:        "Pedal da Serra",
		Description: "Pedal de 40 km com apoio.",
		Location:    "Cidade Teste",
		StartsAt:    now.Add(30 * 24 * time.Hour),
		Timezone:    "America/Sao_Paulo",
	}
}

func TestNewEvent(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(p *domain.NewEventParams)
		wantErr error
	}{
		{name: "valid", modify: func(p *domain.NewEventParams) {}},
		{name: "empty description is allowed", modify: func(p *domain.NewEventParams) { p.Description = "" }},
		{name: "blank name", modify: func(p *domain.NewEventParams) { p.Name = "   " }, wantErr: domain.ErrInvalidName},
		{name: "name too long", modify: func(p *domain.NewEventParams) { p.Name = strings.Repeat("a", 201) }, wantErr: domain.ErrInvalidName},
		{name: "blank location", modify: func(p *domain.NewEventParams) { p.Location = "" }, wantErr: domain.ErrInvalidLocation},
		{name: "description too long", modify: func(p *domain.NewEventParams) { p.Description = strings.Repeat("a", 5001) }, wantErr: domain.ErrInvalidDescription},
		{name: "unknown timezone", modify: func(p *domain.NewEventParams) { p.Timezone = "America/Atlantida" }, wantErr: domain.ErrInvalidTimezone},
		{name: "Local is not a timezone", modify: func(p *domain.NewEventParams) { p.Timezone = "Local" }, wantErr: domain.ErrInvalidTimezone},
		{name: "starts now", modify: func(p *domain.NewEventParams) { p.StartsAt = now }, wantErr: domain.ErrStartsInPast},
		{name: "starts in the past", modify: func(p *domain.NewEventParams) { p.StartsAt = now.Add(-time.Minute) }, wantErr: domain.ErrStartsInPast},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validEventParams()
			tt.modify(&p)
			_, err := domain.NewEvent(p, now)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestNewEventNormalizes(t *testing.T) {
	p := validEventParams()
	p.Name = "  Pedal da Serra  "
	p.Timezone = ""
	p.StartsAt = time.Date(2026, 12, 1, 7, 0, 0, 0, time.FixedZone("BRT", -3*60*60))

	e, err := domain.NewEvent(p, now)
	if err != nil {
		t.Fatal(err)
	}
	if e.Name != "Pedal da Serra" {
		t.Errorf("Name = %q, want trimmed", e.Name)
	}
	if e.Timezone != domain.DefaultTimezone {
		t.Errorf("Timezone = %q, want %q", e.Timezone, domain.DefaultTimezone)
	}
	if e.StartsAt.Location() != time.UTC || e.StartsAt.Hour() != 10 {
		t.Errorf("StartsAt = %v, want 10:00 UTC", e.StartsAt)
	}
}

func validCategoryParams() domain.NewCategoryParams {
	return domain.NewCategoryParams{Name: "40 km", PriceCents: 12_000, Capacity: 150}
}

func TestNewCategory(t *testing.T) {
	event, err := domain.NewEvent(validEventParams(), now)
	if err != nil {
		t.Fatal(err)
	}
	event.ID = 7

	tests := []struct {
		name    string
		modify  func(p *domain.NewCategoryParams)
		wantErr error
	}{
		{name: "valid", modify: func(p *domain.NewCategoryParams) {}},
		{name: "blank name", modify: func(p *domain.NewCategoryParams) { p.Name = " " }, wantErr: domain.ErrInvalidCategoryName},
		{name: "free category", modify: func(p *domain.NewCategoryParams) { p.PriceCents = 0 }, wantErr: domain.ErrInvalidPrice},
		{name: "negative price", modify: func(p *domain.NewCategoryParams) { p.PriceCents = -1 }, wantErr: domain.ErrInvalidPrice},
		{name: "zero capacity", modify: func(p *domain.NewCategoryParams) { p.Capacity = 0 }, wantErr: domain.ErrInvalidCapacity},
		{name: "capacity too large", modify: func(p *domain.NewCategoryParams) { p.Capacity = 100_001 }, wantErr: domain.ErrInvalidCapacity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validCategoryParams()
			tt.modify(&p)
			c, err := event.NewCategory(p, now)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil && (c.EventID != event.ID || c.AvailableSlots() != p.Capacity) {
				t.Fatalf("category = %+v, want event %d with all slots available", c, event.ID)
			}
		})
	}
}

func TestNewCategoryAfterEventStarted(t *testing.T) {
	event, err := domain.NewEvent(validEventParams(), now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = event.NewCategory(validCategoryParams(), event.StartsAt)
	if !errors.Is(err, domain.ErrEventAlreadyStarted) {
		t.Fatalf("err = %v, want %v", err, domain.ErrEventAlreadyStarted)
	}
}

func TestValidateQuantity(t *testing.T) {
	if err := domain.ValidateQuantity(1); err != nil {
		t.Errorf("1: %v", err)
	}
	for _, n := range []int{0, -1} {
		if err := domain.ValidateQuantity(n); !errors.Is(err, domain.ErrInvalidQuantity) {
			t.Errorf("%d: err = %v, want %v", n, err, domain.ErrInvalidQuantity)
		}
	}
}
