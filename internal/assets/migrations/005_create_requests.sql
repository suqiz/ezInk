CREATE TABLE create_requests (
  key TEXT PRIMARY KEY,
  content_id INTEGER NOT NULL REFERENCES content(id),
  revision_id INTEGER NOT NULL REFERENCES revisions(id)
);
