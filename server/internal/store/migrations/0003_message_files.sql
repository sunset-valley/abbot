-- JSON array of room file paths an agent's turn created or changed.
ALTER TABLE messages ADD COLUMN files TEXT NOT NULL DEFAULT '[]';
