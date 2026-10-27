// Package domain contém as regras do módulo events, sem dependência de banco
// ou HTTP (ADR-0008).
package domain

import (
	"strings"
	"time"
	// Base de fusos embutida no binário: a validação do fuso não pode depender
	// de o servidor (ex.: um contêiner mínimo) ter a base instalada.
	_ "time/tzdata"
	"unicode/utf8"
)

// DefaultTimezone é o fuso usado quando o organizador não informa outro.
const DefaultTimezone = "America/Sao_Paulo"

const (
	maxNameLength        = 200
	maxLocationLength    = 200
	maxDescriptionLength = 5000
)

// Event é um evento com inscrições, como um pedal ou uma corrida.
type Event struct {
	ID          int64
	Name        string
	Description string
	// Location é o local do evento (cidade, ponto de largada).
	Location string
	// StartsAt é sempre em UTC; a conversão para Timezone é feita só na apresentação.
	StartsAt time.Time
	// Timezone é o nome IANA do fuso do evento, ex.: "America/Sao_Paulo".
	Timezone  string
	CreatedAt time.Time
}

// NewEventParams são os dados informados pelo organizador para criar um evento.
type NewEventParams struct {
	Name        string
	Description string
	Location    string
	StartsAt    time.Time
	Timezone    string
}

// NewEvent valida p e devolve um evento ainda não persistido (ID zero).
// now é o instante atual, recebido como parâmetro para manter o domínio
// independente do relógio do sistema.
func NewEvent(p NewEventParams, now time.Time) (Event, error) {
	name := strings.TrimSpace(p.Name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLength {
		return Event{}, ErrInvalidName
	}
	location := strings.TrimSpace(p.Location)
	if location == "" || utf8.RuneCountInString(location) > maxLocationLength {
		return Event{}, ErrInvalidLocation
	}
	description := strings.TrimSpace(p.Description)
	if utf8.RuneCountInString(description) > maxDescriptionLength {
		return Event{}, ErrInvalidDescription
	}

	timezone := strings.TrimSpace(p.Timezone)
	if timezone == "" {
		timezone = DefaultTimezone
	}
	// LoadLocation aceita "" e "Local", que não são fusos de evento.
	if timezone == "Local" {
		return Event{}, ErrInvalidTimezone
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return Event{}, ErrInvalidTimezone
	}

	if !p.StartsAt.After(now) {
		return Event{}, ErrStartsInPast
	}

	return Event{
		Name:        name,
		Description: description,
		Location:    location,
		StartsAt:    p.StartsAt.UTC(),
		Timezone:    timezone,
	}, nil
}

// HasStarted informa se o evento já começou no instante now.
func (e Event) HasStarted(now time.Time) bool {
	return !now.Before(e.StartsAt)
}

// NewCategory cria uma categoria deste evento. Categorias só podem ser
// criadas antes de o evento começar.
func (e Event) NewCategory(p NewCategoryParams, now time.Time) (Category, error) {
	if e.HasStarted(now) {
		return Category{}, ErrEventAlreadyStarted
	}
	return newCategory(e.ID, p)
}
