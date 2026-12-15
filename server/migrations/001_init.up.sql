-- 001_init: core schema

CREATE TABLE admins (
    id          BIGSERIAL PRIMARY KEY,
    username    VARCHAR(64)  NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    role        VARCHAR(32)  NOT NULL DEFAULT 'admin',
    status      VARCHAR(16)  NOT NULL DEFAULT 'active',
    last_login_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE TABLE cards (
    id          BIGSERIAL PRIMARY KEY,
    code        VARCHAR(32)  NOT NULL UNIQUE,
    total       INT          NOT NULL DEFAULT 0,
    used        INT          NOT NULL DEFAULT 0,
    frozen      INT          NOT NULL DEFAULT 0,
    status      VARCHAR(16)  NOT NULL DEFAULT 'active',
    expires_at  TIMESTAMPTZ,
    batch_no    VARCHAR(64),
    remark      TEXT,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_cards_code   ON cards (code);
CREATE INDEX idx_cards_batch  ON cards (batch_no);
CREATE INDEX idx_cards_status ON cards (status);

CREATE TABLE card_ledger (
    id            BIGSERIAL PRIMARY KEY,
    card_id       BIGINT      NOT NULL REFERENCES cards(id),
    type          VARCHAR(16) NOT NULL,
    delta         INT         NOT NULL,
    balance_after INT         NOT NULL,
    task_id       BIGINT,
    operator_type VARCHAR(16),
    operator_id   BIGINT,
    remark        TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_ledger_card ON card_ledger (card_id, created_at DESC);

CREATE TABLE devices (
    id               BIGSERIAL PRIMARY KEY,
    name             VARCHAR(64),
    reg_code         VARCHAR(64) UNIQUE,
    token_hash       VARCHAR(255),
    status           VARCHAR(16)  NOT NULL DEFAULT 'offline',
    last_heartbeat_at TIMESTAMPTZ,
    app_version      VARCHAR(32),
    ip               VARCHAR(64),
    meta             JSONB,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE TABLE sims (
    id           BIGSERIAL PRIMARY KEY,
    device_id    BIGINT      NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    slot         INT         NOT NULL DEFAULT 0,
    phone_number VARCHAR(32) NOT NULL,
    iccid        VARCHAR(32),
    carrier      VARCHAR(16),
    status       VARCHAR(16) NOT NULL DEFAULT 'active',
    total_limit  INT         NOT NULL DEFAULT 0,
    total_sent   INT         NOT NULL DEFAULT 0,
    daily_limit  INT         NOT NULL DEFAULT 100,
    sent_today   INT         NOT NULL DEFAULT 0,
    fail_streak  INT         NOT NULL DEFAULT 0,
    last_sent_at TIMESTAMPTZ,
    cool_until   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(device_id, slot)
);
CREATE INDEX idx_sims_device ON sims (device_id);
CREATE INDEX idx_sims_phone  ON sims (phone_number);

CREATE TABLE tasks (
    id              BIGSERIAL PRIMARY KEY,
    task_no         VARCHAR(32) NOT NULL UNIQUE,
    card_id         BIGINT      NOT NULL REFERENCES cards(id),
    source_url      TEXT        NOT NULL,
    target_phone    VARCHAR(32),
    content         TEXT,
    status          VARCHAR(16) NOT NULL DEFAULT 'pending',
    priority        INT         NOT NULL DEFAULT 0,
    sim_id          BIGINT      REFERENCES sims(id),
    device_id       BIGINT      REFERENCES devices(id),
    attempt         INT         NOT NULL DEFAULT 0,
    max_retry       INT         NOT NULL DEFAULT 2,
    expire_at       TIMESTAMPTZ,
    lease_until     TIMESTAMPTZ,
    finished_at     TIMESTAMPTZ,
    fail_reason     TEXT,
    idempotency_key VARCHAR(64),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_tasks_status   ON tasks (status);
CREATE INDEX idx_tasks_card     ON tasks (card_id);
CREATE INDEX idx_tasks_expire   ON tasks (expire_at) WHERE status = 'queued';
CREATE INDEX idx_tasks_lease    ON tasks (lease_until) WHERE status = 'assigned';
CREATE INDEX idx_tasks_idempot  ON tasks (idempotency_key) WHERE idempotency_key IS NOT NULL;

CREATE TABLE task_events (
    id          BIGSERIAL PRIMARY KEY,
    task_id     BIGINT      NOT NULL REFERENCES tasks(id),
    from_status VARCHAR(16),
    to_status   VARCHAR(16) NOT NULL,
    actor_type  VARCHAR(16),
    actor_id    BIGINT,
    sim_id      BIGINT,
    device_id   BIGINT,
    detail      JSONB,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_tevents_task ON task_events (task_id, created_at);

CREATE TABLE sim_daily_stats (
    id      BIGSERIAL PRIMARY KEY,
    sim_id  BIGINT NOT NULL REFERENCES sims(id) ON DELETE CASCADE,
    date    DATE   NOT NULL,
    sent    INT    NOT NULL DEFAULT 0,
    success INT    NOT NULL DEFAULT 0,
    failed  INT    NOT NULL DEFAULT 0,
    UNIQUE(sim_id, date)
);

CREATE TABLE device_events (
    id        BIGSERIAL PRIMARY KEY,
    device_id BIGINT      NOT NULL REFERENCES devices(id),
    sim_id    BIGINT,
    type      VARCHAR(32) NOT NULL,
    detail    JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_devents_device ON device_events (device_id, created_at DESC);

CREATE TABLE settings (
    key        VARCHAR(64) PRIMARY KEY,
    value      JSONB       NOT NULL,
    updated_by BIGINT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE audit_logs (
    id          BIGSERIAL PRIMARY KEY,
    admin_id    BIGINT,
    action      VARCHAR(64) NOT NULL,
    target_type VARCHAR(32),
    target_id   BIGINT,
    before_data JSONB,
    after_data  JSONB,
    ip          VARCHAR(64),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_audit_time ON audit_logs (created_at DESC);

-- Seed default admin (password: admin123)
INSERT INTO admins (username, password_hash, role)
VALUES ('admin', '$2a$10$GYR7jw8s20bvXd28D.7C..0Re3FGqS0m8bYUXTo48/2gKG7bY.iAa', 'superadmin');

-- Seed default settings
INSERT INTO settings (key, value) VALUES
    ('task_expire_minutes',      '5'),
    ('ack_timeout_seconds',      '20'),
    ('max_retry',                '2'),
    ('sim_daily_limit',          '100'),
    ('sim_total_limit',          '0'),
    ('send_interval_seconds',    '60'),
    ('fuse_threshold',           '3'),
    ('fuse_duration_minutes',    '30'),
    ('heartbeat_timeout_seconds','90');
