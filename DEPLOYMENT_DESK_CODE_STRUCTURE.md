# DeployFlow: code structure and server agent guide

**Status:** implementation guide and proposed file layout, not code that already exists. The approved technology choices are Go for the API and Linux agent, and React with TypeScript for the dashboard. PostgreSQL, GitHub App integration, permissions, and the operating defaults below follow the proposal in [full-platform-architecture.md](full-platform-architecture.md). The working application is in `backend` and `web`.

This guide answers three practical questions: where each part of the code belongs, how login/API/database work together, and what must be built and installed before an agent can connect to a Linux server. The first implementation target is one workspace, one private repository, one Linux Docker host, one staging application, and one application PostgreSQL database. Multi-workspace safety should still be designed in from day one.

## 1. The pieces and where they run

```mermaid
flowchart LR
    Browser[React dashboard] -->|HTTPS JSON and events| API[Go API]
    Mobile[Future mobile app] -->|HTTPS| API
    API --> Meta[(Platform PostgreSQL)]
    API --> Vault[Secret store]
    API --> GH[GitHub App API]
    Worker[Go worker] --> Meta
    Worker --> GH
    Agent[Go agent on application host] -->|Outbound HTTPS| API
    Agent --> GHCR[Container registry]
    Agent --> Docker[Docker and reverse proxy]
    Agent --> AppDB[(Application PostgreSQL)]
    Agent --> Bucket[Off-server backup storage]
```

| Piece | Runs where | Owns |
| --- | --- | --- |
| React dashboard | User's browser; static files served from management HTTPS endpoint | Forms and status display. It never decides access or stores infrastructure secrets. |
| Go API | Management infrastructure | Login, permission checks, JSON endpoints, GitHub callbacks/webhooks, and durable records. |
| Go worker | Management infrastructure, using the same Go module as the API | Email delivery, GitHub synchronization, scheduling, and job preparation. |
| Platform PostgreSQL | Management infrastructure | Users, sessions, workspaces, configuration, jobs, releases, and audit history. |
| Secret store | Management infrastructure | Recoverable runtime, registry, and backup credentials; the SQL database stores references and metadata. |
| Go agent | Each application Linux host | Only approved typed jobs: deploy, inspect, scoped file access, backup, and restore. |
| Application database | Application infrastructure | The deployed application's business data. It is separate from platform PostgreSQL. |

The API, worker, and agent can be three executables from **one Go module**. This shares validated job types without forcing every business feature into a separate service. The agent initiates the HTTPS connection; no inbound agent port is needed on the application server. A management outage blocks new jobs but should not stop a healthy application already serving traffic.

## 2. Proposed repository tree

