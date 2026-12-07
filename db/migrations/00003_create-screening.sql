-- +goose Up
CREATE TABLE screening (
    post_id INTEGER PRIMARY KEY,
    verdict TEXT NOT NULL,
    reason TEXT NOT NULL,
    rate_type TEXT NOT NULL,
    rate_min REAL,
    rate_max REAL,
    rate_currency TEXT NOT NULL,
    client_country TEXT,
    client_member_since TEXT,
    client_total_spent REAL,
    client_hire_rate REAL,
    client_avg_hourly_paid REAL,
    client_payment_verified INTEGER,
    created_at TEXT NOT NULL,
    CONSTRAINT screening_post_id_fk FOREIGN KEY (post_id) REFERENCES job_post (id) ON DELETE CASCADE,
    CONSTRAINT screening_verdict_ck CHECK (verdict IN ('keep', 'scam', 'off-target')),
    CONSTRAINT screening_rate_type_ck CHECK (rate_type IN ('hourly', 'fixed', 'salary', 'unknown'))
);

-- +goose Down
DROP TABLE screening;
