-- +goose Up
CREATE TABLE pick (
    id INTEGER PRIMARY KEY,
    post_id INTEGER NOT NULL,
    run_id INTEGER NOT NULL,
    channel_id TEXT NOT NULL,
    message_ts TEXT NOT NULL,
    fit TEXT NOT NULL,
    created_at TEXT NOT NULL,
    CONSTRAINT pick_post_id_uq UNIQUE (post_id),
    CONSTRAINT pick_message_uq UNIQUE (channel_id, message_ts),
    CONSTRAINT pick_post_id_fk FOREIGN KEY (post_id) REFERENCES job_post (id) ON DELETE CASCADE,
    CONSTRAINT pick_run_id_fk FOREIGN KEY (run_id) REFERENCES digest_run (id)
);
CREATE INDEX pick_run_id_idx ON pick (run_id);

-- +goose Down
DROP TABLE pick;
