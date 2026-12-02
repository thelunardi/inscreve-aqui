package domain

import "errors"

// Erros de domínio do módulo orders. São comparáveis com errors.Is e
// traduzidos para mensagens em português na camada http.
var (
	ErrInvalidBuyerName      = errors.New("buyer name is required and must have at most 200 characters")
	ErrInvalidBuyerEmail     = errors.New("buyer email is invalid")
	ErrInvalidIdempotencyKey = errors.New("idempotency key must be a UUID")
	ErrInvalidCode           = errors.New("order code is invalid")
	ErrCodeTaken             = errors.New("order code is already in use")
	ErrNoParticipants        = errors.New("order must have at least one participant")
	ErrTooManyParticipants   = errors.New("order must have at most 10 participants")
	ErrInvalidItemPrice      = errors.New("item price must be greater than zero")
	ErrInvalidTransition     = errors.New("invalid order status transition")
	ErrNotExpiredYet         = errors.New("order has not reached its expiration time")
	ErrOrderNotFound         = errors.New("order not found")
	ErrEventClosed           = errors.New("event has already started")
	ErrCategoryNotInEvent    = errors.New("category does not belong to the event")
)
