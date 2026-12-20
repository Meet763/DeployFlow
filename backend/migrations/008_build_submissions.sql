CREATE TABLE build_submissions (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL REFERENCES projects(id),
 repository_id bigint NOT NULL,
 installation_id bigint,
 workflow_id bigint NOT NULL,
 run_id bigint NOT NULL,
 run_attempt integer NOT NULL,
 commit_sha text NOT NULL,
 branch text NOT NULL,
 image_repository text NOT NULL,
 image_digest text NOT NULL,
 status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','verified','rejected')),
 failure text NOT NULL DEFAULT '',
 submitted_at timestamptz NOT NULL DEFAULT now(),
 checked_at timestamptz,
 UNIQUE(project_id,run_id,run_attempt)
);
CREATE INDEX build_submissions_pending ON build_submissions(id) WHERE status='pending';
