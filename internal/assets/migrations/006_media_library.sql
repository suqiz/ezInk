CREATE TABLE media_library (
 media_id TEXT PRIMARY KEY REFERENCES media(id) ON DELETE CASCADE,
 display_name TEXT NOT NULL DEFAULT '',
 description TEXT NOT NULL DEFAULT '',
 source_bytes INTEGER CHECK(source_bytes IS NULL OR source_bytes >= 0)
);
CREATE INDEX media_digest_available ON media(digest, original_available, id);
CREATE INDEX source_media_by_media ON source_media(media_id);
CREATE INDEX media_uploads_created ON media_uploads(created, id);
CREATE INDEX media_library_size ON media_library(source_bytes, media_id);
