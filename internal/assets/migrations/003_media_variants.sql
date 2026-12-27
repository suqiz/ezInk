ALTER TABLE media ADD COLUMN original_available INTEGER NOT NULL DEFAULT 0 CHECK(original_available IN (0,1));
CREATE TABLE media_variants (
 media_id TEXT NOT NULL REFERENCES media(id) ON DELETE CASCADE,
 role TEXT NOT NULL CHECK(role IN ('body','thumb')),
 width INTEGER NOT NULL, height INTEGER NOT NULL, mime TEXT NOT NULL,
 digest TEXT NOT NULL, storage TEXT NOT NULL,
 PRIMARY KEY(media_id,role,width)
);
