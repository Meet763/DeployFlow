# Your deployment platform — full architecture and user journey

**Document status — proposed implementation plan.** Go backend, Go server agent, and React with TypeScript are the choices you have approved. The account rules, permissions, database structure, and defaults below are proposals you can review before implementation.

The goal is simple. You create a repository, connect it and your server once, enter configuration in your dashboard, and select the deployment branch. Each approved update then builds an image and deploys it. You use the same dashboard to give teammates access, inspect server files, and manage recoverable backups.

Your visual design will be supplied separately. This document specifies the information, actions, and feedback each screen needs. The example project throughout is **Shop**, inside your team's **My Company** workspace.

## Contents

1. Words used in this document
2. Decisions and proposed first production release
3. Architecture and where each program runs
4. Signup, login, recovery, and sessions
5. Admin roles, invitations, and project access
6. Complete setup journey from a new account
7. Deployment flow and failure handling
8. Server files and database recovery
9. Screens and admin panels
10. API conventions
11. Account and administration APIs
12. Integration, server, project, and deployment APIs
13. File, backup, and agent APIs
14. PostgreSQL schema and relationships
15. Transactions, retries, and permission changes
16. Operating, protecting, and scaling the platform
17. Implementation order and acceptance checks
18. Decisions to confirm and source references

## 1. Words used in this document

| Word | Meaning in your software | Example |
| --- | --- | --- |
| User | One person with a login | You or a teammate |
| Workspace | One team's private area containing its members and projects | My Company |
| Membership | The connection between a user and a workspace | Ravi belongs to My Company |
| Role | A named collection of allowed actions | Viewer can see status |
| Permission | One action a person may perform | Deploy Shop to production |
| Project | A group of applications and their environments | Shop |
| Application | One thing that produces a runnable image | Shop API |
| Environment | A separate running setup with its own credentials and release history | Staging or production |
| Agent | A Go program installed on your server that executes assigned jobs | Pull an image and check its health |
| API | A defined way for one program to ask another to do something | React asks Go to create a deployment |
| Database table | A collection of records of one kind | A users table holds user records |
| Foreign key | A rule connecting a record to a real record in another table | An application must belong to an existing project |
| Image | The packaged application stored in GHCR and downloaded by Docker | Shop built from a particular commit |
| Container | A running instance of an image | The Shop process receiving requests |
| Digest | The identifier for the exact published image | An image reference ending in sha256 and its value |
| Webhook | A message GitHub sends when something happens | A workflow finished |
| Queue | A stored list of work waiting to run | Deployment waiting for its server |
| Lease | Temporary ownership of a job | Agent A may execute this job until the lease expires |
| Secret reference | An identifier pointing to a credential in protected storage | The reference for a database password |
| Audit event | A record of who did what and when | Admin removed a teammate's access |

## 2. Decisions and proposed first production release

Build the complete first release for one organization or several isolated workspaces, selected GitHub repositories, Linux servers, Docker applications, and PostgreSQL backups. A user can belong to several workspaces. Each environment initially deploys to one server. Multiple projects can use a server within the same workspace.

Start with an existing Dockerfile and one documented Node.js template. A custom application must provide its build, start, test, health, and migration requirements. Broader automatic stack detection can follow once a template has a verified build and recovery flow.

| Decision | Proposed choice | Reason |
| --- | --- | --- |
| Frontend | React, TypeScript, Vite | Interactive forms, deployment progress, files, and admin screens |
| Backend | Go HTTP API with separate modules in one codebase | Shared rules for authorization and operations |
| Agent | Go executable installed as a Linux system service | Local Docker and file operations continue independently of a browser |
| Database | PostgreSQL with versioned SQL migrations | Durable records, constraints, and transactions |
| Background work | Go worker using a PostgreSQL jobs table | Work survives an API restart |
| Container operations | Docker Go SDK on the agent | Typed operations with a pinned, tested API compatibility range |
| Login | Email and password, verified email, server-side sessions, MFA for workspace administrators | Clear account and invitation flow |
| Images | GitHub Actions builds and GHCR stores images | The application server downloads prepared releases |
| Routing | A reverse proxy on each application host | A stable domain can switch between healthy releases |
| Backup destination | S3-compatible object storage | Recovery copies survive loss of the application host |
| Visual design | Your forthcoming design | Screen requirements below guide implementation |

Public signup is proposed as a deployment setting. When enabled, a verified user may create a workspace and become its Owner. When disabled, an operator bootstraps the first Owner and later accounts join through invitations. A new signup never becomes an administrator of another workspace.

## 3. Architecture and where each program runs

```mermaid
flowchart TD
    Browser[React dashboard in your browser] -->|HTTPS| API[Go API]
    API --> DB[(Platform PostgreSQL)]
    API --> Secrets[Secret store]
    API --> GitHub[GitHub App API]
    API --> Email[Email provider]
    GitHub -->|Verified webhook| API
    Worker[Go worker and scheduler] --> DB
    Worker --> GitHub
    Worker --> Secrets
    GitHub --> Actions[GitHub Actions build runner]
    Actions --> GHCR[Container registry]
    subgraph ApplicationServer[Your Linux application server]
        Agent[Go agent]
        Proxy[Reverse proxy]
        Containers[Application containers]
        Volumes[Persistent files]
        AppDB[(Application database)]
        Proxy --> Containers
        Containers --> Volumes
        Containers --> AppDB
        Agent --> Containers
        Agent --> Proxy
        Agent --> Volumes
        Agent --> AppDB
    end
    Agent -->|Outbound HTTPS for jobs and progress| API
    Agent -->|Image pull| GHCR
    Agent --> Backups[Off-server backup storage]
```

Read this from the browser down. React shows information and sends requests. Go checks who is asking and stores the request. A worker prepares longer operations. The server agent receives work through a connection it opens to the API, performs the local operation, and sends progress back.

The diagram's agent-to-API arrow carries both its requests and the API's responses. The API returns the assigned job on this connection. An inbound agent port on the application server is unnecessary.

Run the API, worker, and platform database on management infrastructure. Run the agent, proxy, and application containers on the application host. An application deployment should not restart its own management API. Serve the compiled React files through the management HTTPS endpoint, with the API under /api/v1.

Keep business modules together initially. Suggested Go packages are identity, workspaces, permissions, github, servers, projects, deployments, files, backups, jobs, and audit. These names identify ownership of code. API and worker executables reuse the same packages. Agent contracts live in a versioned shared package. The agent only receives typed operations with validated inputs.

## 4. Signup, login, recovery, and sessions

### 4.1 A person creates an account

1. The signup screen asks for name, email, and password.
2. The API validates the fields, applies signup limits, and creates a pending user. Store a password hash using an established password-hashing library. Password values never appear in logs or API responses.
3. Save a short-lived email verification token as a hash and enqueue the email in the same database transaction.
4. The email link opens a verification page. A confirmation action submits the token. Merely loading a URL does not consume it, so email scanners cannot complete the action.
5. Once verified, the user can sign in. If they have a pending invitation, show that invitation. Otherwise offer workspace creation when public creation is enabled.
6. Creating My Company creates the workspace and its Owner membership together.

