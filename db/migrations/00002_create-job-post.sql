-- +goose Up
CREATE TABLE job_post (
    id INTEGER PRIMARY KEY,
    site_id INTEGER NOT NULL,
    url TEXT NOT NULL,
    title TEXT NOT NULL,
    text TEXT NOT NULL,
    published_at TEXT,
    first_seen_at TEXT NOT NULL,
    CONSTRAINT job_post_url_uq UNIQUE (url),
    CONSTRAINT job_post_site_id_fk FOREIGN KEY (site_id) REFERENCES site (id) ON DELETE CASCADE
);
CREATE INDEX job_post_site_id_idx ON job_post (site_id);

-- +goose Down
DROP TABLE job_post;
