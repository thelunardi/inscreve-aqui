package domain

import (
	"errors"
	"fmt"
)

// Erros de domínio do módulo registrations. São comparáveis com errors.Is e
// traduzidos para mensagens em português na camada http. Nenhum deles inclui
// dados pessoais (CLAUDE.md, LGPD).
var (
	ErrNoParticipants         = errors.New("at least one participant is required")
	ErrInvalidParticipantName = errors.New("participant name is required and must have at most 200 characters")
	ErrInvalidCPF             = errors.New("cpf is invalid")
	ErrInvalidBirthDate       = errors.New("birth date must be in the past and at most 120 years ago")
	ErrInvalidShirtSize       = errors.New("shirt size must be one of PP, P, M, G, GG, XGG")
	ErrInvalidCategory        = errors.New("category is required and must belong to the event")
	ErrDuplicateCPFInOrder    = errors.New("the same cpf appears more than once in the order")
	ErrCPFAlreadyRegistered   = errors.New("cpf is already registered in this event")
	ErrInvalidTransition      = errors.New("invalid registration status transition")
	ErrInvalidBibNumber       = errors.New("bib number must be greater than zero")
)

// ParticipantError indica qual participante do pedido causou o erro, sem
// expor os dados dele. Index começa em zero.
type ParticipantError struct {
	Index int
	Err   error
}

func (e *ParticipantError) Error() string {
	return fmt.Sprintf("participant %d: %v", e.Index+1, e.Err)
}

func (e *ParticipantError) Unwrap() error { return e.Err }
