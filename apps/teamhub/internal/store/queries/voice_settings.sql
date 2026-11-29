-- name: GetVoiceSettings :one
SELECT account_id, tenant_id, speech_provider, language, silence_timeout_seconds, updated_at
FROM voice_settings
WHERE account_id = sqlc.arg(account_id)::text
  AND tenant_id = sqlc.arg(tenant_id)::text;

-- name: UpsertVoiceSettings :one
INSERT INTO voice_settings(
  account_id, tenant_id, speech_provider, language, silence_timeout_seconds, updated_at
) VALUES (
  sqlc.arg(account_id)::text,
  sqlc.arg(tenant_id)::text,
  sqlc.arg(speech_provider)::text,
  sqlc.arg(language)::text,
  sqlc.arg(silence_timeout_seconds)::integer,
  clock_timestamp()
)
ON CONFLICT (account_id, tenant_id) DO UPDATE
SET speech_provider = EXCLUDED.speech_provider,
    language = EXCLUDED.language,
    silence_timeout_seconds = EXCLUDED.silence_timeout_seconds,
    updated_at = EXCLUDED.updated_at
RETURNING account_id, tenant_id, speech_provider, language, silence_timeout_seconds, updated_at;
