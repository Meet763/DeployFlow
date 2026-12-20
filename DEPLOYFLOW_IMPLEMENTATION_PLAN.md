# DeployFlow implementation and completion plan

The user has approved the full frontend and backend implementation. Phases organize execution and verification. Existing approval covers the phases below. Continue between phases without asking for routine approval.

## Current baseline

The Go API, PostgreSQL migrations 001–011, React dashboard, and Go agent implement the locally testable work through Phase 8. Workspaces, projects, environments, membership, GitHub repository connections, server enrollment, verified releases, deployment jobs, file operations, backups, and administration are backed by persisted data. Consult [PROJECT_CONTEXT.md](PROJECT_CONTEXT.md) for the current status and `.codex/tasks/20261220-phase78-a91f/` for Phase 7–8 acceptance evidence. External production checks remain listed below.

Email verification and email delivery are deferred by the user. Use direct activation. Use the local Figma handoff for UI implementation. Exact comparison to the remote Figma file remains dependent on available Figma access.

## Phase 1 — Complete and verify authentication

Finish session lifecycle, expiry handling, origin and CSRF controls, cookie configuration for local HTTP and production HTTPS, bounded JSON parsing, error handling, and meaningful login throttling. Show the signed-in user's actual identity. Remove sample identity claims. Distinguish success and error notifications using explicit state.

Completion requires signup, duplicate signup, correct and incorrect login, refresh, session expiry, logout, and revoked-session checks through the normal frontend/API flow. Existing users must remain compatible. Passwords and session values must stay out of logs.

## Phase 2 — Workspaces, membership, and projects

Completed locally. Migrations 003 and 004 are applied. Workspace creation and Owner membership are atomic. The APIs and React forms cover workspace selection, project and environment creation and renaming, and listing, adding, and removing existing-account members. Owner removal is rejected. The dashboard shows persisted workspace, project, and environment counts and no longer claims unsupported server health. An isolated PostgreSQL integration test checks two accounts with separate workspaces, cross-workspace denials, member permissions, project editing, session-protected HTTP routes, and persistence after reconnecting. The headless browser test covers signup, login, workspace and project creation, project and environment renaming, member addition, and refresh. Go tests and the frontend build pass. The browser test uses local PostgreSQL 18 and installed Chrome on this Windows machine.

Add migrations and module-owned request/response models, repository models, repositories, services, and handlers for workspaces, memberships, projects, and environments. Create a workspace and its Owner membership in one transaction. Enforce authorization on every read and mutation.

Connect workspace creation, switching, project creation, environment forms, dashboard totals, and project lists to persisted data. Replace static dashboard health claims with observed or explicitly unknown state.

Completion requires two independent accounts with isolated workspaces, successful project creation and editing, forbidden cross-workspace access, and persistence across application restarts.

## Phase 3 — Public and private GitHub repositories

Completed locally. Migration 005 stores one-use setup states, workspace installations, the GitHub user's authorized repository IDs, project repository bindings, and durable webhook deliveries. The GitHub adapter implements public lookup, App JWTs, installation token refresh, paginated repository and branch listing, and user authorization code exchange. Installation callbacks validate the signed-in workspace Owner/Admin, one-use state, GitHub user's access to the installation and its repositories, App ID, and existing workspace binding. Project endpoints support public and private repository selection, branch selection, access states, and disconnect. The React project panel exposes these actions.

Signed webhooks use a 1 MiB body limit, HMAC verification, PostgreSQL delivery deduplication, and transactional processing. Installation deletion and suspension, repository removal, repository re-addition, and unsuspension update connection access states. The controlled GitHub HTTP fixture verifies public and private flows, 101-item pagination, token refresh after expiry, 403 denial, forged and replayed callbacks, cross-workspace restrictions, installation changes, invalid signatures, and duplicate deliveries. An isolated PostgreSQL schema verifies migration 005 and persistence. The browser test verifies public repository selection, branch selection, refresh, and disconnect. Migration 005 was also applied to the configured local database. `go test ./...`, `npm run build`, and `npm run test:phase3` pass. Real GitHub installation and webhook delivery still require App credentials and a reachable HTTPS URL.

Implement the GitHub provider interface, public repository lookup, App configuration, installation token lifecycle, repository listing, branch selection, disconnect, and denied/revoked access states. Bind installation setup to an authorized workspace administrator and validate installation ownership before recording access.

Implement bounded webhook parsing, signature validation, delivery deduplication, and durable event processing. Select permissions from the endpoints and subscribed events actually used. Add the connection page and repository selection UI.

Completion requires local tests with a controlled GitHub server fixture for public and private repository flows, pagination, expiry, permission denial, installation changes, forged callbacks, and duplicate webhooks. Real installation and webhook delivery require a configured GitHub App and reachable callback URL.

## Phase 4 — Server enrollment and Linux agent

Completed locally. Migration 006 stores workspace servers and expiring one-use enrollment codes. Workspace-scoped APIs create, list and revoke servers, and issue replacement codes for pending servers. The agent API enrolls a server, stores a hashed per-server credential, rotates it, accepts capabilities and heartbeat, and rejects revoked credentials. Online state is derived from the last heartbeat. The outbound Go agent enrolls, reports capabilities, polls the command endpoint and rejects unsupported commands. The command list remains empty until Phase 5. The frontend server panel shows real state and enrollment instructions. The Linux systemd unit and installation steps are documented. Migration 006 was applied to the configured local database. Isolated PostgreSQL tests verify two-workspace isolation, code expiry and replay, heartbeat, offline state, rotation and revocation. A local agent test verifies enrollment, heartbeat, polling and rotation over HTTP. The browser flow verifies server creation, code issuance, refresh and revocation. `go test ./...`, `npm run build` and `npm run test:phase4` pass. A cross-compiled Linux binary started in WSL. A real server, Docker capability and systemd startup remain unverified.

