-- 007_no_auto_retry: disable automatic task retry by default (fail once -> failed immediately)

INSERT INTO settings (key, value, updated_at)
VALUES ('max_retry', '0', NOW())
ON CONFLICT (key) DO UPDATE SET value = '0', updated_at = NOW();
