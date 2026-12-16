INSERT INTO settings (key, value, updated_at)
VALUES ('max_retry', '2', NOW())
ON CONFLICT (key) DO UPDATE SET value = '2', updated_at = NOW();
