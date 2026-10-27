package domain

import "errors"

// Erros de domínio do módulo events. São comparáveis com errors.Is e
// traduzidos para mensagens em português na camada http.
var (
	ErrInvalidName         = errors.New("event name is required and must have at most 200 characters")
	ErrInvalidLocation     = errors.New("event location is required and must have at most 200 characters")
	ErrInvalidDescription  = errors.New("event description must have at most 5000 characters")
	ErrInvalidTimezone     = errors.New("event timezone is not a valid IANA time zone")
	ErrStartsInPast        = errors.New("event must start in the future")
	ErrEventAlreadyStarted = errors.New("event has already started")
	ErrEventNotFound       = errors.New("event not found")

	ErrInvalidCategoryName = errors.New("category name is required and must have at most 100 characters")
	ErrInvalidPrice        = errors.New("category price must be greater than zero")
	ErrInvalidCapacity     = errors.New("category capacity must be between 1 and 100000")
	ErrCategoryNameTaken   = errors.New("event already has a category with this name")
	ErrCategoryNotFound    = errors.New("category not found")

	ErrInvalidQuantity = errors.New("quantity must be greater than zero")
	ErrSoldOut         = errors.New("not enough slots available in category")
)
