-- +goose Up
CREATE TABLE reaction (
    id INTEGER PRIMARY KEY,
    pick_id INTEGER NOT NULL,
    user_id TEXT NOT NULL,
    vote INTEGER NOT NULL,
    removed_at TEXT,
    changed_at TEXT NOT NULL,
    CONSTRAINT reaction_pick_user_vote_uq UNIQUE (pick_id, user_id, vote),
    CONSTRAINT reaction_pick_id_fk FOREIGN KEY (pick_id) REFERENCES pick (id) ON DELETE CASCADE,
    CONSTRAINT reaction_vote_ck CHECK (vote IN (1, -1))
);
CREATE INDEX reaction_changed_at_idx ON reaction (changed_at);

-- +goose Down
DROP TABLE reaction;
