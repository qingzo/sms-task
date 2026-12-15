UPDATE sims SET daily_limit = COALESCE(daily_limit, (SELECT (value #>> '{}')::int FROM settings WHERE key = 'sim_daily_limit'), 100);
UPDATE sims SET total_limit = COALESCE(total_limit, (SELECT (value #>> '{}')::int FROM settings WHERE key = 'sim_total_limit'), 0);
ALTER TABLE sims ALTER COLUMN daily_limit SET NOT NULL, ALTER COLUMN daily_limit SET DEFAULT 100;
ALTER TABLE sims ALTER COLUMN total_limit SET NOT NULL, ALTER COLUMN total_limit SET DEFAULT 0;
