# DeployFlow backend and agent

Set `DATABASE_URL` to a PostgreSQL connection string. Apply the schema with `go run ./cmd/migrate`, then start the API with `go run ./cmd/api`. The API listens on `127.0.0.1:8080`.

`GET /api/v1/health` checks PostgreSQL. `POST /api/v1/auth/signup` accepts JSON with `email` and `password`, and creates an active account. The migration is safe to run again. Use `go test ./...` for backend checks.

Signup activates accounts directly. Login stores a session hash in PostgreSQL and sends the browser an HTTP-only cookie. GET /api/v1/me validates that session and loads the account. POST /api/v1/auth/logout revokes the session and clears the cookie. The frontend restores sessions after a refresh. Email verification is deferred by the current product decision.

The React application is in `../web`. Run `npm install` and `npm run dev` there for the local application. Vite proxies `/api` to this API. `npm run build` checks the TypeScript client and creates a production bundle.

Migration 003 adds workspaces and memberships. Apply pending migrations before using the workspace panel. GET /api/v1/workspaces lists the authenticated user's memberships. POST /api/v1/workspaces accepts a name and creates a workspace plus Owner membership atomically. Browser mutations require a matching Origin header and application/json content type.

Set WEB_ORIGIN to the browser application's origin when it differs from the API origin. Local development defaults to http://localhost:5173. Projects and environments use authenticated workspace-scoped endpoints. Only Owners and Admins can create them.

GET and POST /api/v1/workspaces/{workspace}/projects list and create projects. GET and POST /api/v1/workspaces/{workspace}/projects/{project}/environments list and create environments. Project creation also creates a staging environment. Read access requires membership in the workspace. Creation requires Owner or Admin membership.

PATCH /api/v1/workspaces/{workspace}/projects/{project} and PATCH /api/v1/workspaces/{workspace}/projects/{project}/environments/{environment} rename resources. GET and POST /api/v1/workspaces/{workspace}/members list members and add an existing account. DELETE /api/v1/workspaces/{workspace}/members/{user} removes a non-Owner member. Owner/Admin access is required for membership changes. The web project provides a disposable-database browser check with npm run test:phase2 on Windows with local PostgreSQL 18 and Chrome.

The API loads a local `.env` file when started from the backend directory. Existing process environment variables take precedence. Copy `.env.example` to `.env` on another development machine.

Migrations are applied in filename order and recorded in `schema_migrations`. The runner serializes concurrent executions, checks the recorded checksums, and commits the pending set together. Add a new numbered SQL file for each later schema change.

Signup allows 10 requests per direct peer IP per minute in each API process. Excess requests return HTTP 429 with the shared JSON response and a `Retry-After` header. The limiter ignores forwarded headers. Behind a reverse proxy, its requests share that proxy's address, so configure the public-facing rate limit at the proxy before deployment.

## GitHub repositories

Migration 005 adds GitHub setup states, installations, project repository connections, and durable webhook deliveries. Run `go run ./cmd/migrate` after updating the code. Public repository lookup works without a GitHub App. Private repository access needs `GITHUB_APP_ID`, `GITHUB_APP_SLUG`, `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `GITHUB_PRIVATE_KEY_PATH`, and `GITHUB_WEBHOOK_SECRET` in the process environment or local `.env`.

Register a GitHub App with **Request user authorization (OAuth) during installation** enabled. Set its callback URL to `https://YOUR_DOMAIN/api/v1/github/callback` and webhook URL to `https://YOUR_DOMAIN/api/v1/github/webhook`. Use HTTPS in production. Grant **Metadata: Read**, **Contents: Read**, and **Actions: Read** repository permissions. Subscribe to **Installation** and **Installation repositories** events. The GitHub App uses its private key to create short-lived installation tokens in memory; DeployFlow does not store these tokens or the user OAuth token. Restrict access to the private key file and keep client and webhook secrets outside Git.

An Owner or Admin starts installation from a project. DeployFlow stores a one-use state for 15 minutes and checks the signed-in user, workspace role, GitHub user authorization, installation identity, and App ID in the callback. One installation is bound to one workspace. The callback records repository IDs visible to that GitHub user, and the picker and binding API restrict selection to those IDs. Start setup again when the user gains access to additional repositories. Public repositories can be connected by `owner/repository` without an App installation. A project stores the repository ID, name, branch, visibility, and access state. It never stores a GitHub credential.