Use a normalized email column with a unique index for matching and duplicate detection. Preserve the address as entered for display. Use generic responses for account discovery and recovery so responses do not disclose whether another person's email is registered. [OWASP authentication guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)

### 4.2 A returning person logs in

1. They submit email and password over HTTPS.
2. Go checks the account is active and verified, checks the password, and applies login throttling.
3. Where MFA is required, finish the MFA challenge before creating a full session. Propose TOTP through a maintained library, with individually hashed recovery codes.
4. Create a session record and set an opaque cookie with Secure, HttpOnly, and SameSite protection. Rotate the session identifier after login and privilege-sensitive authentication.
5. React calls /me to receive the user's profile and active memberships. A user with two workspaces chooses which one to open.
6. Every protected API request checks the session, active membership, resource workspace, and required permission. A selected workspace in the browser is a convenience, not an authorization source.

Proposed session defaults are a 12-hour absolute lifetime and a 60-minute idle timeout. Logout revokes that session. A session management screen lets a user revoke other sessions. State-changing browser requests require CSRF protection and origin validation. [OWASP session guidance](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)

### 4.3 Password and MFA recovery

Forgot password always returns the same outward response. If an active account exists, send a single-use, expiring reset token. A successful reset consumes the token, changes the password hash, revokes existing sessions, and sends a notification. Repeated token submissions fail.

MFA setup requires recent password authentication and confirmation of a working code. Issue recovery codes once. Changing or removing MFA requires recent authentication plus a factor or recovery code. Platform operators use a documented, audited identity recovery procedure for exceptional cases. They cannot view a user's password.

Disabling a user globally revokes sessions and blocks access to all memberships. Suspending a workspace blocks access and new management operations for that workspace. Running applications continue serving, and suspended jobs await an explicit resume decision.

## 5. Admin roles, invitations, and project access

There are two administration areas. A **Platform Operator** operates the software installation and handles global account suspension, workspace limits, email delivery failures, and platform health. A **Workspace Owner or Admin** manages one team's people, projects, servers, and permissions.

Platform Operator status does not automatically grant application secrets or file access. Routine support uses operational metadata. Any exceptional support access requires explicit workspace authorization, a time limit, and an audit record. Build this exceptional access feature only when operations require it.

### 5.1 Proposed access rules

| Role | Scope | What the person can do |
| --- | --- | --- |
| Owner | Entire workspace | All workspace actions, ownership transfer, and workspace deletion |
| Admin | Entire workspace | Invite Members, grant project access, connect servers and GitHub, configure deployments and backups |
| Member | Workspace membership | See projects explicitly granted to this member |
| Viewer | One project grant | Read project configuration, redacted deployment logs, and release/backup status |
| Deployer | One project grant | Viewer actions plus deploy, retry, cancel pending releases, and rollback where environment policy permits |
| Maintainer | One project grant | Deployer actions plus application and pipeline configuration and secret replacement |

Owner and Admin have access to all workspace projects. Members receive Viewer, Deployer, or Maintainer grants per project, with either all-environments scope or a selected list of environments. A member with no project grants sees a message that access is awaiting assignment. Environment-scoped members see basic project identity and only their assigned environments, logs, releases, and settings.

A staging-only Deployer can deploy Shop staging. Production access requires an additional explicit assignment. Changes that affect the whole application, such as its build workflow, repository, shared secrets, or creation of environments, require an all-environments Maintainer or an Admin. An environment-scoped Maintainer can change only that environment's runtime settings and credentials. A new environment is included automatically only for grants marked all-environments.

Sensitive extra permissions are **files.read**, **files.delete**, **backups.run**, **backups.restore-test**, and **production.approve**. These are separate grants on a project and environment. Viewing deployment logs can reveal application data, so redact secrets and document this access. Database restore into a live environment is reserved for Owner/Admin with recent MFA and an explicit recovery confirmation.

Only an Owner can invite or promote an Admin, transfer ownership, or demote an Admin. An Admin can invite a Member and assign that member any project role or extra permission within the workspace. This prevents an Admin invitation from silently granting another person workspace-wide control.

Keep at least one active Owner. Ownership transfer requires acceptance by an active verified member and runs atomically. Workspace deletion requires an Owner and a typed workspace confirmation, and first shows the affected projects, credentials, and managed resources.

### 5.2 Admin invites a teammate

1. You open Members, enter Ravi's email, choose Member, and grant Deployer on Shop staging.
2. The API verifies your invitation permission and the validity of every grant. It creates one pending invitation and queues an email.
3. The email contains a random single-use token. Store its hash, proposed grants, sender, expiry, and status. Proposed expiry is 72 hours.
4. Ravi opens the invitation. If he already has an account, he signs in. Otherwise he signs up and verifies his email.
5. The verified account email must match the invited email. Signing into a different account shows a request to switch accounts.
6. Ravi confirms acceptance. Go checks the token, expiry, workspace status, and the inviter's current authority, then creates membership and grants and consumes the invitation in one transaction.
7. Ravi now sees Shop staging. Production and other projects remain inaccessible unless assigned.

Re-sending revokes the old invitation token and sends a new one. An expired link offers a request to the administrator for another invitation. Acceptance of an already completed invitation returns its existing result to the same member. Revocation immediately makes a pending link unusable.

Removing access is enforced on each API request and again when a human-requested queued job begins. It also closes affected event streams. Already running host operations reach a safe boundary and report their outcome. Revocation does not pretend to undo completed work. [OWASP authorization guidance](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)

## 6. Complete setup journey from a new account

### Step 1 — Create My Company

You sign up, verify email, and log in. You create a workspace called My Company and become its Owner. The setup screen shows GitHub connection, server connection, application setup, first deployment, and first backup as individual completion states. An interrupted setup resumes from saved state.

### Step 2 — Connect your GitHub repository

Choose Connect GitHub. Approve installation of your platform's GitHub App for selected repositories. Link the callback to the initiating signed-in administrator using a short-lived state value and verify the installation through GitHub before storing it.

The integration requests the permissions needed for generated setup PRs, reading workflow results, and writing requested build secrets. GitHub installation approval and a user logging into this platform are separate actions. Membership in My Company does not itself grant GitHub repository permissions.

Select your repository from the installed repository list. Store GitHub's numeric repository ID so a rename does not break ownership mapping. If an organization must approve installation, display Pending approval and let setup resume after approval.

### Step 3 — Add your Linux server

Click Add server and give it a name such as shop-server. The API creates an enrollment record with a single-use token that expires after 15 minutes. Show an installer command that downloads a published, versioned agent and verifies its published checksum or signature using established tooling.

Run that command once on your server with the required host privileges. The agent registers, exchanges the enrollment token for a per-server identity, and runs as a supervised service. It reports OS, architecture, Docker version, free disk, memory, and agent version.

The server is Ready only after compatibility and connection tests succeed. Show actionable errors such as Docker unavailable, wrong CPU architecture, or insufficient disk. Agent rotation and revocation are available from the server detail screen.