```text
deployment-desk/
├── backend/
│   ├── go.mod                         Go module and pinned dependencies
│   ├── go.sum                         Dependency checksums
│   ├── cmd/
│   │   ├── api/main.go                Assemble dependencies; start/stop HTTP server
│   │   ├── worker/main.go             Start scheduler, outbox, and job workers
│   │   └── agent/main.go              Agent subcommands: enroll, run, version
│   ├── internal/
│   │   ├── platform/
│   │   │   ├── config/config.go        Parse and validate server configuration
│   │   │   ├── database/postgres.go    Create PostgreSQL pool; health check
│   │   │   ├── httpapi/router.go       Register versioned routes
│   │   │   ├── httpapi/middleware.go   Request ID, panic recovery, session, CSRF
│   │   │   ├── httpapi/json.go         Size-limited JSON request decoding
│   │   │   ├── httpapi/response.go     Shared JSON envelope and writers
│   │   │   ├── httpapi/errors.go       Map business errors to public codes
│   │   │   ├── permissions/check.go    One policy decision for actor/action/resource
│   │   │   ├── secrets/store.go        Interface to protected secret storage
│   │   │   └── telemetry/log.go        Structured logs and redaction rules
│   │   ├── identity/
│   │   │   ├── handler.go              Signup/login/logout/me HTTP handlers
│   │   │   ├── service.go              Verification, login, reset, session rules
│   │   │   ├── password.go             Password hash and verify adapter
│   │   │   ├── session.go              Random verifier, cookie, expiry, revocation
│   │   │   ├── model/signup.go         Signup request and response
│   │   │   ├── model/login.go          Login request and response
│   │   │   ├── model/reset_password.go Password reset request and response
│   │   │   ├── repository/model.go     User/session/token database row structs
│   │   │   └── repository/postgres.go  Parameterized identity SQL
│   │   ├── workspaces/
│   │   │   ├── handler.go              Workspace and member endpoints
│   │   │   ├── service.go              Owner creation, invites, grant changes
│   │   │   ├── model/create_workspace.go Create workspace request and response
│   │   │   ├── model/invite_member.go  Invitation request and response
│   │   │   ├── model/update_grant.go   Access change request and response
│   │   │   ├── repository/model.go     Workspace/membership/grant DB rows
│   │   │   └── repository/postgres.go  Workspace and grant SQL
│   │   ├── github/
│   │   │   ├── handler.go              Install callback and webhook endpoints
│   │   │   ├── service.go              Link installation; verify repository access
│   │   │   ├── appclient.go            GitHub App authentication/API calls
│   │   │   ├── webhook.go              Raw-body signature and delivery parsing
│   │   │   ├── model/connect.go        GitHub connection request and response
│   │   │   ├── model/list_repositories.go Repository list response
│   │   │   ├── repository/model.go     Installation/delivery DB rows
│   │   │   └── repository/postgres.go  Integration and delivery SQL
│   │   ├── projects/
│   │   │   ├── handler.go              Project/application/environment routes
│   │   │   ├── service.go              Configuration and assignment rules
│   │   │   ├── model/create_project.go Project creation request and response
│   │   │   ├── model/create_environment.go Environment request and response
│   │   │   ├── repository/model.go     Configuration DB rows
│   │   │   └── repository/postgres.go  Configuration SQL
│   │   ├── servers/
│   │   │   ├── handler.go              Admin enrollment and server inventory
│   │   │   ├── enrollment.go           Single-use enrollment exchange
│   │   │   ├── identity.go             Agent credential validation/rotation
│   │   │   ├── model/create_enrollment.go Enrollment request and response
│   │   │   ├── model/get_server.go     Server detail response
│   │   │   ├── repository/model.go     Server/enrollment/identity DB rows
│   │   │   └── repository/postgres.go  Server and agent identity SQL
│   │   ├── deployments/
│   │   │   ├── handler.go              Deploy, approve, rollback, status routes
│   │   │   ├── service.go              Build proof, policy, generation, snapshot
│   │   │   ├── reconcile.go            Compare desired and observed live state
│   │   │   ├── model/create_deployment.go Deploy request and response
│   │   │   ├── model/rollback.go       Rollback request and response
│   │   │   ├── model/approve.go        Approval request and response
│   │   │   ├── model/get_deployment.go Release detail response
│   │   │   ├── repository/model.go     Build/release/event DB rows
│   │   │   └── repository/postgres.go  Release and stage event SQL
│   │   ├── jobs/
│   │   │   ├── service.go              Durable job creation and state rules
│   │   │   ├── worker.go               Due-job and outbox processing
│   │   │   ├── events.go               Authorized progress stream
│   │   │   ├── model/cancel_operation.go Cancel request and response
│   │   │   ├── model/get_operation.go  Operation/progress response
│   │   │   ├── repository/model.go     Job/lease/outbox DB rows
│   │   │   └── repository/postgres.go  Atomic claim, lease, completion SQL
│   │   ├── files/
│   │   │   ├── handler.go              List/download/trash/restore endpoints
│   │   │   ├── service.go              Root grants, versions, confirmation rules
│   │   │   ├── model/list_entries.go  File list request and response
│   │   │   ├── model/trash_file.go    Trash request and response
│   │   │   ├── model/restore_file.go  Restore request and response
│   │   │   ├── repository/model.go     Root/file-operation DB rows
│   │   │   └── repository/postgres.go  Approved roots and operation SQL
│   │   ├── backups/
│   │   │   ├── handler.go              Policy, run, restore-test endpoints
│   │   │   ├── service.go              Authorization and recovery rules
│   │   │   ├── scheduler.go            Compute due runs without duplicates
│   │   │   ├── model/set_policy.go   Backup policy request and response
│   │   │   ├── model/run_backup.go   Backup run request and response
│   │   │   ├── model/restore_test.go Restore test request and response
│   │   │   ├── repository/model.go     Policy/backup/restore DB rows
│   │   │   └── repository/postgres.go  Backup and restore result SQL
│   │   ├── audit/
│   │   │   ├── record.go               Actor/action/resource/result shape
│   │   │   ├── model/list_events.go    Audit list request and response
│   │   │   ├── repository/model.go     Audit record DB row
│   │   │   └── repository/postgres.go  Append and read audit history
│   │   ├── agentcontract/v1/
│   │   │   ├── job.go                   Versioned typed job/request/result structs
│   │   │   └── event.go                 Versioned stage/progress event structs
│   │   └── agent/
│   │       ├── config.go               Read agent URL, server ID, local paths
│   │       ├── enroll.go               Interactive one-use enrollment
│   │       ├── identity.go             Protect and rotate host identity
│   │       ├── client.go               Authenticated outbound API client
│   │       ├── poller.go               Heartbeat, claim, renew, report
│   │       ├── dispatcher.go           Accept only known job types/versions
│   │       ├── journal.go              Durable local step and generation journal
│   │       ├── deploy.go               Candidate, readiness, activation, recovery
│   │       ├── docker.go               Small Docker Engine adapter
│   │       ├── proxy.go                Route switch and observed route check
│   │       ├── files.go                Enforce approved root on the host
│   │       └── backup.go               Dump, upload, verify, isolated restore
│   ├── migrations/
│   │   ├── 0001_identity.up.sql        Users, verification, sessions
│   │   ├── 0002_workspaces.up.sql      Memberships and grants
│   │   ├── 0003_integrations.up.sql    GitHub, servers, agent identities
│   │   ├── 0004_projects.up.sql        Projects, apps, environments
│   │   ├── 0005_deployments.up.sql     Builds, releases, jobs, events
│   │   └── 0006_recovery.up.sql        Files, backups, restore runs
│   └── deploy/
│       ├── deployment-desk-agent.service  Reviewed systemd unit template
│       └── agent.example.yaml              Non-secret configuration template
├── web/
│   └── src/
│       ├── app/router.tsx             Routes and page boundaries
│       ├── app/providers.tsx          Session, query, and UI providers
│       ├── app/RequireAccess.tsx      Loading/denied state for a route
│       ├── api/client.ts              Same-origin fetch, errors, CSRF, credentials
│       ├── api/types.ts               API contract types (ideally generated)
│       ├── api/operations.ts          Poll and reconnect to progress events
│       ├── features/auth/LoginPage.tsx
│       ├── features/auth/SignupPage.tsx
│       ├── features/auth/VerifyEmailPage.tsx
│       ├── features/auth/ResetPasswordPage.tsx
│       ├── features/auth/useSession.ts
│       ├── features/workspaces/WorkspacePicker.tsx
│       ├── features/workspaces/MembersPage.tsx
│       ├── features/github/ConnectGitHubPage.tsx
│       ├── features/projects/ProjectSetupPage.tsx
│       ├── features/projects/EnvironmentPage.tsx
│       ├── features/servers/ServersPage.tsx
│       ├── features/servers/EnrollServerPage.tsx
│       ├── features/deployments/DeploymentPage.tsx
│       ├── features/deployments/ReleaseTimeline.tsx
│       ├── features/files/FilesPage.tsx
│       ├── features/backups/BackupsPage.tsx
│       ├── components/Button.tsx
│       ├── components/Dialog.tsx
│       ├── components/StatusBadge.tsx
│       ├── components/FormField.tsx
│       └── styles/tokens.css         Light/dark tokens from design handoff
└── mobile/                         Future companion client of the same API
```

