-- 002: a SIM's limits follow the defaults in settings unless set individually.
-- NULL = follow the default (settings.sim_daily_limit / sim_total_limit).

ALTER TABLE sims ALTER COLUMN daily_limit DROP NOT NULL, ALTER COLUMN daily_limit DROP DEFAULT;
ALTER TABLE sims ALTER COLUMN total_limit DROP NOT NULL, ALTER COLUMN total_limit DROP DEFAULT;

-- Until now every SIM got a copy of the default when it was first reported.
-- Only cards an admin set individually (recorded in audit_logs) keep their values.
UPDATE sims SET daily_limit = NULL, total_limit = NULL
 WHERE NOT EXISTS (
   SELECT 1 FROM audit_logs a
    WHERE a.action = 'set_sim_limit' AND a.target_type = 'sim' AND a.target_id = sims.id
 );