### Step 4 — Create Shop and its application

Create project Shop and application shop-api. Select the repository, Dockerfile location, build context, and test preset. The build context is the repository directory Docker receives when building.

Create a staging environment. Choose its server, deployment branch, domain, container port, readiness path, memory/CPU limits, and persistent volumes. DNS must point at the chosen host. Check DNS and proxy readiness before declaring the domain ready. Use an automated certificate provider through the reverse proxy and display certificate errors.

Create production separately with its own secrets and policy. Propose automatic staging and production with optional approval. Your intended fully automatic flow is available when production approval is disabled by an authorized administrator.

### Step 5 — Enter credentials once

| Purpose selected in the dashboard | Where the credential goes | What the user sees |
| --- | --- | --- |
| Build secret | GitHub Actions repository or environment secret | Saved, syncing, failed, or replacement required |
| Application secret | Protected store, then only to the assigned runtime | Name, version, last changed time |
| Registry pull credential | Protected store, delivered to the assigned agent | Test pull result and expiry |
| Backup access | Protected store, delivered to the backup execution context | Connection test and destination |

For a GitHub secret, retrieve the repository's public key and use GitHub's documented encryption with a maintained library. GitHub permits creation and updates with the required Secrets write permission. Reading the value back is unavailable, so replacement supplies a new value. Retain a protected temporary version only until synchronization succeeds, then discard it if no runtime use requires retention. [GitHub Actions secrets API](https://docs.github.com/en/rest/actions/secrets)

GitHub Actions can publish the repository's package using its temporary workflow token. A server pulling private GHCR images needs independent read access. Guide the owner through authorizing a dedicated account with package access and a classic token scoped to read:packages, then verify a real pull. The software cannot grant itself consent to someone's external account. [GHCR authentication](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)

### Step 6 — Generate and merge the setup PR

The platform previews files and settings and opens a PR containing the workflow and any approved Dockerfile template. Review collisions with existing files. Use a versioned template so upgrades are reviewable.

PR checks test code with limited credentials. A push to the selected deployment branch runs the release workflow. Branch protection should require PRs if you want every deployment to originate from a merge. A branch push trigger also matches direct pushes. The setup screen must display the actual policy and any GitHub plan limitations.

### Step 7 — Watch the first release

Merge the setup PR. Show the real stages as Testing, Building, Publishing, Awaiting approval if enabled, Queued, Pulling image, Starting container, Checking health, Switching traffic, and Live.

Link the GitHub run and commit. Show a useful failure message at the failed stage. Keep the previous working version available while a candidate is checked. On the first deployment, show that no healthy release exists yet.

### Step 8 — Configure backups and invite teammates

Register the application database, choose off-server storage, and test both connections. Choose schedule, time zone, and retention. Run a backup and restore it into a disposable database. Display the age of the last backup and the last verified restore.

Invite teammates with project/environment permissions. A developer can now merge through GitHub and monitor a release through your platform. A teammate with file permission can inspect the approved uploads folder from the dashboard.

## 7. Deployment flow and failure handling

```mermaid
sequenceDiagram
    participant Dev as Developer
    participant GH as GitHub Actions
    participant Registry as GHCR
    participant API as Go API and worker
    participant Agent as Server agent
    participant Proxy as Server proxy
    Dev->>GH: Merge into deployment branch
    GH->>GH: Test and build exact commit
    GH->>Registry: Publish image
    GH->>GH: Save release record with digest
    GH->>API: Workflow completed webhook
    API->>GH: Verify run and retrieve release record
    API->>API: Apply environment policy and create job
    Agent->>API: Claim assigned job
    API-->>Agent: Digest and configuration version
    Agent->>Registry: Pull exact digest
    Agent->>Agent: Start candidate and check readiness
    Agent->>API: Request permission to activate generation
    API-->>Agent: Authorize current generation
    Agent->>Proxy: Switch to healthy candidate
    Agent->>Agent: Check route and drain old container
    Agent->>API: Report observed live digest
```

Validate GitHub webhook signatures on the raw request body, deduplicate by delivery ID, store the event, and acknowledge promptly. The worker independently retrieves the workflow result. Require the configured installation, repository, workflow, push event, branch, commit, attempt, and successful conclusion. Accept a release record only from that run and require the approved registry path. Periodically reconcile recent runs if a webhook was missed. [GitHub webhook verification](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries)

Record a configuration snapshot alongside every release. It includes the image digest, runtime settings, secret version references, volumes, domain, readiness check, and migration policy. A rollback selects a retained snapshot, validates that referenced credentials and schema remain usable, and creates a new deployment.

| Situation | Required behavior |
| --- | --- |
| Tests or image build fail | Display build failure and leave the current release serving |
| Candidate readiness fails | Stop candidate, keep old route, store bounded diagnostic logs |
| Route check fails after switch | Restore previous route and record the failure |
| Two builds finish in reverse order | Maintain a desired generation per environment. Supersede stale builds before activation. Recheck branch head and generation when authorizing a switch. |
| User clicks Deploy twice | Same idempotency key returns the original job. A separate conflicting operation returns a conflict. |
| Agent disconnects during switch | Mark outcome uncertain, reconnect, inspect actual route and containers, and reconcile before retrying |
| Agent restarts | Load its durable local journal, inspect container labels, and resume or report observed completion |
| Migration is required | Run the application's versioned migration once under the environment lock. Reconcile migration history after ambiguous failure. Use backward-compatible changes while old and new versions overlap. |
| Background workers exist | Treat worker activation separately and prevent duplicate schedulers during overlap |
| Disk or memory is insufficient | Stop before candidate launch and explain the missing capacity |
| GitHub access is revoked | Pause new builds/deployments that need it and report integration status |

Propose one active deployment per environment. The agent holds a local environment lock and persists the accepted generation. The backend issues a short-lived activation authorization only to the current job lease. A superseded lease cannot switch traffic. Recovery reads actual host state before issuing another activation.

Blue/green switching requires enough capacity for both releases. Applications with incompatible migrations may need a declared maintenance window and a separately rehearsed data recovery process.

## 8. Server files and database recovery

### 8.1 Browse and delete files

An administrator registers a permitted root such as /srv/shop/uploads and attaches it to an environment. The browser requests a root ID and relative path. The agent enforces the root at the filesystem operation, handles symlinks and concurrent renames safely, and runs the file operation with an identity restricted to that root.

List paginated metadata first. Preview only bounded permitted file types. Downloads require file-read permission and use short-lived authenticated streaming with size limits. Content is served as an attachment or escaped preview. Credentials and system directories stay outside the granted roots.

Before deletion, show the selected path, type, size, and modification time. Require the same file version when executing. Move it to a private trash directory on the same volume and record a restore location and expiry. Restore reports a conflict if the destination now exists. Permanent purge is a separate authorized operation after the retention window.

A project member cannot make an arbitrary server path accessible by editing the request. Directory deletion requires a preview with file count and limits, then an explicit confirmation. Prevent deleting a configured root. This adds useful file management while keeping the action tied to the resource the administrator actually granted.

### 8.2 Back up and restore data

The backup scheduler creates a job independent of deployment activity. A database backup requires an engine-aware method. For small PostgreSQL databases, logical dumps can be the initial option. Capture required roles, extensions, ownership, and restore instructions. For production recovery to a specific recent time, choose managed recovery or physical backups with continuous WAL archiving and test that process. [PostgreSQL continuous recovery](https://www.postgresql.org/docs/current/continuous-archiving.html)

An upload succeeds only after a completed backup, verified remote object integrity, and committed metadata. Record start/completion times, recovery point, size, checksum, object version, and engine version. A storage failure preserves the previous usable copy.

Test restore creates a separate isolated database with outbound application jobs disabled, restores the selected backup, and runs defined validation queries or a read-only application check. Record validation and duration. Only call the backup verified after this succeeds.

For a live restore, an Owner/Admin chooses the target and recovery point, sees expected data loss, authenticates recently with MFA, and confirms the maintenance operation. Pause writes, capture a pre-restore copy if possible, restore to a new target, validate, switch the application connection, and reopen writes. Preserve the old target for an agreed window.

Set an acceptable data-loss window and recovery duration per database. A daily dump can lose roughly a day's writes after the last successful recovery point. A missed backup increases that window. Monitor overdue backups as well as failures. Retention rules protect backups needed by ongoing restores and recovery chains.

## 9. Screens and admin panels

| Screen | Essential information | Main actions |
| --- | --- | --- |
| Signup and verification | Fields, email delivery status, expiry | Create account, resend, confirm |
| Login and recovery | Login form, MFA challenge, recovery state | Sign in, reset password, use recovery code |
| Workspace chooser | Workspaces the user belongs to | Open or create permitted workspace |
| Overview | Projects, active incidents, agent connectivity, backup age | Open an affected resource |
| Workspace members | Membership role, project access, invitation status | Invite, revoke invite, change grants, remove member |
| GitHub connections | Installed repositories, permissions, last check | Install, refresh access, disconnect |
| Servers | Host name, agent status, capacity, assigned environments | Enroll, rotate identity, drain, revoke |
| Application setup | Repository, build inputs, branch, environment | Save, validate, preview setup PR |
| Environment | Live commit, domain, policy, configuration | Deploy, approve, rollback, edit configuration |
| Deployment detail | Stage timeline, commit, digest, sanitized logs | Retry or cancel when valid |
| Credentials | Names, purpose, scope, expiry, sync status | Create, replace, test, retire |
| Files | Allowed roots, current path, metadata, trash | Preview, download, trash, restore |
| Database and backups | Schedules, recovery points, verification, destination | Back up, test restore, authorize live recovery |
| Workspace audit | Actor, action, target, time, outcome | Filter and inspect |
| Platform admin | Global users, workspaces, limits, service health | Suspend/reactivate, set limits, inspect delivery failures |
| Personal settings | Profile, MFA, sessions, notification preferences | Change password, manage MFA, revoke session |

Every screen needs loading, empty, access-denied, disconnected, and retry states where applicable. A disabled action should explain its missing permission or unmet requirement. Your design can choose navigation, layout, colors, typography, and component appearance around these requirements.

## 10. API conventions

An API contract states the address, caller, input, and expected result. All public endpoints start with /api/v1. Examples below show paths after that prefix.

- Use JSON over HTTPS. Long operations return HTTP 202 with an operation ID. React uses an event stream with reconnect support to follow progress and falls back to fetching the operation.
- Use UUIDs for platform resource IDs. A UUID is an opaque identifier. Authorization checks still apply to every ID.
- Require a request ID for troubleshooting. Return 400 for invalid input, 401 for no valid login, 403 for a denied action on a visible resource, 404 for missing or inaccessible resources, 409 for state conflicts, 422 for failed configuration validation, and 429 for rate limits.
- Lists accept a cursor and a bounded limit. Sort by a stable pair such as created_at and id.
- Mutating job requests accept Idempotency-Key. Store actor, workspace, route, request hash, result ID, and expiry. Reuse with a different body returns 409.
- Configuration updates require expected_version. A stale update returns 409 so one administrator cannot silently overwrite another's edit.
- Secret input fields are write-only. Responses return names and version/status metadata.
- A queued operation can be canceled immediately. An executing operation records cancellation requested and stops at a safe checkpoint. Cancellation cannot undo a completed side effect.

Example deployment request:

```http
POST /api/v1/workspaces/{workspace_id}/environments/{environment_id}/deployments
Content-Type: application/json
Idempotency-Key: a-new-client-generated-value

{
  "build_id": "UUID-of-a-successful-build",
  "expected_environment_version": 7
}
```

The backend derives the image from the verified build. It checks the member can deploy this environment, records a deployment, and returns:

```json
{
  "operation_id": "UUID-for-progress-tracking",
  "deployment_id": "UUID-for-release-history",
  "status": "queued"
}
```

The strings above are explanatory placeholders. Actual requests use valid UUIDs.

## 11. Account and administration APIs

For compactness, W means /workspaces/{workspace_id}. W is a documentation abbreviation, replaced by the full path in actual requests.

| Method and path | Caller and input | Result |
| --- | --- | --- |
| POST /auth/signup | Public, name/email/password | 202 generic verification response |
| POST /auth/verify-email | Verification token | Activates verified email or reports expired token |
| POST /auth/resend-verification | Public email | 202 generic response, rate limited |
| POST /auth/login | Email/password | MFA challenge or authenticated session |
| POST /auth/mfa/verify | Short-lived challenge and code | Consumes challenge and creates full session |
| POST /auth/logout | Current session and CSRF token | Revokes session, clears cookie |
| POST /auth/forgot-password | Email | 202 generic response |
| POST /auth/reset-password | Reset token and new password | Consumes token and revokes sessions |
| POST /auth/change-password | Logged-in user, old/new password, recent MFA if enabled | Updates hash and rotates/revokes sessions |
| POST /auth/mfa/enrollment | Recently authenticated user | Temporary setup details |
| POST /auth/mfa/enrollment/confirm | Enrollment ID and valid code | Enables factor, issues recovery codes once |
| POST /auth/mfa/removal | Recent authentication and factor/recovery proof | Removes factor if workspace policies allow |
| GET /me | Logged-in user | Profile and active memberships |
| PATCH /me | Logged-in user, name and notification preferences | Updated profile |
| GET /me/sessions | Logged-in user | Session metadata |
| DELETE /me/sessions/{id} | Session owner | Revokes selected session |
| POST /workspaces | Verified user with creation permission, name | Workspace and Owner membership |
| GET /workspaces | Logged-in user | Accessible workspaces |
| GET W | Active member | Workspace details appropriate to role |
| PATCH W | Owner/Admin, editable settings and expected_version | Validated settings |
| POST W/invitations | Owner/Admin, email, workspace role, project grants | Invitation ID and delivery status |
| GET W/invitations | Owner/Admin | Pending/expired/accepted/revoked invitations |
| POST W/invitations/{id}/resend | Authorized inviter | Rotates token and queues mail |
| DELETE W/invitations/{id} | Owner/Admin | Revokes pending invitation |
| POST /invitations/inspect | Invitation token | Limited workspace/sender context |
| POST /invitations/accept | Verified matching user and token | Membership and current grants |
| GET W/members | Owner/Admin | Member list and access |
| PATCH W/members/{id} | Owner/Admin within grant rules | Role/state update with version check |
| PUT W/members/{id}/grants | Owner/Admin, project role, environment scope/list, and extra permissions | Atomically replaces specified member's grant set |
| DELETE W/members/{id} | Owner/Admin within role rules | Revokes membership and future access |
| POST W/ownership-transfers | Owner, target member | Pending transfer challenge |
| POST W/ownership-transfers/{id}/accept | Target, recent MFA | Atomic owner transition |
| GET W/audit-events | Owner/Admin | Paginated sanitized audit events |
| DELETE W | Owner, recent MFA, confirmation and expected_version | Queued controlled workspace retirement |
| GET /admin/users and /admin/workspaces | Platform Operator | Global operational metadata |
| PATCH /admin/users/{id} | Platform Operator, active/suspended, reason | Audited account state and session revocation |
| PATCH /admin/workspaces/{id} | Platform Operator, state/limits/reason | Audited changes |
| GET /admin/health | Platform Operator | Queue age, integration/mail failures, storage health |

Use provider callbacks, if later adding SSO, as separate identity routes. Initial email verification and invitation acceptance must still map to the same user and membership rules.

## 12. Integration, server, project, and deployment APIs

All W routes first check active workspace membership and then the listed resource permission.

| Method and path | Required access and input | Result |
| --- | --- | --- |
| POST W/github/connections | Admin, installation intent | GitHub installation URL and stored callback state |
| GET /integrations/github/callback | Initiating admin session and callback state | Verified connection or pending approval |
| GET W/github/connections/{id}/repositories | Admin or authorized project maintainer | Installed repository list within allowed scope |
| DELETE W/github/connections/{id} | Admin | Disconnect, revoke retained access, pause dependent automation |
| POST /webhooks/github | Verified GitHub delivery | Durable receipt, 202, duplicate handled |
| POST W/servers/enrollments | Admin, server name | Expiring enrollment code shown once |
| GET W/servers | Admin, or filtered assigned servers for project users | Allowed host metadata |
| GET W/servers/{id} | Same scoped access | Connection, capacity, compatibility |
| POST W/servers/{id}/rotate-identity | Admin | Audited rotation operation |
| POST W/servers/{id}/drain | Admin | Stop assigning new operations and report active work |
| DELETE W/servers/{id} | Admin, drained server and confirmation | Revoke identity and retire management record |
| POST W/projects | Admin, name | New project |
| GET W/projects | Member | Only accessible projects |
| GET/PATCH W/projects/{id} | Project read/configure permission | Details or version-checked update |
| POST W/projects/{id}/applications | Maintainer, connection/repo/build inputs | Application configuration |
| GET/PATCH W/applications/{id} | Project read/configure permission | Application details or update |
| POST W/applications/{id}/environments | Maintainer, admin-approved server assignment | Environment record |
| GET/PATCH W/environments/{id} | Environment read/configure permission | Runtime settings or versioned update |
| POST W/applications/{id}/setup-pr | Maintainer, reviewed template version | Operation ID, later PR URL |
| POST W/environments/{id}/validate | Maintainer | Configuration/DNS/registry tests |
| POST W/secrets | Maintainer for project scope, Admin for server/integration scope | Name/purpose/scope metadata and sync operation |
| POST W/secrets/{id}/versions | Same secret-manage permission, new value | New protected version |
| DELETE W/secrets/{id} | Same permission, dependency check | Retire when active releases no longer require it |
| GET W/applications/{id}/builds | Project reader | Verified run status, commit, image digest if available |
| POST W/environments/{id}/deployments | Deployer, successful build, expected version | Deployment and operation IDs |
| GET W/environments/{id}/deployments | Project reader | Release history |
| GET W/deployments/{id} | Project reader | Snapshot, stages, sanitized logs |
| POST W/deployments/{id}/approve | production.approve grant or Admin | Records approval tied to immutable release snapshot |
| POST W/environments/{id}/rollbacks | Deployer, retained deployment ID, expected live deployment | New generation and deployment job |
| POST W/operations/{id}/cancel | Operation permission, current version | Canceled or cancellation requested |
| GET W/operations/{id} | Authorized resource reader | Status, error, safe retry guidance |
| GET W/events | Authenticated member, authorized resource filters | Progress stream with event IDs and revocation checks |

An Admin must approve which servers and domains a project may use. A Maintainer configures resources within those assignments. Workspace administrators can see all hosts, while project users receive only metadata needed for their assigned application.

## 13. File, backup, and agent APIs

| Method and path | Caller and input | Result |
| --- | --- | --- |
| POST W/environments/{id}/file-roots | Admin, approved absolute directory and access policy | Root ID after agent validation |
| GET W/file-roots/{id}/entries | files.read, relative path/cursor | Bounded directory metadata |
| GET W/file-roots/{id}/content | files.read, path/version, preview or download | Authorized bounded preview or download stream |
| POST W/file-roots/{id}/trash | files.delete, path, expected file version, confirmation | Operation and trash item IDs |
| GET W/file-roots/{id}/trash | Authorized file user | Accessible trash metadata |
| POST W/trash/{id}/restore | files.delete, expected destination state | Restore operation or conflict |
| DELETE W/trash/{id} | Admin or explicit purge permission, confirmation | Permanent purge operation |
| POST W/environments/{id}/databases | Admin/Maintainer, engine, connection secret reference | Database resource |
| POST W/backup-destinations | Admin, bucket/prefix, secret reference | Workspace storage destination |
| POST W/databases/{id}/test-connection | Database configure permission | Connectivity and backup capability result |
| PUT W/databases/{id}/backup-policy | Admin/Maintainer, schedule/time zone/retention/destination | Validated policy and next due time |
| POST W/databases/{id}/backups | backups.run | Backup operation ID |
| GET W/databases/{id}/backups | Project reader | Recovery points and verification status |
| POST W/backups/{id}/restore-tests | backups.restore-test, isolated target | Test operation ID |
| POST W/backups/{id}/live-restores | Owner/Admin, recent MFA, target/confirmation | Maintenance recovery operation |
| POST /agent/v1/enroll | One-time token, server public identity and platform facts | Server identity credentials |
| POST /agent/v1/heartbeat | Agent identity, capacity and observed releases | Next contact guidance |
| POST /agent/v1/jobs/claim | Agent identity, supported protocol and capabilities | One assigned job with lease or empty response |
| POST /agent/v1/jobs/{id}/renew | Assigned agent, lease token | Extended lease if current |
| POST /agent/v1/jobs/{id}/events | Assigned agent, lease and monotonic sequence | Persisted progress acknowledgment |
| POST /agent/v1/jobs/{id}/activation | Assigned agent, lease and desired generation | Short-lived activation authorization or conflict |
| POST /agent/v1/jobs/{id}/complete | Assigned agent, lease and observed outcome | Idempotent completion or reconcile instruction |

Agent routes use agent identity authentication. A browser session cannot call them. A server credential cannot access user administration or another server's jobs. Secret delivery is bound to an assigned operation and current identity, and never appears in general progress payloads.

## 14. PostgreSQL schema and relationships

This is a logical schema with column types, relationships, and required constraints. During implementation, convert it to reviewed SQL migrations. Values such as role and state use CHECK constraints or lookup tables.

### 14.1 Read the notation

- Every table below has id UUID primary key and created_at timestamptz unless stated otherwise. A primary key uniquely identifies one row.
- Mutable tables also have updated_at timestamptz and version bigint. Version starts at 1 and increments on updates.
- Required columns are non-null. A question mark after a field means nullable.
- Child records marked workspace-owned include workspace_id UUID referencing workspaces. Use a unique key on (workspace_id, id) and composite foreign keys so a child cannot reference another workspace's parent.
- Relationship IDs are UUID unless a provider type is specified. GitHub IDs are bigint. Timestamps store UTC. Schedule policies separately store the user's IANA time zone.
- Use restrictive deletion for release and backup dependencies. Explicit retirement workflows handle cleanup. Tokens have only hashes in the relational database. Credential values live behind secret-store references.

### 14.2 Users, login, and memberships

| Table | Columns beyond common fields | Relationships and constraints | Plain explanation |
| --- | --- | --- | --- |
| users | email text, email_normalized text, name text, password_hash text, status text, email_verified_at timestamp?, platform_role text | Unique email_normalized. platform_role user/operator. status pending/active/suspended | One row per person |
| auth_tokens | user_id, purpose text, token_hash text, expires_at timestamp, consumed_at timestamp? | Unique token_hash. Purpose verify_email/reset_password | Temporary email actions |
| sessions | user_id, token_hash text, expires_at timestamp, last_seen_at timestamp, revoked_at timestamp?, mfa_verified_at timestamp?, client_label text | Unique token_hash, index active sessions by user | Revocable logged-in sessions |
| mfa_factors | user_id, kind text, secret_ref text, verified_at timestamp?, disabled_at timestamp? | Active confirmed factor linked to a user | Protected MFA configuration |
| mfa_challenges | user_id, challenge_hash text, expires_at timestamp, consumed_at timestamp?, failed_attempts int | Unique challenge hash, bounded attempts | Incomplete login challenge |
| mfa_recovery_codes | user_id, code_hash text, used_at timestamp? | Unique per user/code hash | One-use recovery alternatives |
| workspaces | name text, slug text, status text, settings jsonb, limits jsonb | Unique slug, active/suspended/retiring | One team's area |
| memberships | workspace_id, user_id, role text, status text | Unique workspace_id/user_id. role owner/admin/member | User's role within this team |
| invitations | workspace_id, email_normalized text, proposed_role text, proposed_grants jsonb, token_hash text, inviter_membership_id, expires_at timestamp, accepted_by_user_id?, status text | Unique token_hash. Partial unique pending invite per workspace/email. Validate grants on creation and acceptance | Proposed access awaiting acceptance |
| project_grants | workspace_id, membership_id, project_id, role text, environment_scope text | Unique membership/project. role viewer/deployer/maintainer. scope all/selected | Project role and its environment reach |
| project_grant_environments | workspace_id, project_grant_id, environment_id | Unique grant/environment. Environment must belong to the grant's project. Used only for selected scope | Exact environments this member may access |
| extra_grants | workspace_id, membership_id, environment_id, permission text | Unique membership/environment/permission | Sensitive extra action permission |
| ownership_transfers | workspace_id, from_membership_id, to_membership_id, token_hash text, expires_at timestamp, accepted_at timestamp?, status text | Both memberships belong to workspace. One pending transfer per workspace | Owner succession |

Example. Your users row is connected to My Company's workspaces row through an Owner membership. Ravi has another users row and a Member membership. A project_grants row connects Ravi's membership to Shop with the Deployer role and selected scope. A project_grant_environments row selects staging. This is why Ravi cannot deploy production.

### 14.3 GitHub, servers, applications, and secrets

| Table | Important columns | Relationships and constraints | Plain explanation |
| --- | --- | --- | --- |
| github_connections | workspace_id, installation_id bigint, account_name text, status text, permissions jsonb, last_verified_at timestamp? | Unique installation_id in this platform deployment | Approved GitHub installation |
| integration_states | workspace_id, initiator_user_id, state_hash text, expires_at timestamp, consumed_at timestamp? | Unique state_hash | Connects installation callback to its initiating user |
| repositories | workspace_id, github_connection_id, github_repo_id bigint, full_name text, default_branch text, active bool | Unique github_repo_id within connection | Accessible repository identity |
| servers | workspace_id, name text, status text, os text, architecture text, agent_version text, last_seen_at timestamp?, capacity jsonb | Unique workspace/name | Host inventory and connectivity |
| agent_identities | workspace_id, server_id, public_identity text, credential_fingerprint text, expires_at timestamp, revoked_at timestamp? | Unique credential fingerprint | Rotatable machine identity |
| enrollments | workspace_id, server_id, token_hash text, expires_at timestamp, consumed_at timestamp?, created_by_membership_id | Unique token_hash | One-time pairing permission |
| projects | workspace_id, name text, slug text, status text | Unique workspace/slug | Group of related applications |
| project_servers | workspace_id, project_id, server_id | Unique project/server | Admin-approved host choices |
| applications | workspace_id, project_id, repository_id, name text, dockerfile_path text, build_context text, test_preset text, template_version text | Unique project/name | Build configuration |
| environments | workspace_id, application_id, name text, branch text, server_id, port int, health_path text, image_repository text, approval_required bool, desired_generation bigint, current_deployment_id? | Unique application/name. Valid port. Server assignment must be in project_servers | One running setup |
| environment_domains | workspace_id, environment_id, hostname text, status text | Unique hostname within platform; verify ownership/routing before activation | Domain and certificate state |
| environment_volumes | workspace_id, environment_id, name text, host_volume text, container_path text, read_only bool | Unique environment/container_path, administrator-approved host volume | Persistent storage mappings |
| secret_entries | workspace_id, scope_kind text, project_id?, environment_id?, server_id?, github_connection_id?, name text, purpose text, status text | For workspace scope all optional owner IDs are null. Otherwise CHECK exactly one ID matches scope_kind. Unique purpose/name within scope | A named credential's metadata |
| secret_versions | workspace_id, secret_entry_id, ordinal int, secret_ref text?, sync_status text, github_secret_name text?, expires_at timestamp?, retired_at timestamp? | Unique secret entry/ordinal. secret_ref may clear after GitHub-only sync | Credential version or synchronization record |
| environment_settings | workspace_id, environment_id, key text, value text?, secret_entry_id? | Unique environment/key. CHECK exactly one value or secret reference | Runtime configuration |

Application-to-environment-to-project relationships must be checked consistently. Additional fields such as migration command preset, resource limits, and deployment policy belong in a validated versioned configuration JSON object on environments. JSON flexibility still requires an explicit schema in Go.

### 14.4 Releases, queue, and audit

| Table | Important columns | Relationships and constraints | Plain explanation |
| --- | --- | --- | --- |
| webhook_deliveries | connection_id?, delivery_id text, event_type text, payload_ref text, state text, received_at timestamp | Unique provider/delivery_id. Retain bounded payloads with expiry | Received GitHub message |
| builds | workspace_id, application_id, workflow_id bigint, run_id bigint, attempt int, commit_sha text, branch text, status text, image_digest text?, release_record_ref text? | Unique application/run_id/attempt | Result of one build attempt |
| deployments | workspace_id, environment_id, build_id, generation bigint, snapshot jsonb, requested_by_membership_id?, trigger text, status text, previous_deployment_id?, activated_at timestamp?, observed_digest text? | Unique environment/generation. Immutable snapshot after approval | One attempt to make a release live |
| deployment_approvals | workspace_id, deployment_id, approver_membership_id, snapshot_hash text, approved_at timestamp | Unique deployment/approver | Approval for exact image and settings |
| jobs | workspace_id, server_id?, deployment_id?, resource_type text, resource_id, operation_type text, payload jsonb, status text, due_at timestamp, attempt int, lease_hash text?, lease_expires_at timestamp?, idempotency_key text, cancellation_requested_at timestamp? | Unique workspace/idempotency_key. Resource authorization resolved by operation type | Durable work item |
| job_events | workspace_id, job_id, sequence bigint, stage text, message text, occurred_at timestamp | Unique job/sequence, append only | Progress timeline |
| agent_observations | workspace_id, server_id, environment_id, generation bigint, container_id text?, active_digest text?, proxy_target text?, observed_at timestamp | Latest observation per server/environment plus retained events | What the server actually runs |
| api_idempotency | workspace_id, actor_id, route text, key text, request_hash text, response_ref text, expires_at timestamp | Unique actor/workspace/route/key | Repeated click returns same operation |
| audit_events | workspace_id?, actor_type text, actor_id?, action text, target_type text, target_id?, outcome text, request_id text, safe_details jsonb | Append only. Workspace nullable for global administration | Accountability history |
| outbox_messages | workspace_id?, kind text, destination_ref text, payload_ref text, status text, attempts int, next_attempt_at timestamp, dedupe_key text | Unique dedupe key | Reliable email and notification delivery |

The polymorphic resource_id on jobs and audit entries identifies different entity types. Go must validate the matching entity and workspace in a transaction. For deployments and other frequently constrained operations, keep explicit foreign keys as shown. Queue JSON contains references and validated settings, with secret values excluded.

### 14.5 Files, databases, and backups

| Table | Important columns | Relationships and constraints | Plain explanation |
| --- | --- | --- | --- |
| file_roots | workspace_id, environment_id, server_id, name text, absolute_path text, policy jsonb, status text | Unique server/path; same environment server assignment | Approved directory |
| file_operations | workspace_id, root_id, job_id, relative_path text, expected_version text, action text, trash_location text?, expires_at timestamp?, status text | Canonical root-bound paths, checked again by agent | File action and recovery metadata |
| database_resources | workspace_id, environment_id, engine text, engine_version text, connection_secret_id, database_name text, status text | Secret and environment from same workspace | Database to protect |
| backup_destinations | workspace_id, name text, endpoint text, bucket text, prefix text, credential_secret_id, retention_policy jsonb | Validated destination and scoped credential | Off-server storage |
| backup_policies | workspace_id, database_id, destination_id, schedule text, timezone text, retention_days int, method text, enabled bool, next_run_at timestamp | One active policy per database initially, positive retention | When and how to back up |
| backup_runs | workspace_id, database_id, policy_id?, destination_id, job_id, scheduled_for timestamp?, status text, recovery_point_at timestamp?, object_key text?, object_version text?, bytes bigint?, checksum text?, engine_metadata jsonb | Unique policy/scheduled_for for scheduled runs | A potential recovery copy |
| restore_runs | workspace_id, backup_id, job_id, mode text, target_ref text, confirmed_by_membership_id?, status text, validation jsonb, started_at timestamp?, finished_at timestamp? | mode test/live; distinct target for tests | Recovery attempt and proof |

### 14.6 Relationship overview

```mermaid
erDiagram
    USERS ||--o{ MEMBERSHIPS : belongs
    WORKSPACES ||--o{ MEMBERSHIPS : contains
    MEMBERSHIPS ||--o{ PROJECT_GRANTS : receives
    PROJECTS ||--o{ PROJECT_GRANTS : grants
    WORKSPACES ||--o{ PROJECTS : owns
    PROJECTS ||--o{ APPLICATIONS : groups
    APPLICATIONS ||--o{ ENVIRONMENTS : runs
    SERVERS ||--o{ ENVIRONMENTS : hosts
    APPLICATIONS ||--o{ BUILDS : produces
    ENVIRONMENTS ||--o{ DEPLOYMENTS : records
    BUILDS ||--o{ DEPLOYMENTS : supplies
    ENVIRONMENTS ||--o{ DATABASE_RESOURCES : uses
    DATABASE_RESOURCES ||--o{ BACKUP_RUNS : protects
    BACKUP_RUNS ||--o{ RESTORE_RUNS : verifies
```

### 14.7 Indexes and database rules

Index active membership by user/workspace, project grants by member/project, jobs by status/server/due_at, deployments by environment/created_at, audit by workspace/time, backups by database/time, and token hashes uniquely. Foreign key columns used for joins need indexes.

Store an environment's current_deployment_id only if that deployment belongs to that environment. Enforce with a composite relation. Composite workspace keys enforce same-workspace parents throughout. Prevent negative sizes, attempts, and generations. Apply role and state constraints in SQL.

Do not implement last-Owner protection as an unlocked count followed by an update. Lock the workspace row, check active Owners, perform the change, and commit. Use the same transaction boundary for transfer, removal, suspension, and owner promotion.

## 15. Transactions, retries, and permission changes

| Operation | What commits together | What happens on retry |
| --- | --- | --- |
| Signup | Pending user, verification token, email outbox | Existing identity handled without duplicate user or disclosure |
| Workspace creation | Workspace and Owner membership | Idempotency result returns existing workspace |
| Invite acceptance | Token consumed, membership, grants, audit | Same accepted user receives existing membership |
| Secret synchronization | New version metadata and sync job | Re-send same version to GitHub; report uncertainty until reconciled |
| Deployment creation | Generation, immutable snapshot, job, audit | Same request returns same deployment |
| Job claim | Status, lease, attempt | Atomic claim prevents two simultaneous owners |
| Job completion | Outcome, resource state, audit/event | Repeat completion returns stored result |
| Backup completion | Verified remote metadata, completed status, event | Recover existing object key and reconcile before another upload |
| Access revocation | Membership/grants change and audit | New requests immediately use new access |

Use PostgreSQL row locks and atomic claims for the job queue. A lease is renewed during long work. Expired leases move to reconciliation before another execution where host state may already have changed. The agent's journal records job ID, generation, step, container identifiers, and observed results.

Automatic deployments use an explicitly enabled environment policy as their service authority. User-requested operations are reauthorized when claimed. A pending automatic deployment pauses if its integration, environment, server assignment, or workspace is disabled.

External APIs and PostgreSQL cannot share one transaction. The outbox and operation records bridge this gap. For example, a GitHub secret may update before the worker loses connectivity. Retrying the same intended value converges, and UI status remains syncing until the result is known.

## 16. Operating, protecting, and scaling the platform

### 16.1 Credentials and trust boundaries

Use established libraries for password hashing, MFA, TLS, webhook verification, and credential encryption. Choose a maintained secret manager and keep its recovery keys outside the platform database. Back up both the metadata and the recoverable secret material using separate access controls.

The agent can control Docker and therefore has powerful host access. Protect its private identity, support revocation, limit operations to approved typed jobs, and keep the Docker socket unavailable to deployed applications. Project permission changes must be validated at the backend and at agent operation boundaries.

Build untrusted pull requests in isolated hosted runners with minimal credentials. Protect release workflow changes and restrict package publishing to the intended workflow. Application repositories execute code during builds, so repository write access is a meaningful trust boundary.

Validate external destination configuration and permitted network ranges. Registry locations, backup endpoints, webhook callbacks, and health targets must be tied to known resources. This prevents an ordinary project user from asking a privileged backend to make arbitrary network requests.

### 16.2 Logs, monitoring, and recovery

Record job IDs and request IDs across API, worker, and agent logs. Redact credentials before storing or streaming. Bound log output so a noisy app cannot fill storage. Show last heartbeat, queue delay, stage duration, active generation, failed backup age, and certificate expiry.

Propose agent heartbeat every 15 seconds and offline status after 60 seconds without contact. Use longer agent job requests and renew leases during work. Distinguish an unreachable agent from an unhealthy application.

Management downtime prevents new assignments while active applications continue serving. Persist server proxy configuration across reboot. On reconnect, reconcile host state before issuing new deployments. This corrects the local demo's in-memory state and its behavior of stopping candidates when its backend becomes unavailable.

Back up platform PostgreSQL and secret-store recovery material to off-server storage. Rehearse rebuilding management infrastructure, reconnecting agents, and identifying the actual live release. Test application-host loss separately by provisioning a replacement, pulling the retained image, restoring persistent data, and switching DNS/routing as required.

### 16.3 Starting capacity and growth

Planning example, to be measured during staging: 10 workspaces, 50 servers, and 200 applications. At a 15-second heartbeat interval, 50 servers generate about 3.3 heartbeats per second. At 100 builds per day and 5 minutes per build, GitHub consumes about 500 build minutes per day. Registry, runner, and storage costs depend on the account plans.

Keep API and worker separately deployable from the same repository. Add API replicas when measured request load or availability requires them. Increase worker count when the oldest runnable job consistently waits over your agreed target, initially proposed as 30 seconds. Database leases preserve ownership across workers.

Large file downloads should stream with bounded buffers. Store bulky build logs and backup objects in object storage, retaining metadata in PostgreSQL. For a 2 GB daily backup retained for 14 days, budget at least 28 GB before growth, versions, restore copies, and physical recovery chains.

Multi-server application availability is a later deployment strategy requiring routing, storage, and migration coordination. It should be driven by a requirement to survive one application's host failure, then verified with a host-loss drill.

## 17. Implementation order and acceptance checks

| Phase | What becomes usable | What must pass |
| --- | --- | --- |
| 1. Identity and teams | Signup, verification, login, MFA, workspace, invitations, admin access | Invite accepts once, wrong email fails, revoked member loses access, last Owner cannot be removed |
| 2. Durable Go backend and agent | PostgreSQL records, enrollment, host inventory, leases, event stream | Agent reconnects after backend restart and reports the actual running release without stopping a healthy app |
| 3. GitHub setup | Install App, select repository, enter build secret, create workflow PR | Credential appears as usable in a trusted workflow without its value appearing in logs; revoked integration is reported |
| 4. Complete deployment | Verified build, image pull, health, route switch, rollback, production approval option | Merge deploys correct digest, reversed build order cannot activate a stale generation, broken candidate preserves previous route |
| 5. Runtime administration | Member grants, server assignments, secret rotation, file roots and trash | Cross-workspace IDs fail, unauthorized paths fail, stale delete version fails, trashed test file restores |
| 6. Data recovery | Scheduled off-server backups, restore tests, live recovery workflow | Fresh database recovers a known record, failed upload alerts, production restore requires the defined authorization |
| 7. Your visual design and launch | Implement supplied screen design, accessibility, onboarding and operating documentation | A new administrator completes setup without editing YAML manually, keyboard/mobile flows work, disaster recovery is rehearsed |

Develop screen behavior during each phase using the eventual approved design as it becomes available. Your full visual design does not need to wait until the final phase. The final phase checks consistency across the complete journey.

The real end-to-end acceptance story is:

1. You create a verified account and My Company workspace.
2. You connect a selected repository and a staging server through the dashboard.
3. You configure Shop, secrets, domain, health check, and backup destination.
4. You merge the generated setup PR and see the expected commit become live.
5. You invite Ravi with Deployer access to staging. He sees his project and can perform only the assigned actions.
6. You deploy a broken commit and confirm the previous website still works.
7. You change a file through the approved file manager and recover it from trash.
8. You restore a scheduled backup to a fresh database and validate the application data.
9. You restart the backend and agent and confirm the displayed release agrees with the actual host.

## 18. Decisions to confirm and source references

These proposals make the architecture concrete while your preferences are still open:

| Open choice | Proposed default | What changes if you choose differently |
| --- | --- | --- |
| Public signup or invitation only | Configurable, invitation only for your first private installation | Public service needs account-abuse controls and onboarding limits |
| Team ownership | Workspaces with Owner/Admin/Member and project grants | Single-account product could simplify membership |
| Production approval | Configurable per environment | Fully automatic production skips human approval while retaining build and health gates |
| Login | Email/password plus admin MFA | Existing identity provider can supply login while retaining local membership checks |
| First application/server support | Existing Dockerfile, Linux Docker host | Additional hosts/runtimes need their own tested agent operations |
| Database engine | PostgreSQL first | Each engine needs a verified backup and restore implementation |
| Live recovery targets | Choose per database before production | Lower data loss may require continuous recovery and greater storage |
| Design | Your design is forthcoming | Component layout and styling follow your provided design |

The document describes a production design, with proposed rules clearly identified. The current working demo demonstrates local deployment and health checks. Its in-memory state, shared sample image, local process launch, and limited access controls must be replaced by the durable and authenticated flows defined here before production use.

Official references used for external behavior are linked beside the relevant sections. They cover GitHub secret updates and image authentication, webhook validation, identity and session handling, authorization, and PostgreSQL recovery. Implementation should pin supported versions and verify the selected GitHub plan's repository and environment features during setup.
