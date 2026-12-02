-- Consultas do módulo orders. Únicas tabelas acessadas: orders e
-- order_status_history (ADR-0011).

-- Grava o pedido. Se a chave de idempotência já existe, não grava nada e não
-- devolve linha (ADR-0003). Uma transação concorrente com a mesma chave
-- espera a outra terminar antes de decidir.
-- name: InsertOrder :one
INSERT INTO orders (code, event_id, buyer_name, buyer_email, total_cents, idempotency_key, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (idempotency_key) DO NOTHING
RETURNING *;

-- name: GetOrderByIdempotencyKey :one
SELECT *
  FROM orders
 WHERE idempotency_key = $1;

-- name: GetOrderByCode :one
SELECT *
  FROM orders
 WHERE code = $1;

-- name: InsertStatusHistory :exec
INSERT INTO order_status_history (order_id, from_status, to_status, actor)
VALUES ($1, sqlc.narg(from_status), $2, $3);
