CREATE TABLE workspace_settings (
 workspace_id bigint PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
 version bigint NOT NULL DEFAULT 1,
 trash_retention_days integer NOT NULL DEFAULT 14 CHECK(trash_retention_days BETWEEN 1 AND 90),
 backup_retention_days integer NOT NULL DEFAULT 14 CHECK(backup_retention_days BETWEEN 1 AND 365),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE credential_references (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 100),
 purpose text NOT NULL CHECK(purpose IN ('database','registry','backup_storage','application')),
 agent_key text NOT NULL CHECK(agent_key ~ '^[A-Z][A-Z0-9_]{1,63}$'),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(workspace_id,name), UNIQUE(workspace_id,purpose,agent_key)
);
CREATE TABLE file_roots (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 server_id bigint NOT NULL REFERENCES servers(id),
 environment_id bigint REFERENCES environments(id),
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 100),
 alias text NOT NULL CHECK(alias ~ '^[A-Z][A-Z0-9_]{1,31}$'),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(server_id,workspace_id,alias)
);
CREATE TABLE database_targets (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 server_id bigint NOT NULL REFERENCES servers(id),
 environment_id bigint REFERENCES environments(id),
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 100),
 alias text NOT NULL CHECK(alias ~ '^[A-Z][A-Z0-9_]{1,31}$'),
 interval_hours integer NOT NULL DEFAULT 24 CHECK(interval_hours BETWEEN 1 AND 168),
 retention_days integer NOT NULL DEFAULT 14 CHECK(retention_days BETWEEN 1 AND 365),
 next_run_at timestamptz NOT NULL DEFAULT (now()+interval '24 hours'),
 enabled boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(server_id,workspace_id,alias)
);
CREATE TABLE operation_jobs (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 workspace_id bigint NOT NULL REFERENCES workspaces(id),
 server_id bigint NOT NULL REFERENCES servers(id),
 file_root_id bigint REFERENCES file_roots(id),
 database_target_id bigint REFERENCES database_targets(id),
 kind text NOT NULL CHECK(kind IN ('file_list','file_stat','file_trash','file_restore','backup','restore_test')),
 status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','leased','succeeded','failed')),
 args jsonb NOT NULL DEFAULT '{}'::jsonb,
 result jsonb,
 error_code text,
 lease_owner text,
 lease_until timestamptz,
 attempts integer NOT NULL DEFAULT 0,
 max_attempts integer NOT NULL DEFAULT 3,
 requested_by bigint REFERENCES identity_users(id),
 idempotency_key text,
 created_at timestamptz NOT NULL DEFAULT now(),
 completed_at timestamptz,
 CHECK ((file_root_id IS NOT NULL)::integer + (database_target_id IS NOT NULL)::integer = 1),
 CHECK ((kind LIKE 'file_%' AND file_root_id IS NOT NULL) OR (kind IN ('backup','restore_test') AND database_target_id IS NOT NULL)),
 UNIQUE(workspace_id,idempotency_key)
);
CREATE INDEX operation_claim ON operation_jobs(server_id,status,id);
CREATE INDEX operation_by_workspace ON operation_jobs(workspace_id,id DESC);
CREATE UNIQUE INDEX operation_one_active_backup ON operation_jobs(database_target_id) WHERE kind='backup' AND status IN ('queued','leased');
CREATE TABLE workspace_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 workspace_id bigint NOT NULL REFERENCES workspaces(id),
 actor_type text NOT NULL CHECK(actor_type IN ('user','agent','system')),
 actor_id bigint,
 action text NOT NULL,
 target_type text NOT NULL,
 target_id bigint,
 outcome text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX workspace_audit_recent ON workspace_audit(workspace_id,id DESC);
CREATE TABLE platform_operators (
 user_id bigint PRIMARY KEY REFERENCES identity_users(id),
 granted_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE platform_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 operator_id bigint NOT NULL REFERENCES identity_users(id),
 action text NOT NULL,
 target_type text NOT NULL,
 target_id bigint,
 created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE identity_users DROP CONSTRAINT identity_users_status_check;
ALTER TABLE identity_users ADD CONSTRAINT identity_users_status_check CHECK(status IN ('pending','active','suspended'));
ALTER TABLE workspaces ADD COLUMN status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','suspended'));
