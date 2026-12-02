-- The mail app's inbox poll. mail_mark is when the newest inbox message
-- the poll has seen was received: mail received after it is new and is
-- announced; empty until the first poll, which announces nothing.
ALTER TABLE connections ADD COLUMN mail_mark TEXT NOT NULL DEFAULT '';
ALTER TABLE connections ADD COLUMN polled_at TEXT NOT NULL DEFAULT '';
