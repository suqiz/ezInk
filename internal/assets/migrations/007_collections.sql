CREATE TABLE collections (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL COLLATE NOCASE UNIQUE CHECK(length(name)>0 AND length(name)<=80)
);
CREATE TABLE collection_media (
 collection_id INTEGER NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
 media_id TEXT NOT NULL REFERENCES media(id) ON DELETE CASCADE,
 PRIMARY KEY(collection_id,media_id)
);
CREATE INDEX collection_media_by_media ON collection_media(media_id,collection_id);