This is a **target tree**, not a request to create empty files immediately. Add a package when its first real feature is built. Each API module has a `model/` folder with **one file for each business operation that needs HTTP types**. That file holds the request and response structs for that operation together. For example, `deployments/model/create_deployment.go` holds `CreateDeploymentRequest` and `CreateDeploymentResponse`; `deployments/model/rollback.go` holds the rollback request and response. If a module eventually has 20 operations, it can have 20 clearly named model files rather than one huge file. A read-only operation may have only a response; an action without a JSON body may have no request struct. Do not create a global `models` package for unrelated features.

The same module has a `repository/` folder. Its `repository/model.go` contains **only models for data that exists in the database or rows returned by database queries**, such as `DeploymentRow`, `BuildRow`, and `DeploymentEventRow`. It does not contain HTTP request/response structs or temporary operation inputs. `repository/postgres.go` contains the SQL. Do not create a repository model for an operation that stores nothing. The packages have a one-way dependency: a feature's handler imports `model`; its service calls `repository`; `repository` does **not** import the parent feature or HTTP `model`. The service converts database rows into business values, and the handler converts business values into responses. This avoids an import cycle and prevents a database change from silently changing an API response. The versioned `agentcontract/v1` package remains separate because its messages are shared by the API and Linux agent.

For ordinary Go functions, use direct parameters for up to three business values. At four or more, use a purpose-named input struct; do not count `context.Context` or the method receiver. HTTP JSON still uses a request or response struct regardless of the number of fields. This is a readability convention, not a reason to move business rules into the HTTP `model` package.

For example, the deployment module would keep these different shapes in different places:

```go
// deployments/model/create_deployment.go — one business operation.
package model
type CreateDeploymentRequest struct {
    BuildID         string `json:"build_id"`
    ExpectedVersion int64  `json:"expected_version"`
}

type CreateDeploymentResponse struct {
    DeploymentID string `json:"deployment_id"`
    OperationID  string `json:"operation_id"`
    Status       string `json:"status"`
}

// deployments/repository/model.go — shape of stored columns, private to SQL code.
package repository
type DeploymentRow struct {
    ID            string
    WorkspaceID   string
    EnvironmentID string
    Generation    int64
    Status        string
}
```

The first two structs belong together in `deployments/model/create_deployment.go`. A different operation such as rollback has its own file in the same `model/` folder. `DeploymentRow` belongs in `deployments/repository/model.go` because it represents stored data. They are shown in one block only to compare the roles. `repository/postgres.go` scans SQL results into `DeploymentRow`. A handler should never JSON-encode `DeploymentRow` directly. `WorkspaceID` and other internal fields are returned only when the API response explicitly permits them. URL IDs, authenticated actor, and idempotency key are validated separately from the JSON body.

