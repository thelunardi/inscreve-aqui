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

-- Trava o próximo pedido vencido que nenhuma outra transação esteja usando.
-- SKIP LOCKED deixa vários workers rodarem juntos sem esperar um pelo outro.
-- O status é literal para o PostgreSQL usar o índice parcial
-- ix_orders_awaiting_expires. skip_ids são pedidos que já falharam nesta rodada.
-- name: LockNextDueOrder :one
SELECT *
  FROM orders
 WHERE status = 'awaiting_payment'
   AND expires_at <= sqlc.arg(now)
   AND NOT (id = ANY (sqlc.arg(skip_ids)::bigint[]))
 ORDER BY expires_at, id
 LIMIT 1
   FOR UPDATE SKIP LOCKED;

-- Muda o status só se ele ainda for from_status, como proteção extra.
-- name: UpdateOrderStatus :execrows
UPDATE orders
   SET status = sqlc.arg(status),
       paid_at = sqlc.narg(paid_at),
       updated_at = now()
 WHERE id = sqlc.arg(id)
   AND status = sqlc.arg(from_status);
