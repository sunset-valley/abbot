-- name: ListDisabledLocalComputerRuntimes :many
SELECT computer_id, runtime_type
FROM abbot_local_computer_disabled_runtimes
WHERE computer_id = ANY(sqlc.arg(computer_ids)::text[]);

-- name: IsLocalComputerRuntimeDisabled :one
SELECT EXISTS (
    SELECT 1 FROM abbot_local_computer_disabled_runtimes
    WHERE computer_id = sqlc.arg(computer_id)::text AND runtime_type = sqlc.arg(runtime_type)::text
)::boolean AS disabled;

-- name: DisableLocalComputerRuntime :exec
INSERT INTO abbot_local_computer_disabled_runtimes (computer_id, runtime_type)
VALUES (sqlc.arg(computer_id)::text, sqlc.arg(runtime_type)::text)
ON CONFLICT DO NOTHING;

-- name: EnableLocalComputerRuntime :exec
DELETE FROM abbot_local_computer_disabled_runtimes
WHERE computer_id = sqlc.arg(computer_id)::text AND runtime_type = sqlc.arg(runtime_type)::text;

-- name: ListActiveAgentsOnLocalComputerRuntime :many
-- The active Agents a Runtime switch would strand, in name order.
SELECT registration.actor_id, actor.display_name
FROM agent_registrations registration
JOIN actors actor ON actor.id = registration.actor_id AND actor.tenant_id = registration.tenant_id
WHERE registration.tenant_id = sqlc.arg(tenant_id)::text
  AND registration.computer_id = sqlc.arg(computer_id)::text
  AND registration.local_runtime_type = sqlc.arg(runtime_type)::text
  AND registration.status = 'active'
ORDER BY actor.display_name, registration.actor_id;