The frontend files have the same ownership rule. For example, `LoginPage.tsx` renders fields and recoverable errors, `useSession.ts` calls login/logout/me and holds only safe profile state, and `api/client.ts` is the single place that handles browser cookies, CSRF headers, request IDs, and standard API errors. `DeploymentPage.tsx` reads one operation; `ReleaseTimeline.tsx` displays its stages and never guesses that a release is live before the API says so. Add `admin/` pages for platform health and audit only when the Platform Operator APIs exist.

### What the main executable actually does

`cmd/api/main.go` reads configuration, opens and pings the database pool, constructs repositories, services, and HTTP handlers, then starts a server with timeouts and graceful shutdown. It does not implement login or deployment rules itself. `cmd/worker/main.go` constructs the same repositories and external clients but runs scheduled and queued work. `cmd/agent/main.go` selects `enroll`, `run`, or `version`; it never connects directly to platform PostgreSQL.

In each feature, the handler decodes a `model` request and formats a `model` response, the service decides what is allowed and what state changes, and `repository/postgres.go` runs parameterized SQL using rows defined in `repository/model.go`. Add small interfaces at real boundaries (database transaction, GitHub client, secret store, Docker adapter); avoid an interface for every Go struct merely for style.

## 3. Login, sessions, and permissions: file-by-file flow

