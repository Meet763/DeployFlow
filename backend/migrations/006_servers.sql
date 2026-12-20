CREATE TABLE servers (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 100),
 status text NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','active','revoked')),
 credential_hash bytea UNIQUE,
 credential_version bigint NOT NULL DEFAULT 0,
 last_seen_at timestamptz,
 capabilities jsonb NOT NULL DEFAULT '{}'::jsonb,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(workspace_id,name)
);
CREATE INDEX servers_workspace_idx ON servers(workspace_id);
CREATE TABLE server_enrollment_codes (
 server_id bigint PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
 code_hash bytea NOT NULL UNIQUE,
 expires_at timestamptz NOT NULL,
 used_at timestamptz
);