The webhook endpoint verifies `X-Hub-Signature-256` against the raw body before recording a delivery. Payloads are capped at 1 MiB. Delivery IDs are unique in PostgreSQL, and event processing and its completion marker commit together. Removed repositories become denied, and deleted installations become revoked. Re-added repositories and unsuspended installations restore eligible connections. The UI displays these states. A GitHub 403 also returns an access-denied API response.

GitHub endpoints are under `/api/v1/github` and workspace-scoped `/api/v1/workspaces/{workspace}/github` or `/api/v1/workspaces/{workspace}/projects/{project}/github`. Apply the migration and run `go test ./internal/github -v` for local fixture coverage. The fixture covers public and private repositories, pagination, token expiry, denied access, forged and replayed callbacks, cross-workspace access, installation changes, webhook signatures, and duplicate deliveries. Real GitHub installation and delivery still need App credentials and a reachable HTTPS callback.

## Server enrollment and Linux agent

Migration 006 creates workspace server records and single-use enrollment codes. Apply it with `go run ./cmd/migrate`. Workspace Owners and Admins create a server from the Servers panel. The code is shown once, expires after 15 minutes, and can be replaced while the server is pending. Members can view status. The API hashes enrollment codes and agent credentials in PostgreSQL. An agent credential belongs to one server and cannot read another workspace. Revocation removes the credential. A heartbeat within 90 seconds makes the server online. A missing or older heartbeat displays offline. Pending and revoked servers retain their own status.

The agent makes outbound HTTP requests to the API. Its enrollment endpoint is `POST /api/v1/agent/enroll`. It sends `POST /api/v1/agent/heartbeat` with OS, architecture and Docker availability, then polls `GET /api/v1/agent/commands` every 20 seconds. The command list is empty until Phase 5 adds deployment jobs. The agent rejects unknown commands. It does not need an inbound port. `POST /api/v1/agent/rotate` issues a new credential and immediately invalidates the old one. Run the agent's `-mode rotate` to update its local state. If storing a rotated credential fails, revoke that server record and create a new enrollment.

Build on a Linux host with Go 1.24 or later from the backend directory.

```sh
go build -o deployflow-agent ./cmd/agent
sudo install -m 0755 deployflow-agent /usr/local/bin/deployflow-agent
sudo useradd --system --home /var/lib/deployflow-agent --shell /usr/sbin/nologin deployflow-agent
sudo install -d -m 0700 -o deployflow-agent -g deployflow-agent /var/lib/deployflow-agent
```

Save the displayed code in a shell variable without putting it in command history. Enroll as the service user. The agent state file is written with mode 0600 and contains the credential. Replace the API URL with your reachable HTTPS API address.

```bash
read -r -s ENROLLMENT_CODE
printf '%s' "$ENROLLMENT_CODE" | sudo -u deployflow-agent /usr/local/bin/deployflow-agent -mode enroll -api https://api.example.com -code-stdin
unset ENROLLMENT_CODE
sudo install -m 0644 deploy/deployflow-agent.service /etc/systemd/system/deployflow-agent.service
sudo systemctl daemon-reload
sudo systemctl enable --now deployflow-agent
```

Use `sudo systemctl status deployflow-agent` and the Servers panel to confirm a heartbeat. For a local protocol check, `deployflow-agent -mode run -once -state PATH` sends one heartbeat and polls once. Configure TLS and a reachable API before deployment. Run `go test ./...`, `npm run build`, and `npm run test:phase4` for local verification. The Linux binary starts in WSL. Systemd and Docker behavior still require a server with those services because the available WSL environment has no running Docker daemon.

## Build verification and deployments

Migrations 007-009 add build submissions, immutable releases, deployment targets, jobs, leases, and audit events. Apply them with `go run ./cmd/migrate` before starting the Phase 5 API. The trusted release workflow must be `.github/workflows/deployflow-release.yml`, needs `id-token: write` permission, must run on a push to the project branch, and must publish `ghcr.io/OWNER/REPOSITORY` by digest. The published OCI image manifest or index must have `org.opencontainers.image.revision` set to the exact 40-character commit SHA. GitHub Actions can request an OIDC token with audience `deployflow:project:PROJECT_ID`; submit that token and the published digest immediately after publishing. Do not print the token.

