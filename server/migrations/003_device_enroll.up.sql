-- 003: phones apply to join and an admin approves them, instead of typing a registration code.

CREATE TABLE device_enrollments (
    id           BIGSERIAL PRIMARY KEY,
    device_key   VARCHAR(64) NOT NULL UNIQUE,  -- random id the app generates once and keeps
    pair_code    VARCHAR(8)  NOT NULL,         -- shown on the phone, matched by the admin
    model        VARCHAR(64) NOT NULL DEFAULT '',
    app_version  VARCHAR(32) NOT NULL DEFAULT '',
    ip           VARCHAR(64) NOT NULL DEFAULT '',
    status       VARCHAR(16) NOT NULL DEFAULT 'pending',  -- pending, approved, rejected
    device_id    BIGINT REFERENCES devices(id) ON DELETE CASCADE,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_enroll_pending ON device_enrollments (last_seen_at) WHERE status = 'pending';

-- Registration codes nobody used are no longer reachable.
DELETE FROM devices WHERE reg_code IS NOT NULL AND token_hash IS NULL;