Implement server records, expiring one-use enrollment codes, per-server credentials, rotation/revocation, heartbeat, capability reporting, and offline detection. Implement agent enrollment and run commands with outbound API connections and documented Linux installation.

Connect enrollment instructions and server details to actual server state. Keep the agent identity scoped to its server and workspace.

Completion requires enrollment once, rejected replay and expiry, heartbeat updates, offline detection, and revoked identity rejection. Use a local test agent for protocol verification and a Linux environment for host behavior.

## Phase 5 — Build verification and deployment processing

Completed locally. Migrations 007–009, signed OIDC build submissions, GitHub run checks, GHCR digest and OCI revision verification, immutable releases, deployment targets/jobs/audit, leases, retries, and generation fencing are implemented. The Linux agent pulls approved digests, checks candidate health, switches a loopback traffic route, retains the prior container, supports rollback, and restores the recorded live release on restart. Isolated PostgreSQL and HTTP application tests cover success, failed health, duplicate requests, restart, disconnect retries, stale jobs, and rollback. `go test ./...`, `npm.cmd run build`, and migration application pass. Real GitHub/GHCR delivery and Linux Docker host behavior remain external verification because no configured App or Docker daemon is available here.

Implement build records, independently verified workflow/commit/image associations, immutable release records, deployment requests, idempotency, durable job claiming, leases, retries, and audit events. Enforce one active deployment operation per environment.

Implement the Linux Docker executor with approved image digests, candidate health checks, traffic switching, retention of the prior healthy release, rollback, and restart/disconnect reconciliation.

Completion requires a healthy release, an unhealthy candidate that leaves the old release serving, a duplicate request, worker restart, agent disconnect, stale job rejection, and rollback on an isolated test application.

## Phase 6 — Deployment frontend

Completed locally. The environment panel reads persisted target, release, job, and event data. It distinguishes current live and candidate releases, polls status, shows fixed safe event messages, and offers target setup, deploy, failed-job retry, and confirmed rollback to the previous release. Agent offline, member read-only, empty, loading, and recoverable error states are covered. A disposable-database browser test signs up, connects a public repository, enrolls a local test agent, configures a target, observes progress and a failed health check, retries, rolls back, and checks mobile layout and member denial. Releases are seeded and agent reports simulated; live GitHub/GHCR and Docker verification remain external. `go test ./...`, `npm.cmd run build`, and `npm.cmd run test:phase6` pass.

Connect environment pages, deployment history, progress, sanitized logs, retry, rollback confirmation, and failure recovery to the API. Show current live and candidate releases separately. Preserve form input after recoverable failures.

Completion requires completing setup through deployment from the browser, observing progress from backend data, viewing a real failure, and completing a permitted rollback. Verify mobile layouts, focus, loading, empty, offline, and denied states.

## Phase 7 — Operational features and administration

Implement the approved database backup and restore-test flows, scoped file browsing and trash/restore, credential references, member management, settings, audit browsing, and platform administration. Use typed agent jobs and resource permissions. Define allowed filesystem roots and database targets before operations execute.

Connect each operational screen to its supported API actions. Platform administration must use explicit platform authorization.

Completion requires authorized and forbidden operations, confirmation for destructive actions, durable progress, secret redaction, file path containment, backup failure, and a successful isolated restore test. Report an operation complete only after its result is observed.

## Phase 8 — Integrated verification and delivery

Complete configuration examples, setup instructions, migration instructions, frontend serving, worker and agent startup, GitHub installation instructions, and troubleshooting. Review implementation against the approved architecture and security document.

Run builds, relevant unit and integration tests, cross-workspace authorization checks, browser workflow checks, and Linux executor tests where infrastructure is available. Check restart behavior and persisted state.

Completion requires a traceable result for each phase, reproducible startup instructions, and an explicit list of any external verification still pending.

## External configuration and verification

| Dependency | Work that can proceed locally | Required for final external verification |
| --- | --- | --- |
| PostgreSQL | Schema, repositories, transactions, integration tests on a dedicated test database | Confirm the intended application database and migration result |
| GitHub App | Complete adapter and callbacks, local API fixtures, signature and installation checks | App configuration, selected private test repository, callback URL |
| Linux and Docker | Agent protocol, job processing, executor implementation and fixture tests | Isolated Linux Docker host and safe test image |
| Private image registry | Registry adapter and credential references | Package read access and a private test image |
| Backup storage | Storage interface, failure tests, local backup/restore tests | Selected production storage and credentials |
| Figma | Local handoff and script-based layout implementation | Remote frame access for exact visual comparison |
| Email | Direct activation is approved | Deferred |

## Execution rules

Use one operation file for its related request and response types inside the module's model directory. Keep persisted row models inside the repository directory. Use parameter structs when business operations need more than three inputs. Use shared JSON responses consistently.

For every phase, record implemented behavior, executed verification, and remaining work. A passing build alone does not establish functional completion. Simulated GitHub or agent results must remain identified as test data.

Stop only for a concrete unresolved dependency, an action requiring additional authority, or user direction. Continue independent local implementation when an external dependency is unavailable. Never describe the full product as complete while required phases remain unfinished.
