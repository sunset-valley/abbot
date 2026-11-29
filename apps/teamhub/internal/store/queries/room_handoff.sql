-- name: IsRunStartedByDirectChatHuman :one
-- Whether the Agent's running Run in its direct chat carries something the
-- Human did there: a Message they wrote, or the result of a card they
-- decided themselves. TeamHub also writes Messages in the Human's name with a
-- card's context, such as a reminder about a card still pending, so a card's
-- context alone proves nothing; its decision must name the Human. Quiet
-- wakes, Routine fires and Task callbacks carry neither. A Room input names
-- the Messages it carries in payload invocationMessageIds.
SELECT EXISTS (
  SELECT 1
  FROM agent_local_runs run
  JOIN agent_execution_contexts context ON context.context_key=run.context_key
  JOIN agent_local_run_inputs relation ON relation.run_id=run.run_id
  JOIN agent_runtime_inputs input
    ON input.context_key=relation.context_key AND input.input_id=relation.input_id
  JOIN messages message ON message.room_id=sqlc.arg(room_id)::text
   AND (input.source_message_id=message.id
        OR jsonb_typeof(input.payload->'invocationMessageIds')='array'
           AND input.payload->'invocationMessageIds' @> to_jsonb(message.id))
  WHERE run.run_id=sqlc.arg(run_id)::text AND run.status='running'
    AND run.status_room_id=sqlc.arg(room_id)::text
    AND context.tenant_id=sqlc.arg(tenant_id)::text
    AND context.agent_actor_id=sqlc.arg(agent_actor_id)::text
    AND message.author_actor_id=sqlc.arg(human_actor_id)::text
    AND (
      message.message_kind='conversation' AND message.card_context_message_id IS NULL
      OR EXISTS (
        SELECT 1 FROM decisions decision
        WHERE decision.message_id=message.card_context_message_id
          AND decision.room_id=message.room_id
          AND decision.decided_by_actor_id=sqlc.arg(human_actor_id)::text
      )
    )
)::boolean;

-- name: CreateRoomHandoff :exec
INSERT INTO room_handoffs(id,tenant_id,origin_room_id,room_id,human_actor_id,agent_actor_id)
VALUES(sqlc.arg(id)::text,sqlc.arg(tenant_id)::text,sqlc.arg(origin_room_id)::text,
  sqlc.arg(room_id)::text,sqlc.arg(human_actor_id)::text,sqlc.arg(agent_actor_id)::text);

-- name: GetRoomHandoff :one
SELECT * FROM room_handoffs WHERE id=sqlc.arg(id)::text FOR UPDATE;

-- name: SetRoomHandoffState :exec
UPDATE room_handoffs SET state=sqlc.arg(state)::text WHERE id=sqlc.arg(id)::text;

-- name: CreateRoomHandoffReport :exec
INSERT INTO room_handoff_reports(message_id,handoff_id)
SELECT sqlc.arg(message_id)::text,handoff.id
FROM room_handoffs handoff WHERE handoff.id=sqlc.arg(handoff_id)::text;

-- name: GetRoomHandoffMember :one
-- A departed member must rejoin before continuing a cross-Room request.
SELECT actor.id,actor.tenant_id,actor.kind,actor.display_name,actor.account_id,actor.handle,actor.created_at
FROM active_room_members member
JOIN actors actor ON actor.id=member.actor_id AND actor.tenant_id=member.tenant_id
JOIN rooms room ON room.id=member.room_id AND room.deleted_at IS NULL AND room.deletion_started_at IS NULL
LEFT JOIN room_member_states state ON state.room_id=member.room_id AND state.actor_id=member.actor_id
  AND state.participation_epoch_id=member.membership_epoch_id
WHERE member.room_id=sqlc.arg(room_id)::text AND member.actor_id=sqlc.arg(actor_id)::text AND state.left_at IS NULL
FOR KEY SHARE OF member;

-- name: ListAgentMessageRoomHandoffs :many
-- Attach routing only to reports the history read already authorized.
SELECT report.message_id,handoff.id AS handoff_id,handoff.room_id,room.name AS room_name,handoff.state
FROM room_handoff_reports report
JOIN room_handoffs handoff ON handoff.id=report.handoff_id
JOIN rooms room ON room.id=handoff.room_id
WHERE report.message_id=ANY(sqlc.arg(message_ids)::text[])
  AND handoff.agent_actor_id=sqlc.arg(actor_id)::text AND handoff.tenant_id=sqlc.arg(tenant_id)::text;
