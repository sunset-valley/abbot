-- +goose Up
-- Abbot: where each Human last stopped reading a Document, so reopening it
-- can return there on any device. Abbot's own migrations number from
-- 10000001 so they never collide with upstream Linger's sequence; the
-- migration runner applies upstream migrations out of order after them.
CREATE TABLE public.abbot_document_read_positions (
    document_id text NOT NULL REFERENCES public.documents(id) ON DELETE CASCADE,
    actor_id text NOT NULL REFERENCES public.actors(id) ON DELETE CASCADE,
    anchor text CHECK (anchor IS NULL OR char_length(anchor) BETWEEN 1 AND 256),
    anchor_offset double precision NOT NULL DEFAULT 0
        CHECK (anchor_offset >= 0 AND anchor_offset <= 1),
    progress double precision NOT NULL
        CHECK (progress >= 0 AND progress <= 1),
    updated_at timestamp with time zone NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (document_id, actor_id)
);

CREATE INDEX abbot_document_read_positions_actor_idx
    ON public.abbot_document_read_positions (actor_id);

-- +goose Down
DROP TABLE public.abbot_document_read_positions;
