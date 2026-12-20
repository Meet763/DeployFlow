CREATE TABLE verified_builds (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id bigint NOT NULL REFERENCES projects(id),
 repository_id bigint NOT NULL,
 workflow_id bigint NOT NULL,
 run_id bigint NOT NULL,
 run_attempt integer NOT NULL CHECK(run_attempt>0),
 commit_sha text NOT NULL CHECK(commit_sha ~ '^[0-9a-f]{40}$'),
 branch text NOT NULL,
 image_repository text NOT NULL,
 image_digest text NOT NULL CHECK(image_digest ~ '^sha256:[0-9a-f]{64}$'),
 verified_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(project_id,run_id,run_attempt)
);
CREATE TABLE releases (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 build_id bigint NOT NULL UNIQUE REFERENCES verified_builds(id),
 image_repository text NOT NULL,
 image_digest text NOT NULL,
 commit_sha text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE FUNCTION forbid_release_mutation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'release records are immutable'; END $$;
CREATE TRIGGER releases_immutable BEFORE UPDATE OR DELETE ON releases FOR EACH ROW EXECUTE FUNCTION forbid_release_mutation();
CREATE TABLE environment_targets (
 environment_id bigint PRIMARY KEY REFERENCES environments(id) ON DELETE CASCADE,
 server_id bigint NOT NULL REFERENCES servers(id),
 container_port integer NOT NULL CHECK(container_port BETWEEN 1 AND 65535),
 health_path text NOT NULL CHECK(health_path ~ '^/[a-zA-Z0-9/_-]{0,200}$'),
 generation bigint NOT NULL DEFAULT 0,
 live_release_id bigint REFERENCES releases(id),
 previous_release_id bigint REFERENCES releases(id),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE deployment_jobs (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 environment_id bigint NOT NULL REFERENCES environments(id),
 server_id bigint NOT NULL REFERENCES servers(id),
 release_id bigint NOT NULL REFERENCES releases(id),
 generation bigint NOT NULL,
 idempotency_key text NOT NULL CHECK(length(idempotency_key) BETWEEN 8 AND 128),
 operation text NOT NULL CHECK(operation IN ('deploy','rollback')),
 status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','leased','checking','activating','succeeded','failed')),
 lease_owner text,
 lease_until timestamptz,
 attempts integer NOT NULL DEFAULT 0,
 max_attempts integer NOT NULL DEFAULT 3,
 failure text,
 created_at timestamptz NOT NULL DEFAULT now(),
 completed_at timestamptz,
 UNIQUE(environment_id,generation),
 UNIQUE(environment_id,idempotency_key)
);
CREATE UNIQUE INDEX deployment_one_active ON deployment_jobs(environment_id) WHERE status IN ('queued','leased','checking','activating');
CREATE INDEX deployment_claim_idx ON deployment_jobs(server_id,status,id);
CREATE TABLE deployment_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 job_id bigint NOT NULL REFERENCES deployment_jobs(id),
 actor_type text NOT NULL CHECK(actor_type IN ('user','agent','system')),
 actor_id bigint,
 event text NOT NULL,
 detail text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now()
);
