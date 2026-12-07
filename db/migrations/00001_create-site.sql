-- +goose Up
CREATE TABLE site (
    id INTEGER PRIMARY KEY,
    url TEXT NOT NULL,
    feed_url TEXT NOT NULL,
    title TEXT NOT NULL,
    status TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    CONSTRAINT site_feed_url_uq UNIQUE (feed_url),
    CONSTRAINT site_status_ck CHECK (status IN ('active', 'paused'))
);

-- +goose Down
DROP TABLE site;
