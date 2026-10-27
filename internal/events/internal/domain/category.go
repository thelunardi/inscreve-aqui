package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxCategoryNameLength = 100
	maxCapacity           = 100_000
)

// Category é uma modalidade do evento, com preço e limite de vagas próprios
// (ex.: "Pedal 40 km").
//
// Category não é carregada junto com Event para alterações: a reserva de vagas
// é um UPDATE atômico na linha da categoria (ADR-0004), e carregar e salvar o
// evento inteiro recriaria a condição de corrida que esse UPDATE evita.
type Category struct {
	ID         int64
	EventID    int64
	Name       string
	PriceCents int64
	Capacity   int
	// SlotsTaken conta vagas reservadas e confirmadas.
	SlotsTaken int
	CreatedAt  time.Time
}

// NewCategoryParams são os dados informados pelo organizador para criar uma categoria.
type NewCategoryParams struct {
	Name       string
	PriceCents int64
	Capacity   int
}

func newCategory(eventID int64, p NewCategoryParams) (Category, error) {
	name := strings.TrimSpace(p.Name)
	if name == "" || utf8.RuneCountInString(name) > maxCategoryNameLength {
		return Category{}, ErrInvalidCategoryName
	}
	// Sem categorias gratuitas no MVP: todo pedido passa por um pagamento Pix.
	if p.PriceCents <= 0 {
		return Category{}, ErrInvalidPrice
	}
	if p.Capacity < 1 || p.Capacity > maxCapacity {
		return Category{}, ErrInvalidCapacity
	}
	return Category{
		EventID:    eventID,
		Name:       name,
		PriceCents: p.PriceCents,
		Capacity:   p.Capacity,
	}, nil
}

// AvailableSlots é o número de vagas ainda livres. É só informativo: a
// garantia contra overbooking é o UPDATE atômico do ADR-0004, não esta conta.
func (c Category) AvailableSlots() int {
	return c.Capacity - c.SlotsTaken
}

// ValidateQuantity verifica a quantidade de vagas pedida em uma reserva ou liberação.
func ValidateQuantity(n int) error {
	if n <= 0 {
		return ErrInvalidQuantity
	}
	return nil
}
