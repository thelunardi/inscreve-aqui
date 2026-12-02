-- Consultas do módulo registrations. Únicas tabelas acessadas: registrations e
-- registration_status_history (ADR-0011).

-- name: CreateRegistration :one
INSERT INTO registrations (order_id, event_id, category_id, name, cpf, birth_date, shirt_size)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.narg(shirt_size))
RETURNING *;

-- name: InsertStatusHistory :exec
INSERT INTO registration_status_history (registration_id, from_status, to_status, actor)
VALUES ($1, sqlc.narg(from_status), $2, $3);

-- name: ListRegistrationsByOrder :many
SELECT *
  FROM registrations
 WHERE order_id = $1
 ORDER BY id;

-- Trava as inscrições de um pedido até o fim da transação.
-- name: LockRegistrationsByOrder :many
SELECT *
  FROM registrations
 WHERE order_id = $1
 ORDER BY id
   FOR UPDATE;

-- Muda o status só se ele ainda for from_status, como proteção extra.
-- name: UpdateRegistrationStatus :execrows
UPDATE registrations
   SET status = sqlc.arg(status),
       bib_number = sqlc.narg(bib_number),
       updated_at = now()
 WHERE id = sqlc.arg(id)
   AND status = sqlc.arg(from_status);
