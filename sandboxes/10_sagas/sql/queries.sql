-- name: UpsertSagaExecution :exec
INSERT INTO saga_executions (order_id, sku, quantity, amount_cents, status, last_step, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (order_id) DO UPDATE
SET status = EXCLUDED.status,
    last_step = EXCLUDED.last_step,
    updated_at = EXCLUDED.updated_at;

-- name: GetSagaExecution :one
SELECT order_id, sku, quantity, amount_cents, status, last_step, updated_at
FROM saga_executions
WHERE order_id = $1;

-- name: ListSagaExecutions :many
SELECT order_id, sku, quantity, amount_cents, status, last_step, updated_at
FROM saga_executions
ORDER BY updated_at DESC;
