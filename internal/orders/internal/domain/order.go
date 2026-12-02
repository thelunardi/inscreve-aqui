// Package domain contém as regras do módulo orders, sem dependência de banco
// ou HTTP (ADR-0008).
package domain

import (
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Status de um pedido (CLAUDE.md, regra 2).
type Status string

const (
	StatusAwaitingPayment Status = "awaiting_payment"
	StatusPaid            Status = "paid"
	StatusExpired         Status = "expired"
)

const (
	// ReservationTTL é quanto tempo as vagas ficam reservadas esperando o
	// pagamento. Precisa ser maior que a expiração da cobrança Pix (ADR-0004).
	ReservationTTL = 30 * time.Minute
	// MaxParticipants limita quantas vagas um único pedido pode segurar sem pagar.
	MaxParticipants = 10

	maxBuyerNameLength = 200
	maxEmailLength     = 254
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Buyer é quem paga o pedido, que pode ser diferente dos participantes (ADR-0002).
type Buyer struct {
	Name  string
	Email string
}

// Order é a transação de compra: comprador, valor, prazo e status do
// pagamento (ADR-0002). Um pedido gera uma ou mais inscrições.
type Order struct {
	ID int64
	// Code é o código público do comprovante, ex.: "K7QM-3XPT".
	Code    string
	EventID int64
	Buyer   Buyer
	// TotalCents é a soma dos preços das categorias de cada participante.
	TotalCents     int64
	Status         Status
	IdempotencyKey string
	ExpiresAt      time.Time
	// PaidAt é zero enquanto o pedido não está pago.
	PaidAt    time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewOrderParams são os dados de um pedido novo. ItemPrices tem o preço da
// categoria de cada participante, na mesma ordem dos participantes.
type NewOrderParams struct {
	EventID        int64
	Buyer          Buyer
	IdempotencyKey string
	ItemPrices     []int64
}

// NewOrder valida p e devolve um pedido ainda não persistido, aguardando
// pagamento, que expira em ReservationTTL. code vem de NewCode.
func NewOrder(p NewOrderParams, code string, now time.Time) (Order, error) {
	buyer, err := validateBuyer(p.Buyer)
	if err != nil {
		return Order{}, err
	}
	key := strings.ToLower(strings.TrimSpace(p.IdempotencyKey))
	if !uuidPattern.MatchString(key) {
		return Order{}, ErrInvalidIdempotencyKey
	}
	switch n := len(p.ItemPrices); {
	case n == 0:
		return Order{}, ErrNoParticipants
	case n > MaxParticipants:
		return Order{}, ErrTooManyParticipants
	}
	var total int64
	for _, price := range p.ItemPrices {
		if price <= 0 {
			return Order{}, ErrInvalidItemPrice
		}
		total += price
	}
	if _, err := NormalizeCode(code); err != nil {
		return Order{}, err
	}
	return Order{
		Code:           code,
		EventID:        p.EventID,
		Buyer:          buyer,
		TotalCents:     total,
		Status:         StatusAwaitingPayment,
		IdempotencyKey: key,
		ExpiresAt:      now.Add(ReservationTTL).UTC(),
	}, nil
}

func validateBuyer(b Buyer) (Buyer, error) {
	name := strings.TrimSpace(b.Name)
	if name == "" || utf8.RuneCountInString(name) > maxBuyerNameLength {
		return Buyer{}, ErrInvalidBuyerName
	}
	email := strings.ToLower(strings.TrimSpace(b.Email))
	addr, err := mail.ParseAddress(email)
	// Exige só o endereço, sem nome de exibição ("Fulano <a@b.com>").
	if err != nil || addr.Address != email || len(email) > maxEmailLength || !strings.Contains(email[strings.LastIndex(email, "@"):], ".") {
		return Buyer{}, ErrInvalidBuyerEmail
	}
	return Buyer{Name: name, Email: email}, nil
}

// MarkPaid marca o pedido como pago em now. Só pedidos aguardando pagamento
// podem ser pagos; o caminho de um pagamento que chega depois da expiração
// será decidido junto com o módulo payments (ADR-0005).
func (o *Order) MarkPaid(now time.Time) error {
	if o.Status != StatusAwaitingPayment {
		return ErrInvalidTransition
	}
	o.Status = StatusPaid
	o.PaidAt = now.UTC()
	return nil
}

// Expire marca como expirado um pedido não pago cujo prazo já passou.
func (o *Order) Expire(now time.Time) error {
	if o.Status != StatusAwaitingPayment {
		return ErrInvalidTransition
	}
	if now.Before(o.ExpiresAt) {
		return ErrNotExpiredYet
	}
	o.Status = StatusExpired
	return nil
}
