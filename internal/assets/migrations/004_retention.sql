CREATE TABLE IF NOT EXISTS release_policy (
 id TEXT PRIMARY KEY REFERENCES releases(id) ON DELETE CASCADE,
 protected INTEGER NOT NULL DEFAULT 0 CHECK(protected IN (0,1)),
 removing INTEGER NOT NULL DEFAULT 0 CHECK(removing IN (0,1))
);
CREATE TABLE IF NOT EXISTS media_uploads (
 id TEXT PRIMARY KEY REFERENCES media(id) ON DELETE CASCADE,
 created TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS revisions_slug ON revisions(slug);
CREATE INDEX IF NOT EXISTS revision_media_by_media ON revision_media(media_id,revision_id);
CREATE INDEX IF NOT EXISTS releases_created ON releases(created DESC);
