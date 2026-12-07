-- +goose Up
CREATE TABLE digest_run (
    id INTEGER PRIMARY KEY,
    status TEXT NOT NULL,
    started_at TEXT NOT NULL,
    finished_at TEXT,
    CONSTRAINT digest_run_status_ck CHECK (status IN ('running', 'done', 'failed'))
);

-- +goose Down
DROP TABLE digest_run;