The workflow submits `POST /api/v1/workspaces/{workspace}/projects/{project}/builds` with `workflow_id`, `run_id`, `run_attempt`, `commit_sha`, `image_repository`, `image_digest`, and `oidc_token`. The API checks the signed OIDC claims and fetches the manifest from GHCR. Its worker then checks the GitHub run's repository ID, workflow ID, branch, commit, push event, attempt, and successful completion. Poll `GET /api/v1/workspaces/{workspace}/projects/{project}/builds/{submission}` for `verified` and its `release_id`. A failed run or changed repository connection is rejected. Set `REGISTRY_USER` and `REGISTRY_TOKEN` on the API for private package manifest reads; they require package read access.

An Owner or Admin configures a target with `PUT /api/v1/workspaces/{workspace}/projects/{project}/environments/{environment}/target` and JSON `server_id`, `container_port`, `traffic_port`, and `health_path`. The traffic port binds to the agent host's loopback interface; connect an existing local reverse proxy to it for external traffic. Deployment requests use `POST` on the same path with `/deployments` and JSON `release_id`, a unique `idempotency_key` (8-128 characters), and `operation` (`deploy` or `rollback`). Only the previous healthy release may be selected for rollback. The API serializes operations for each environment and records audit events. `GET .../deployments` lists the latest jobs; `GET .../releases` lists verified releases.

The Linux agent needs Docker access. Add its service user to the host's Docker group if that is the host's approved Docker access method, then restart the service. Docker group membership grants broad host control, so restrict who can change the agent binary and state file. For private images, set `DEPLOYFLOW_REGISTRY_USER` and `DEPLOYFLOW_REGISTRY_TOKEN` in the agent service environment using a root-managed systemd environment file with restricted permissions. The agent pulls only the approved digest, starts a candidate with resource restrictions, checks its health endpoint, and switches its loopback traffic route after the lease is accepted. It keeps the previous container for rollback. On restart it retrieves the recorded live release, pulls and recreates its container if needed, checks health, and restores the route. The local Go tests use isolated PostgreSQL schemas and HTTP/Docker fakes; an actual Linux Docker deployment and private GHCR pull still need an isolated host and test image.

## Deployment dashboard

Select a project and environment in the React dashboard to configure its server, container port, traffic port, and health path. The panel loads verified releases and the current target, then polls deployment jobs and their durable stage events every five seconds while visible. It shows the recorded live release separately from a candidate. An Owner or Admin can deploy a release, retry a failed operation, or confirm a rollback to the previous release. Offline or revoked servers disable those actions. A rejected target change keeps the entered values for correction. Members can view history and events but cannot start an operation.

The workspace-scoped reads are `GET .../environments/{environment}/target`, `GET .../environments/{environment}/deployments`, and `GET .../environments/{environment}/deployments/{job}/events`. The event view exposes fixed stage messages and safe failure summaries; raw Docker output is not served. Run `npm run test:phase6` from `web` for the isolated browser flow. It creates a disposable PostgreSQL database, seeds two verified releases, and sends simulated agent reports through the real API to test success, failure, retry, rollback, offline, and member access. This is a local UI and protocol test; it does not prove a real GitHub build or Docker deployment.

## Operational features and production bundle

Existing local installations using the former name should update the agent service filename, binary path, service user, state directory, and `DEPLOYFLOW_*` environment variables together. The browser session cookie name changed, so users sign in again. The GitHub workflow filename and OIDC audience also changed; update any configured repository workflow before submitting a new build. If a registered file root already contains trash under the former hidden directory, move that directory to `.deployflow-trash` within the same root before using restore. The existing PostgreSQL database name does not need to change; keep its current `DATABASE_URL` to preserve data.

Migrations 010-011 add registered file roots and PostgreSQL targets, typed operation jobs, workspace settings, credential references, audit, and platform operators. Run `go run ./cmd/migrate` after updating. The API starts both the build reconciler and backup scheduler; no separate worker command is required. Scheduled backups run when a registered database target is enabled and due. Jobs and leases persist in PostgreSQL and expired leases can be reclaimed after an agent disconnects. The dashboard polls their recorded status.

Build the web app with `npm ci && npm run build` in `web`. Set `WEB_DIST_DIR` to that absolute `web/dist` path and `WEB_ORIGIN` to the public browser origin in the API environment. The API then serves the bundle and browser routes, alongside `/api/v1`. In development, leave `WEB_DIST_DIR` empty and run `npm run dev`; Vite proxies `/api` to the API. Set `API_ADDR` to the local bind address, normally behind a TLS reverse proxy. Do not expose the direct API port to the internet without the intended proxy and TLS configuration.

