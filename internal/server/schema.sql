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
