CREATE TABLE IF NOT EXISTS git_compose_schema (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 version integer NOT NULL
);
INSERT INTO git_compose_schema VALUES (true, 1) ON CONFLICT DO NOTHING;
CREATE TABLE IF NOT EXISTS git_compose_jobs (
 id text PRIMARY KEY,
 repository text NOT NULL,
 composition text NOT NULL,
 action text NOT NULL CHECK (action IN ('reconcile', 'promote')),
 revision text NOT NULL,
 expected text NOT NULL,
 state text NOT NULL CHECK (state IN ('queued', 'running', 'completed', 'needs_inspection')),
 result jsonb,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS git_compose_one_active_repository
 ON git_compose_jobs (repository) WHERE state IN ('queued', 'running');
-- Additive v1 -> v2 migration, under the instance lock and startup transaction.
ALTER TABLE git_compose_jobs ADD COLUMN IF NOT EXISTS trigger text NOT NULL DEFAULT 'api'
 CHECK (trigger IN ('api', 'poll'));
ALTER TABLE git_compose_jobs ADD COLUMN IF NOT EXISTS inspection_version text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS git_compose_pending_inspection
 ON git_compose_jobs (repository) WHERE state='needs_inspection' AND inspection_version='';
UPDATE git_compose_schema SET version=2 WHERE singleton;
-- Additive v2 -> v3 migration; only the trigger constraint is replaced.
ALTER TABLE git_compose_jobs DROP CONSTRAINT IF EXISTS git_compose_jobs_trigger_check;
ALTER TABLE git_compose_jobs ADD CONSTRAINT git_compose_jobs_trigger_check
 CHECK (trigger IN ('api', 'poll', 'webhook'));
ALTER TABLE git_compose_jobs ADD COLUMN IF NOT EXISTS request_digest text NOT NULL DEFAULT '';
UPDATE git_compose_schema SET version=3 WHERE singleton;
-- Additive v3 -> v4: keep request identities while compacting large results.
ALTER TABLE git_compose_jobs ADD COLUMN IF NOT EXISTS result_compacted boolean NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS git_compose_retention_candidates
 ON git_compose_jobs (updated_at,id) WHERE state='completed' AND NOT result_compacted;
UPDATE git_compose_schema SET version=4 WHERE singleton;
-- v5: restored operational state requires an explicit current Git inspection.
CREATE TABLE IF NOT EXISTS git_compose_recovery (
 repository text NOT NULL,
 composition text NOT NULL,
 backup_id text NOT NULL,
 inspection_version text NOT NULL DEFAULT '',
 PRIMARY KEY (repository, composition)
);
UPDATE git_compose_schema SET version=5 WHERE singleton;