Owners and Admins register a file root or PostgreSQL target against an enrolled server. The alias is a logical name, not a host path or secret. Copy `deploy/deployflow-agent.env.example` to a root-owned `/etc/deployflow/agent.env` with mode 0600 and set the matching `DEPLOYFLOW_FILE_ROOT_<workspaceID>_<ALIAS>` or `DEPLOYFLOW_DATABASE_<workspaceID>_<ALIAS>_URL` values. The agent uses only registered aliases in typed jobs. File browse and a bounded 4 KiB text preview are available to workspace members; choose roots with that access in mind. Trash and restore require Owner or Admin, a confirmation, and the previewed file checksum. A file is moved under the same root's private `.deployflow-trash` directory; an existing restore destination is never overwritten. Files over 64 MiB cannot be previewed or trashed by this flow.

Set `DEPLOYFLOW_BACKUP_ROOT` to an absolute directory writable by the agent. For production, mount approved protected off-host storage there and configure its access and encryption outside DeployFlow. The local implementation writes a PostgreSQL custom dump, verifies its stored SHA-256, and records an object key and recovery point. A restore test checks that digest, creates a disposable database using the configured `_ADMIN_URL`, restores the dump, executes the configured single `SELECT` validation query, and drops the test database. Give the backup connection only the read privileges needed by `pg_dump`; give the restore admin connection database creation rights on a dedicated test cluster. The admin connection must never point at the production application database. Configure `pg_dump` and `pg_restore` from a PostgreSQL version compatible with the source server. Keep URL passwords in the root-owned environment file, outside Git.

The packaged systemd service reads `/etc/deployflow/agent.env` and writes under `/var/lib/deployflow-agent`. If a registered file root is outside that directory, add a narrowly scoped `ReadWritePaths=/absolute/root` systemd override for each root; `ProtectSystem=strict` otherwise blocks trash and restore. Give the service user filesystem access to those roots and the backup mount. Restart the service after changing aliases or secrets, then confirm a fresh heartbeat in Servers. The service needs only outbound API access, the configured database target, and its explicitly allowed host paths. PostgreSQL tools must be installed on the agent host.

Credential references store purpose and agent key metadata only. Changing or revoking a reference does not rotate an issuer's password or token; rotate the actual value at its issuer and update the agent environment. Workspace settings and backup policy currently record retention targets but do not automatically purge trash or backup objects. Preserve recovery copies according to your external storage retention policy. Monitor backup job failures and overdue schedules from the dashboard; no alert transport is configured locally.

To grant platform operator access, sign up the intended account, then run `go run ./cmd/bootstrap-operator -email operator@example.com` from `backend` with `DATABASE_URL` set. Only an existing active user can be granted. Platform administration is separate from workspace Owner/Admin: an operator can inspect platform health and suspend or reactivate accounts and workspaces, with confirmation and durable audit. Suspending an account revokes its browser sessions. Suspending a workspace blocks its browser actions and agent job claims. Restrict who can run the bootstrap command and protect database credentials.

Run `go test ./...` in `backend`, `npm run build` and `npm run test:phase7` in `web` for local checks. `test:phase7` requires local PostgreSQL 18 and Chrome at the paths in the script; it creates and removes a disposable database, serves the built bundle from the API, and uses simulated agent reports for the browser flow. The separate agent Go test performs a real local `pg_dump` and isolated `pg_restore`. A production check still needs an approved Linux server, external backup storage, and a live GitHub App/private registry as described above.

### Troubleshooting

- **Migration checksum or missing table:** Run the migration command against the intended `DATABASE_URL`. Do not edit an already applied numbered migration; add a later file. Confirm `schema_migrations` and the configured database name.
- **Bundle 404:** Build `web/dist`, set `WEB_DIST_DIR` to its absolute path, and restart the API. `WEB_ORIGIN` must equal the browser origin used for mutations.
- **Agent offline or queued jobs:** Check the Servers heartbeat, agent state permissions, API reachability, and `systemctl status deployflow-agent`. Jobs stay queued until the assigned server polls; a lost lease can be retried.
- **`configuration_missing`:** The registered alias has no matching environment variable on that server, or a backup/restore path is absent. Check workspace ID, uppercase alias, environment file permissions, and restart the agent.
- **`path_denied` or `version_changed`:** Use a relative path inside the registered root and preview the current file again. Parent traversal, symlinks escaping the root, and the private trash path are rejected.
- **`storage_failed` or `restore_failed`:** Check free space, mount access, PostgreSQL tool versions, target URL privileges, archive integrity, and whether the validation query works in a fresh restored database. A failed backup never replaces an earlier successful recovery point.
