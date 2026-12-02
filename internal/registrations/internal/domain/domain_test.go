package domain_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/platform/fake"
	"github.com/thelunardi/inscreve-aqui/internal/registrations/internal/domain"
)

var now = time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)

func TestParseCPF(t *testing.T) {
	tests := []struct {
		in      string
		wantErr bool
	}{
		{in: fake.CPF(1)},
		{in: "000.000.001-91"},
		{in: " 000.000.001-91 "},
		{in: "000.000.001-92", wantErr: true}, // dígito verificador errado
		{in: "111.111.111-11", wantErr: true}, // todos iguais
		{in: "0000000019", wantErr: true},     // 10 dígitos
		{in: "000000001911", wantErr: true},   // 12 dígitos
		{in: "000a00001-91", wantErr: true},   // letra
		{in: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			cpf, err := domain.ParseCPF(tt.in)
			if tt.wantErr {
				if !errors.Is(err, domain.ErrInvalidCPF) {
					t.Fatalf("err = %v, want %v", err, domain.ErrInvalidCPF)
				}
				return
			}
			if err != nil || cpf.Digits() != "00000000191" {
				t.Fatalf("ParseCPF = %q, %v, want 00000000191", cpf.Digits(), err)
			}
		})
	}
}

func TestFakeCPFsAreValid(t *testing.T) {
	for n := 1; n <= 500; n++ {
		if _, err := domain.ParseCPF(fake.CPF(n)); err != nil {
			t.Fatalf("fake.CPF(%d) = %s is invalid", n, fake.CPF(n))
		}
	}
}

func TestCPFIsMaskedWhenPrinted(t *testing.T) {
	cpf, err := domain.ParseCPF(fake.CPF(1))
	if err != nil {
		t.Fatal(err)
	}
	r := domain.Registration{CPF: cpf}
	for _, s := range []string{cpf.String(), fmt.Sprintf("%v", cpf), fmt.Sprintf("%+v", r)} {
		if strings.Contains(s, cpf.Digits()) {
			t.Fatalf("printed CPF exposes digits: %s", s)
		}
	}
	if cpf.String() != "***.***.**1-91" {
		t.Fatalf("String() = %s", cpf.String())
	}
}

func participant(n int) domain.NewParticipant {
	return domain.NewParticipant{
		CategoryID: 1,
		Name:       fmt.Sprintf("Participante %d", n),
		CPF:        fake.CPF(n),
		BirthDate:  time.Date(1990, 5, 20, 0, 0, 0, 0, time.UTC),
		ShirtSize:  "m",
	}
}

func TestNewRegistrations(t *testing.T) {
	regs, err := domain.NewRegistrations(10, 20, []domain.NewParticipant{participant(1), participant(2)}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(regs) != 2 {
		t.Fatalf("%d registrations, want 2", len(regs))
	}
	r := regs[0]
	if r.OrderID != 10 || r.EventID != 20 || r.Status != domain.StatusReserved || r.BibNumber != 0 || r.ShirtSize != "M" {
		t.Fatalf("registration = %+v", r)
	}
}

func TestNewRegistrationsErrors(t *testing.T) {
	tests := []struct {
		name      string
		modify    func(p *domain.NewParticipant)
		wantErr   error
		wantIndex int
	}{
		{name: "blank name", modify: func(p *domain.NewParticipant) { p.Name = " " }, wantErr: domain.ErrInvalidParticipantName},
		{name: "invalid cpf", modify: func(p *domain.NewParticipant) { p.CPF = "123" }, wantErr: domain.ErrInvalidCPF},
		{name: "no category", modify: func(p *domain.NewParticipant) { p.CategoryID = 0 }, wantErr: domain.ErrInvalidCategory},
		{name: "born today", modify: func(p *domain.NewParticipant) { p.BirthDate = now }, wantErr: domain.ErrInvalidBirthDate},
		{name: "born in the future", modify: func(p *domain.NewParticipant) { p.BirthDate = now.AddDate(0, 0, 1) }, wantErr: domain.ErrInvalidBirthDate},
		{name: "older than 120", modify: func(p *domain.NewParticipant) { p.BirthDate = now.AddDate(-121, 0, 0) }, wantErr: domain.ErrInvalidBirthDate},
		{name: "unknown shirt size", modify: func(p *domain.NewParticipant) { p.ShirtSize = "XL" }, wantErr: domain.ErrInvalidShirtSize},
		{name: "same cpf twice", modify: func(p *domain.NewParticipant) { p.CPF = fake.CPF(1) }, wantErr: domain.ErrDuplicateCPFInOrder},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			second := participant(2)
			tt.modify(&second)
			_, err := domain.NewRegistrations(1, 1, []domain.NewParticipant{participant(1), second}, now)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			var pe *domain.ParticipantError
			if !errors.As(err, &pe) || pe.Index != 1 {
				t.Fatalf("err = %v, want ParticipantError for the second participant", err)
			}
		})
	}

	if _, err := domain.NewRegistrations(1, 1, nil, now); !errors.Is(err, domain.ErrNoParticipants) {
		t.Fatalf("no participants: err = %v, want %v", err, domain.ErrNoParticipants)
	}
}

func TestTransitions(t *testing.T) {
	newReserved := func() domain.Registration {
		regs, err := domain.NewRegistrations(1, 1, []domain.NewParticipant{participant(1)}, now)
		if err != nil {
			t.Fatal(err)
		}
		return regs[0]
	}

	r := newReserved()
	if err := r.Confirm(0); !errors.Is(err, domain.ErrInvalidBibNumber) {
		t.Fatalf("confirm with bib 0: err = %v", err)
	}
	if err := r.Confirm(42); err != nil || r.Status != domain.StatusConfirmed || r.BibNumber != 42 {
		t.Fatalf("confirm: err = %v, registration = %+v", err, r)
	}
	if err := r.Confirm(43); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("confirm twice: err = %v", err)
	}
	if err := r.Cancel(); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("cancel confirmed: err = %v", err)
	}

	r = newReserved()
	if err := r.Cancel(); err != nil || r.Status != domain.StatusCanceled {
		t.Fatalf("cancel: err = %v, status = %s", err, r.Status)
	}
	if err := r.Confirm(1); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("confirm canceled: err = %v", err)
	}
}
