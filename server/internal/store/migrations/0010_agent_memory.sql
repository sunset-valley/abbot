-- Agent memory shares the wiki's revision table: scope '' is the shared
-- wiki, 'agent:<id>' one agent's own memory.
ALTER TABLE wiki_revisions ADD COLUMN scope TEXT NOT NULL DEFAULT '';
CREATE INDEX wiki_revisions_scope_path ON wiki_revisions(scope, path, id);