**Sign up:** `identity/handler.go` decodes an `identity/model.SignupRequest` and validates JSON shape and size. `identity/service.go` validates the email and password, hashes the password through `password.go`, then calls `identity/repository/postgres.go` in one transaction to create rows defined in `identity/repository/model.go`: a pending user, a hashed verification token, and an email outbox row. A mail worker sends the link. Opening a link displays a confirmation page; an explicit POST consumes the token. The handler returns an `identity/model.SignupResponse`. The workspace and Owner membership are created together after verification. The [existing architecture](full-platform-architecture.md#4-signup-login-recovery-and-sessions) treats public signup as a configurable proposal.

**Login:** the handler passes credentials to the service. The service looks up a normalized email, checks account state, verifies the stored password hash, applies throttling, and completes MFA if required. `session.go` creates a random opaque session verifier; only its hash is stored in PostgreSQL. The API sets a `Secure`, `HttpOnly`, `SameSite` cookie. `GET /api/v1/me` returns profile and active memberships, never password hashes or session verifiers. Logout revokes that session. State-changing browser requests also check CSRF and origin. These controls follow [OWASP authentication](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html), [password storage](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html), and [session](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html) guidance.

**Authorization:** `platform/permissions/check.go` receives an actor, action, and resource. For a deployment it loads the actual environment, project, and workspace, then checks active membership, project grant, environment scope, and any extra permission. A workspace ID in the URL is a lookup value, not proof of access. Deny when no rule grants the action. The frontend may hide a button, but the Go service repeats the decision on every request. [OWASP authorization guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)

The Platform Operator role is separate from a Workspace Owner/Admin. Operating the platform does not automatically grant access to a customer's files or application secrets.

## 4. Database connection and data ownership

`platform/database/postgres.go` creates **one PostgreSQL connection pool per API or worker process**, pings at startup, and closes it on shutdown. Repositories receive the pool or a transaction. Use context deadlines and `$1`, `$2` SQL parameters. Never put a connection string in the browser or build SQL with user text. A pool supports concurrent requests; transactions make related changes atomic. See [pgxpool](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool) and [Go SQL injection guidance](https://go.dev/doc/database/sql-injection).

```go
// Example shape for backend/internal/platform/database/postgres.go.
func Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
    pool, err := pgxpool.New(ctx, databaseURL)
    if err != nil {
        return nil, err
    }
    if err := pool.Ping(ctx); err != nil {
        pool.Close()
        return nil, err
    }
    return pool, nil
}
```

Keep **platform PostgreSQL** (users, configuration, jobs, audit) separate from an **application database** (for example, Shop orders). The API should not need the Shop database password to show deployment status. An approved agent backup job receives only the database credential and target needed for that operation. The platform DB stores a secret reference, not the raw value. Record a database backup as verified only after an isolated restore test passes.

Useful initial constraints: unique normalized user email; unique workspace/name for projects and servers; same-workspace foreign keys; unique environment/generation for deployments; unique webhook delivery ID; unique operation idempotency key; and indexed active sessions, memberships, due jobs, and environment release history. Keep schema changes in numbered migration files rather than in HTTP startup code.

## 5. API contract and one complete request

The API uses JSON over HTTPS under `/api/v1`. Human routes use browser sessions. `/agent/v1` uses a server-specific agent identity. `/webhooks/github` verifies GitHub's signature; neither agent credentials nor browser sessions can substitute for it.

### One response format for JSON REST endpoints

Every first-party **JSON** endpoint in `/api/v1` and `/agent/v1` uses the same envelope. The HTTP status line remains authoritative; `status_code` in the body repeats it for a uniform frontend/client contract and must always match it. `message` is a short, safe human-readable summary. `result` contains the typed data returned by the service/business logic, or `null` when there is no data. `request_id` ties the response to logs. Errors may also include a stable `error.code` and safe field validation details; never put a stack trace, SQL error, credential, or raw upstream response in the message. [HTTP status semantics](https://www.rfc-editor.org/rfc/rfc9110.html), [OWASP error handling](https://cheatsheetseries.owasp.org/cheatsheets/Error_Handling_Cheat_Sheet)

```json
{
  "status_code": 200,
  "message": "Deployment loaded",
  "result": {
    "deployment_id": "dep_123",
    "status": "running",
    "live_release": "e72d0a9",
    "candidate_release": "a81c3f2"
  },
  "request_id": "req_456"
}
```

The module's operation file, such as `deployments/model/get_deployment.go`, defines the **result's** `GetDeploymentResponse` struct. It does not repeat the envelope fields. `platform/httpapi/response.go` defines the shared `Envelope[T]`, `WriteSuccess`, and `WriteError` helpers and is the only normal path for writing JSON responses. The handler converts a service result into its operation response struct, chooses the correct HTTP status, and calls the helper. `platform/httpapi/errors.go` maps known service errors to HTTP status and stable public error codes. The service and repository return domain results/errors; they do not format HTTP JSON or choose response messages.

```go
// Shape in platform/httpapi/response.go; implementation also sets Content-Type,
// takes request_id from middleware, JSON-encodes before writing headers,
// and guarantees body status_code == the HTTP status.
type Envelope[T any] struct {
    StatusCode int       `json:"status_code"`
    Message    string    `json:"message"`
    Result     T         `json:"result"`
    RequestID  string    `json:"request_id"`
    Error      *APIError `json:"error,omitempty"`
}

type APIError struct {
    Code   string            `json:"code"`
    Fields map[string]string `json:"fields,omitempty"`
}

func WriteSuccess[T any](w http.ResponseWriter, r *http.Request, status int, message string, result T) {
    writeJSON(w, status, Envelope[T]{
        StatusCode: status, Message: message, Result: result,
        RequestID: requestID(r.Context()),
    })
}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
    status, code, message, fields := publicError(err)
    writeJSON(w, status, Envelope[any]{
        StatusCode: status, Message: message, Result: nil,
        RequestID: requestID(r.Context()),
        Error: &APIError{Code: code, Fields: fields},
    })
}

// Sketch: requestID, publicError and writeJSON are implemented in this package.
// writeJSON marshals before WriteHeader, sets application/json, and checks status.
// Unknown errors get a generic public message; private details are logged by ID.
```

| Operation | HTTP status | `message` and `result` |
| --- | --- | --- |
| GET one or list | `200 OK` | A short loaded message; typed object, or `{ "items": [], "next_cursor": null }` for an empty list. |
| POST that creates immediately | `201 Created` | Created message; new resource ID/details. |
| POST that starts background work | `202 Accepted` | Accepted message; operation ID and a status URL. `202` means work is not finished yet. |
| PUT/PATCH update | `200 OK` | Updated message; current resource/version. |
| DELETE with JSON confirmation | `200 OK` | Removed/retired message; result such as `{ "deleted": true }`. |
| Expected failure | Matching `4xx` or `5xx` | Safe message; `result: null`, plus stable `error.code`. |

For example, a queued deployment returns HTTP **202** with `status_code: 202`, `message: "Deployment queued"`, and `result: { "deployment_id": "...", "operation_id": "...", "status_url": "..." }`. A forbidden attempt returns HTTP **403** with `status_code: 403`, `message: "You do not have access to this environment"`, `result: null`, and `error: { "code": "ACCESS_DENIED" }`. The status code conveys the request outcome; a deployment's own `result.status` conveys whether that ongoing deployment is queued, running, live, or failed.

**Protocol exceptions:** a file download returns file bytes, and server-sent events return an event stream; neither is a JSON response. GitHub webhook acknowledgments and redirects/callbacks follow their external protocol. HTTP `204 No Content`, `304 Not Modified`, and responses to `HEAD` cannot carry a JSON body, so do not choose `204` for endpoints whose contract promises this envelope. [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) The shared helper must not try to write JSON after headers or an event stream have started.

On the frontend, `web/src/api/types.ts` defines or generates `ApiResponse<T>` matching the envelope. `web/src/api/client.ts` checks the real HTTP status, decodes the envelope, checks that `status_code` matches, and returns typed `result` to the feature. It uses `error.code` for behavior and displays only safe messages. If an external service or future AI feature supplies data, its adapter validates and maps that data to the module's response type before the shared writer sends it; it does not send raw provider output directly.

| Route | Caller | Result |
| --- | --- | --- |
| `POST /api/v1/auth/signup` | Visitor | Pending account and verification instruction |
| `POST /api/v1/auth/login` | Visitor | Browser session cookie or MFA challenge |
| `GET /api/v1/me` | Signed-in user | User and allowed workspaces |
| `POST /api/v1/workspaces/{wid}/servers/enrollments` | Workspace Admin | One-use enrollment code shown once |
| `POST /api/v1/workspaces/{wid}/environments/{eid}/deployments` | Authorized Deployer | `202 Accepted`, deployment ID, operation ID |
| `GET /api/v1/workspaces/{wid}/deployments/{did}` | Authorized reader | Live/candidate status and sanitized stages |
| `GET /api/v1/workspaces/{wid}/events` | Authorized reader | Reconnectable progress stream |
| `POST /agent/v1/enroll` | Unenrolled agent with one-use code | Rotatable server identity |
| `POST /agent/v1/jobs/claim` | Enrolled agent | Only an assigned leased job |
| `POST /webhooks/github` | GitHub signed delivery | Durable receipt; duplicates do not create new work |

**Example deployment request:** React submits an environment ID, an already verified build ID, the expected environment version, and an idempotency key. `deployments/handler.go` decodes `deployments/model.CreateDeploymentRequest`. `deployments/service.go` checks the user's grant and the build proof, starts one PostgreSQL transaction, and coordinates the deployment, job, and audit repositories through that transaction. The deployment repository uses rows from `deployments/repository/model.go`; the service locks the environment, checks for conflicting work, increments the desired generation, stores an immutable release snapshot, creates a job, writes an audit event, and commits them together. The handler returns `deployments/model.CreateDeploymentResponse`; a retry with the same idempotency key returns the existing operation. The worker/agent then execute asynchronously. An SSE stream or a normal GET shows progress. If the agent disconnects while switching traffic, `deployments/reconcile.go` compares the database with the host's observed route before allowing another attempt.

## 6. Private repository and private image access

`github/appclient.go` holds the GitHub App integration. A workspace administrator installs the App on **selected repositories**. Store installation and repository IDs, not a user's GitHub password. The backend signs App requests with a private key kept in protected storage and obtains short-lived installation tokens with only the needed repository permissions. GitHub installation tokens expire after one hour; a token cannot exceed the installation's approved repository and permission scope. [GitHub App token documentation](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app)

`github/webhook.go` verifies `X-Hub-Signature-256` against the **raw** HTTP body, deduplicates the delivery ID, and records it before acknowledging. The worker retrieves and verifies the workflow run, commit, branch, attempt, and image digest independently. A webhook body alone must not authorize a deployment. [GitHub webhook validation](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries)

The GitHub Actions workflow can publish its package with its temporary workflow token. Pulling a **private GHCR image on the Linux host** is separate: the owner must provide a credential with package read access for that package, and the platform must test and rotate it. Do not copy the GitHub App private key, a user's password, or a broad repository token to the agent. [GHCR authentication](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)

## 7. What to build before installing an agent

The local demo is **not yet an installable production agent**. Before putting it on a real host, build these pieces:

1. **Agent HTTP protocol:** versioned `/agent/v1` enrollment, heartbeat, claim, lease renewal, progress, activation permission, and completion routes. Authenticate every call to one server identity.
2. **Durable control plane:** PostgreSQL server/enrollment/job/lease/release tables and a worker. API restart must not erase pending work.
3. **Local journal:** the agent records job ID, desired generation, candidate container, completed steps, and observed route under its state directory. On restart it inspects the host before repeating anything.
4. **Typed executor:** start with `DeployImage` only. Add files and backups after they have their own permissions and host restrictions. The agent never executes a command string supplied by the browser.
5. **Published binaries:** reproducible, versioned Linux builds for supported architectures, a release checksum and preferably a signature/attestation, an update/rollback procedure, and a compatibility range between API and agent.
6. **Installer and service template:** an installation package or reviewed script that verifies the release before installation, creates service identity/state paths, installs the binary and systemd unit, and reports useful errors.

For the first host, support **Linux amd64** only; add arm64 after testing the Docker, proxy, and backup paths there. Go uses `GOOS` and `GOARCH` for target builds. [Go target platform documentation](https://go.dev/doc/install/source)

## 8. Installing and enrolling on a Linux server

These are **operator steps for the future implementation**, not commands that currently work in this repository. Use the exact released version, checksum/signature, host architecture, and download URL shown by the real product. Do not put an enrollment code in a shell argument, shell history, URL, or systemd unit.

### A. Prepare the host

- Install a supported Linux version, Docker Engine, and the selected reverse proxy. Make sure the host has outbound HTTPS to the platform API, registry, and backup destination. DNS for the application domain must point at the host.
- Reserve enough disk and memory to hold the current and candidate containers during a deployment. Keep application data and backup scratch space on intentional volumes.
- Create a dedicated `desk-agent` service account. If it must join the `docker` group to operate Docker, treat that account and its credentials as **host-root-equivalent**: Docker access can control host mounts and containers. Do not expose `/var/run/docker.sock` to deployed application containers. [Docker daemon security](https://docs.docker.com/engine/security/)
- Keep the non-secret agent config in `/etc/deployment-desk/` and its writable journal/identity in `/var/lib/deployment-desk/`. The installer creates the state directory owned by `desk-agent` with mode `0700`; identity files use mode `0600`. Only that service identity and authorized host administrators can read them.

### B. Download and verify a released binary

The dashboard should show a versioned artifact for the detected architecture, a trusted verification method, and a one-use enrollment code. Verify the release signature against a public key or trust root obtained independently of the download. A checksum downloaded from the same compromised location by itself does not prove who published the binary. After verification, install the binary at `/usr/local/bin/deployment-desk-agent` with root ownership and executable permissions. Then install a reviewed `deployment-desk-agent.service` systemd unit.

For example, after a release process exists, CI could produce the first Linux binary from `backend/` with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o dist/deployment-desk-agent-linux-amd64 ./cmd/agent`. Use `CGO_ENABLED=0` only after confirming all chosen dependencies and agent functions work without CGO. Publish the exact binary, version, digest, and signature together; test the published artifact on a clean supported host, not only the developer's machine.

An `agent.example.yaml` should contain **non-secret** settings only:

```yaml
api_url: https://desk.example.com
state_dir: /var/lib/deployment-desk
docker_socket: unix:///var/run/docker.sock
# Server ID and private identity are written only after enrollment.
```

The platform URL is an example. The agent must reject insecure HTTP outside a deliberately isolated development mode and must verify the management server's TLS certificate. The real installer can prepare the account and paths like this on a supported system, after Docker is installed and after the binary and unit have been verified:

```sh
sudo useradd --system --home-dir /var/lib/deployment-desk --shell /usr/sbin/nologin desk-agent
sudo usermod -aG docker desk-agent
sudo install -d -o desk-agent -g desk-agent -m 0700 /var/lib/deployment-desk
sudo install -d -o root -g desk-agent -m 0750 /etc/deployment-desk
sudo install -o root -g root -m 0755 ./deployment-desk-agent /usr/local/bin/deployment-desk-agent
sudo install -o root -g desk-agent -m 0640 ./agent.yaml /etc/deployment-desk/agent.yaml
sudo install -o root -g root -m 0644 ./deployment-desk-agent.service /etc/systemd/system/deployment-desk-agent.service
sudo systemctl daemon-reload
```

These commands illustrate the packaging contract; the named binary, config, and unit are **not present in this workspace yet**. An actual installer must handle an existing user/group, unsupported OS, missing Docker, and failure halfway through safely. Joining the `docker` group is a deliberate privileged step that should appear clearly in the install review.

An example **unit template** is below; its paths and permission restrictions must be tested with the real Docker, proxy, file, and backup operations:

```ini
[Unit]
Description=Deployment Desk agent
Wants=network-online.target
After=network-online.target docker.service
Requires=docker.service

[Service]
Type=simple
User=desk-agent
SupplementaryGroups=docker
ExecStart=/usr/local/bin/deployment-desk-agent run --config /etc/deployment-desk/agent.yaml
Restart=on-failure
RestartSec=5s
StateDirectory=deployment-desk
UMask=0077
NoNewPrivileges=yes

[Install]
WantedBy=multi-user.target
```

`SupplementaryGroups=docker` does **not** make the agent low privilege in practice. It grants powerful Docker control. Keep the API's job authorization, agent job allowlist, container configuration validation, and host credential protection even if the service runs under a named non-root account. `StateDirectory=` gives the service a persistent state path; systemd service and execution options are documented in [systemd.service](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html) and [systemd.exec](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html).

### C. Enroll once, interactively

1. A Workspace Admin clicks **Add server**. Go stores the server record and a **hash** of a one-use code with a short expiry (the current proposal is 15 minutes). The dashboard shows the code once.
2. On the host, the operator runs `sudo -u desk-agent /usr/local/bin/deployment-desk-agent enroll --config /etc/deployment-desk/agent.yaml`. The command prompts for the code through standard input, without echoing it or placing it in the process arguments. The installer must first make the config readable and the state directory writable by `desk-agent`.
3. The agent generates a server-specific identity locally and sends the code, identity proof, agent version, OS/architecture, and basic capability data to `POST /agent/v1/enroll` over HTTPS. It validates the API server certificate and configured endpoint.
4. Go atomically checks the code hash, expiry, unused status, workspace/server, and enrollment policy. It consumes the code and returns only that server's credential or certificate material. The agent writes its private identity with restricted permissions.
5. Start the unit with `sudo systemctl enable --now deployment-desk-agent`. Check `systemctl status deployment-desk-agent` and `journalctl -u deployment-desk-agent -n 100 --no-pager`. The dashboard should show the last heartbeat, agent version, Docker availability, CPU architecture, disk, and memory.

If enrollment times out after the API consumes the code, the agent and API must reconcile the identity exchange safely; do not blindly create a second identity. Reusing a consumed code must fail. Rotating an identity should keep old and new credentials in a short, controlled overlap until the agent confirms the new one.

### D. Normal operation and recovery

The agent periodically sends a heartbeat, claims only jobs for its server, renews the lease during long work, and reports events with increasing sequence numbers. Before a traffic switch, it asks the API to authorize the **current desired generation**. It pulls an exact image digest, starts a candidate, checks readiness, switches the reverse proxy, checks the public route, and reports the observed live digest. A failed candidate leaves the old route intact. If disconnected during a switch, the agent reads its journal and actual Docker/proxy state; the API marks the operation uncertain until they agree.

To update the agent, publish and verify a new version, drain new job assignment, wait for a safe operation boundary, replace the binary, restart the unit, and check heartbeat/version and observed live releases. Keep a known-good binary for rollback. Revoking a server in the dashboard prevents new claims and invalidates its identity; it does not magically delete containers already running on that host.

## 9. Frontend files and future mobile app

`web/src/api/client.ts` sends same-origin HTTPS requests with browser cookies, CSRF protection, timeouts, and stable error handling. It clears password/secret form values after submission and never persists them in local storage. `api/types.ts` should come from a versioned OpenAPI contract once endpoints stabilize, so the Go response and TypeScript types cannot drift silently.

Each `features/*` folder owns its pages, forms, feature-specific components, and request hooks. `components/` holds visual primitives shared across features. A deployment screen should show **live release**, **candidate release**, current stage, and safe next action from server responses. It must not infer that traffic switched from a completed build alone. React can disable unauthorized actions for clarity; Go still enforces the permission.

The future `mobile/` app is another client of the **same API, IDs, statuses, and permissions**. Build mobile-specific navigation and cards rather than copying desktop tables. Plan its authentication separately from the browser cookie: native OAuth/OpenID Connect, if chosen, should use the system browser and PKCE; a mobile app cannot keep a shared client secret private. [OAuth for Native Apps](https://www.rfc-editor.org/info/rfc8252/)

## 10. Security rules tied to the assets

| Asset or boundary | Required control | Practical check |
| --- | --- | --- |
| User sessions | Random opaque verifier; hash in DB; secure cookie; expiry/revocation; MFA for sensitive actions | Logout/revocation immediately blocks the next API call. |
| Workspace data | Check active membership and resource workspace on every request; same-workspace DB constraints | Swap a project/server ID from another workspace; request is denied. |
| GitHub App key/tokens | Protected key; shortest useful token lifetime, repo and permission scope; no browser exposure | Secret scanner and API response review find no credential. |
| GitHub webhook | HMAC on raw body; delivery deduplication; independent build verification | Modified body and duplicate delivery create no deployment. |
| Agent identity | One server per credential; rotation/revocation; outbound TLS; leased jobs | Stolen/revoked identity cannot claim another server's job. |
| Docker host | Typed job allowlist; validated image/digest/volumes; no Docker socket in app containers | Malformed job cannot mount an arbitrary host directory. |
| Runtime/backup secrets | Protected store; operation-scoped delivery; redacted logs | Progress events and logs contain only secret names/versions. |
| File access | Admin-approved roots and host-side path enforcement, including symlink/rename checks | `../` and symlink escape attempts fail on the agent. |
| Releases | One active environment operation, generation check, journal, observed route reconciliation | Older build or repeated job cannot replace a newer live release. |
| Backups | Off-server encrypted copy, verified upload, isolated restore test | Restore a known record into a fresh database. |

## 11. Build order and acceptance checks

| Phase | Implement | Proof before moving on |
| --- | --- | --- |
| 1. Identity and data | Migrations, database pool, signup, verification, login, workspace Owner, permission checks | Two users cannot read each other's workspace; restart preserves sessions/config. |
| 2. Durable agent link | Enrollment, agent identity, heartbeat, jobs, leases, local journal | Restart API and agent; actual host state and dashboard state reconcile. |
| 3. Private repository | GitHub App install, selected repo IDs, verified webhook, setup PR | Revoked access is shown; duplicate or forged webhook creates no job. |
| 4. First real release | Verified build, digest pull, candidate health, route switch, rollback | Good commit becomes live; bad candidate leaves previous release serving. |
| 5. Operations | Scoped permissions, secret rotation, file roots/trash, audit | Staging grant cannot act on production; path escape is rejected. |
| 6. Recovery | Off-server backups and isolated restore tests | A fresh database recovers a known record, with measured duration. |

**Decisions still to confirm before production:** whether public signup is enabled; which actions require MFA or production approval; supported Linux distributions/architectures and proxy; secret manager and package release trust root; acceptable data loss and restore time for each application database. These choices affect policy and operations, not the core code boundaries above.
