-- +goose Up
-- Abbot: Runtimes a Computer's owner turned off in Settings. A row means off;
-- every Runtime without one stays on, so existing Computers need no backfill.
-- New Agents and Another Me cannot be placed on a Runtime that is off. The
-- Computer still detects and reports it.
CREATE TABLE public.abbot_local_computer_disabled_runtimes (
    computer_id text NOT NULL REFERENCES public.local_computers(computer_id) ON DELETE CASCADE,
    runtime_type text NOT NULL
        -- TeamHub checks the type against the Runtimes it supports; the shape
        -- check keeps a later upstream Runtime from needing a migration here.
        CHECK (runtime_type ~ '^[a-z][a-z0-9_-]{0,31}$'),
    disabled_at timestamp with time zone NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (computer_id, runtime_type)
);

-- +goose Down
DROP TABLE public.abbot_local_computer_disabled_runtimes;
