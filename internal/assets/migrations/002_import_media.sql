CREATE TABLE source_media (source TEXT NOT NULL, source_id TEXT NOT NULL, digest TEXT NOT NULL, media_id TEXT NOT NULL REFERENCES media(id), PRIMARY KEY(source,source_id));
