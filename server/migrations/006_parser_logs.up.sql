-- 006_parser_logs: persist per-step HTTP execution logs for link parsing and YDtwf/wcuxue verification

CREATE TABLE IF NOT EXISTS parser_logs (
    id          BIGSERIAL PRIMARY KEY,
    task_id     BIGINT      NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    step        VARCHAR(32) NOT NULL,
    attempt     INT         NOT NULL DEFAULT 1,
    proxy       VARCHAR(255),
    http_status INT         NOT NULL DEFAULT 0,
    latency_ms  INT         NOT NULL DEFAULT 0,
    payload     TEXT,
    error       TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_parser_logs_task ON parser_logs (task_id, id);
CREATE INDEX IF NOT EXISTS idx_parser_logs_time ON parser_logs (created_at DESC, id DESC);
