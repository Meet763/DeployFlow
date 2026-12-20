CREATE TABLE github_setup_states (
    state_hash bytea PRIMARY KEY,
    workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES identity_users(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    used_at timestamptz
);
CREATE TABLE github_installations (
    installation_id bigint PRIMARY KEY,
    workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    account_login text NOT NULL,
    account_id bigint NOT NULL,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended','revoked','denied')),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX github_installations_workspace_idx ON github_installations(workspace_id);
CREATE TABLE github_installation_authorized_repositories (
    installation_id bigint NOT NULL REFERENCES github_installations(installation_id) ON DELETE CASCADE,
    github_repository_id bigint NOT NULL,
    PRIMARY KEY(installation_id,github_repository_id)
);
CREATE TABLE github_project_repositories (
    project_id bigint PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    installation_id bigint REFERENCES github_installations(installation_id),
    github_repository_id bigint NOT NULL,
    full_name text NOT NULL,
    branch text NOT NULL,
    is_private boolean NOT NULL,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','denied','revoked')),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE github_webhook_deliveries (
    delivery_id text PRIMARY KEY,
    event_name text NOT NULL,
    action text NOT NULL DEFAULT '',
    installation_id bigint,
    payload jsonb NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz,
    processing_error text
);
