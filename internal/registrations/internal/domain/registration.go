// Package domain contém as regras do módulo registrations, sem dependência de
// banco ou HTTP (ADR-0008).
package domain

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Status de uma inscrição (CLAUDE.md, regra 2).
type Status string

const (
	StatusReserved  Status = "reserved"
	StatusConfirmed Status = "confirmed"
	StatusCanceled  Status = "canceled"
)

// ShirtSizes são os tamanhos de camiseta aceitos no MVP.
var ShirtSizes = []string{"PP", "P", "M", "G", "GG", "XGG"}

const (
	maxParticipantNameLength = 200
	maxAgeYears              = 120
)

// Registration é uma pessoa inscrita em um evento (ADR-0002). É criada como
// reserved no checkout e muda de status só pelos métodos de transição.
type Registration struct {
	ID         int64
	OrderID    int64
	EventID    int64
	CategoryID int64
	Name       string
	CPF        CPF
	// BirthDate é só a data, em UTC à meia-noite.
	BirthDate time.Time
	// ShirtSize é vazio quando não informado.
	ShirtSize string
	// BibNumber é zero até a confirmação.
	BibNumber int
	Status    Status
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewParticipant são os dados de um participante informados no checkout.
type NewParticipant struct {
	CategoryID int64
	Name       string
	CPF        string
	BirthDate  time.Time
	ShirtSize  string
}

// NewRegistrations valida os participantes de um pedido e devolve as
// inscrições ainda não persistidas, com status reserved. Erros de um
// participante vêm em um *ParticipantError com a posição dele na lista.
func NewRegistrations(orderID, eventID int64, participants []NewParticipant, now time.Time) ([]Registration, error) {
	if len(participants) == 0 {
		return nil, ErrNoParticipants
	}
	regs := make([]Registration, len(participants))
	seen := make(map[string]bool, len(participants))
	for i, p := range participants {
		r, err := newRegistration(orderID, eventID, p, now)
		if err != nil {
			return nil, &ParticipantError{Index: i, Err: err}
		}
		if seen[r.CPF.Digits()] {
			return nil, &ParticipantError{Index: i, Err: ErrDuplicateCPFInOrder}
		}
		seen[r.CPF.Digits()] = true
		regs[i] = r
	}
	return regs, nil
}

func newRegistration(orderID, eventID int64, p NewParticipant, now time.Time) (Registration, error) {
	if p.CategoryID <= 0 {
		return Registration{}, ErrInvalidCategory
	}
	name := strings.TrimSpace(p.Name)
	if name == "" || utf8.RuneCountInString(name) > maxParticipantNameLength {
		return Registration{}, ErrInvalidParticipantName
	}
	cpf, err := ParseCPF(p.CPF)
	if err != nil {
		return Registration{}, err
	}
	birthDate := dateOnly(p.BirthDate)
	today := dateOnly(now)
	if !birthDate.Before(today) || birthDate.Before(today.AddDate(-maxAgeYears, 0, 0)) {
		return Registration{}, ErrInvalidBirthDate
	}
	size := strings.ToUpper(strings.TrimSpace(p.ShirtSize))
	if size != "" && !slices.Contains(ShirtSizes, size) {
		return Registration{}, ErrInvalidShirtSize
	}
	return Registration{
		OrderID:    orderID,
		EventID:    eventID,
		CategoryID: p.CategoryID,
		Name:       name,
		CPF:        cpf,
		BirthDate:  birthDate,
		ShirtSize:  size,
		Status:     StatusReserved,
	}, nil
}

// Confirm confirma a inscrição com o número de peito bib, atribuído uma única
// vez (CLAUDE.md, regra 8). Só inscrições reserved podem ser confirmadas.
func (r *Registration) Confirm(bib int) error {
	if r.Status != StatusReserved {
		return ErrInvalidTransition
	}
	if bib <= 0 {
		return ErrInvalidBibNumber
	}
	r.Status = StatusConfirmed
	r.BibNumber = bib
	return nil
}

// Cancel cancela uma inscrição reservada, ex.: quando o pedido expira.
func (r *Registration) Cancel() error {
	if r.Status != StatusReserved {
		return ErrInvalidTransition
	}
	r.Status = StatusCanceled
	return nil
}

// dateOnly descarta a hora, mantendo a data do calendário em UTC.
func dateOnly(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
