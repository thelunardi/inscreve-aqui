-- Consultas do módulo events. Únicas tabelas acessadas: events e categories (ADR-0011).
-- O sqlc expande * para a lista de colunas ao gerar o código.

-- name: CreateEvent :one
INSERT INTO events (name, description, location, starts_at, timezone)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetEvent :one
SELECT *
  FROM events
 WHERE id = $1;

-- name: ListEvents :many
SELECT *
  FROM events
 ORDER BY starts_at, id;

-- name: CreateCategory :one
INSERT INTO categories (event_id, name, price_cents, capacity)
VALUES ($1, $2, $3, $4)
RETURNING id, event_id, name, price_cents, capacity, slots_taken, created_at;

-- name: ListCategoriesByEvent :many
SELECT id, event_id, name, price_cents, capacity, slots_taken, created_at
  FROM categories
 WHERE event_id = $1
 ORDER BY id;

-- name: CategoryExists :one
SELECT EXISTS (SELECT 1 FROM categories WHERE id = $1);

-- Reserva atômica (ADR-0004): zero linhas afetadas significa vagas esgotadas
-- ou categoria inexistente. O lock da linha dura até o fim da transação.
-- name: ReserveSlots :execrows
UPDATE categories
   SET slots_taken = slots_taken + sqlc.arg(quantity)
 WHERE id = sqlc.arg(id)
   AND slots_taken + sqlc.arg(quantity) <= capacity;

-- name: ReleaseSlots :execrows
UPDATE categories
   SET slots_taken = slots_taken - sqlc.arg(quantity)
 WHERE id = sqlc.arg(id)
   AND slots_taken - sqlc.arg(quantity) >= 0;

-- Reserva um bloco de números de peito e devolve o último (ADR-0003).
-- name: AllocateBibNumbers :one
UPDATE events
   SET last_bib_number = last_bib_number + sqlc.arg(quantity)
 WHERE id = sqlc.arg(id)
RETURNING last_bib_number;
