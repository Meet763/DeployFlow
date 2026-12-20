# Plan for a script-free CI/CD and database backup dashboard

**Yes, this is possible.** You push to a feature branch and merge into `master`. GitHub Actions tests the merged code, builds a Docker image, and publishes it. Your server downloads that exact image, starts a container, and sends traffic to it once it passes a health check. You can close your laptop after the merge. A dashboard shows which commit is live and when the database was last successfully restored in a test.

Today, your server holds a copy of the repository and runs a script that checks for changes. The proposed setup moves the build to GitHub and removes the repository checkout, Git credentials, and pull script from the application server. The image still contains whatever files the application needs to run. For example, a Python application usually includes its Python files. Database files, uploads, and secrets live outside the image.

## 1. Choose the first project

Start with **one repository, one Linux server with Docker, one web application, and one database**. This plan uses a private GitHub Container Registry (GHCR) image and a small PostgreSQL database as examples. Your actual stack, database engine, server capacity, and recovery requirements are open decisions. The branch picker should detect the repository default and let you choose `master` or `main`.

There are two sensible routes, depending on what you want to own.

| Goal | First step | What you would maintain |
| --- | --- | --- |
| Automate your own server soon | Pilot Coolify on a test server. Select a prebuilt Docker image as the application source, set up an Actions build, and configure a scheduled off-server backup for a supported database. | An existing deployment product plus a small workflow template. Its GitHub Actions integration still needs initial configuration. [Coolify GitHub Actions guide](https://coolify.io/docs/applications/sources/github/actions) · [Database backups](https://coolify.io/docs/databases/backups) |
| Build software that provides this experience for each new project | Build a wizard that generates the workflow, connects a server once, and records releases and restore tests. | The dashboard, GitHub integration, server agent, backup scheduler, and their updates. Reuse GitHub for builds and GHCR for image storage. |

**Recommendation for your product:** Build the second route around one staging application first. The milestone is a real merge that deploys successfully while the staging server has no repository checkout. Add the backup and recovery flow before using the product for production.

## 2. What you do in the dashboard

| Screen | Your action | What the product does |
| --- | --- | --- |
| Connect GitHub | Install the platform's GitHub App and select the repositories it may access. | Lists those repositories and branches. Shows any organization approval still needed. |
| Connect server | Run a one-time installer with a short-lived pairing code on your Linux host. | Registers one server identity and tests Docker, available disk, CPU architecture, and outbound access. Reuse the connection for later projects. |
| Configure application | Choose the branch, domain, container port, readiness endpoint, and existing Dockerfile or supported preset. Set runtime secrets once. | Previews the generated configuration and opens a setup pull request. Use a first preset such as Node.js with a lockfile and standard build, test, and start scripts. Explain any missing inputs before enabling deployments. |
| Connect database | Select the engine, enter the connection and backup destination, and choose schedule, time zone, and retention. | Tests access from the server that will perform the backup, runs the first backup, and offers a restore test. |
| Enable deployment | Review the setup pull request and the staging release. Select the production target when ready. | Keeps each environment's credentials and deployment history separate. Shows build, image, running commit, health, and rollback action. |

The first project may need a Dockerfile, a health endpoint, DNS pointing at the server, or documented start commands. The wizard can generate files for supported stacks and show the changes for review. For a custom build, accept an existing working Dockerfile. Keep the form focused on the project settings the software cannot infer.

## 3. What happens after a merge

| Step | Where | Behavior |
| --- | --- | --- |
| 1. Push a feature | GitHub | Pull request checks run with read access. The live application keeps serving the previous release. |
| 2. Merge to the deployment branch | GitHub Actions | A branch-filtered push starts a release build for the exact merged commit. Configure a branch rule requiring pull requests and passing checks, with bypasses restricted. A branch push trigger also matches direct pushes, so the wizard must show whether merge-only enforcement is active and supported by the repository plan. [Workflow syntax](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax) · [Protected branches](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches) |
| 3. Test and publish | Hosted build runner | Run tests, build for the server's CPU architecture, and smoke-test the image. On success, publish to GHCR and save the published digest, the immutable identifier for that image. Upload a small release record containing the repository ID, commit, run ID, attempt, image name, and digest. [Docker build and digest outputs](https://docs.docker.com/learn/content/build-a-trusted-delivery-pipeline/) |
| 4. Authorize the release | Dashboard backend | Receive GitHub's signed workflow completion event. Verify the delivery and look up the run through GitHub. Require the configured repository, release workflow, push event, target branch, successful conclusion, and matching release record from that run and attempt. Accept only the configured image repository. [GitHub webhook validation](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries) · [Workflow run events](https://docs.github.com/en/webhooks/webhook-events-and-payloads#workflow_run) · [Actions artifacts API](https://docs.github.com/en/rest/actions/artifacts) |
| 5. Deploy | Server agent | Receive the job on an outbound HTTPS connection. Pull the image by digest. Start the candidate on a private port with the environment's runtime configuration. Probe readiness with a timeout. Keep background workers and scheduled tasks single-instance during the switch. |
| 6. Switch traffic | Server agent and reverse proxy | Once ready, switch the existing domain to the candidate, check it through the proxy, then drain the previous container. If either check fails, keep or restore the previous route and capture the failure. Record the live digest after checking the actual route. |

**Example:** You merge a change to an orders page. The dashboard links the merge commit to its build and image. If the new container cannot connect to the database, readiness fails, the old orders page stays live, and the dashboard shows the failed check. A successful retry uses the recorded digest. You can trace what ran even if someone later moves an image tag.

## 4. What to build and where it runs

| Component | Responsibility | Suggested implementation |
| --- | --- | --- |
| Dashboard and API | Project setup, GitHub integration, access control, configuration, release history, backup status | One TypeScript application with a web UI and backend on a management host with HTTPS. GitHub needs to reach its webhook endpoint. |
| Job worker and scheduler | Validate run results, queue deployments, calculate due backups, retry temporary failures, and notify the owner | A worker from the same codebase with a PostgreSQL job table. Run the management database independently of application containers and back it up. |
| Build and registry | Check out code, test, build, and store versioned images | GitHub-hosted Actions runners and GHCR. Pin approved action versions by commit. Use a multi-stage Dockerfile and exclude Git history, local secrets, and build caches from the build context. [Docker build guidance](https://docs.docker.com/build/building/best-practices/) |
| Production host | Run the app, route HTTPS, retain persistent data, and execute assigned jobs | A small Go agent supervised by the OS, a reverse proxy, and Docker. The agent initiates the management connection. The app only needs its runtime network, storage, and secrets. |
| Backup destination | Preserve recovery copies after a server or disk failure | An encrypted off-server object storage bucket with its own access policy and retention rules. Keep recovery access and key recovery instructions available if the production host is lost. |

The agent is a trusted host administrator. Limit its interface to typed operations such as deploy an approved digest, check health, create a backup, and restore to a designated test database. Keep the Docker socket private and unavailable to application containers. Use a per-server revocable identity and log actor, server, project, operation, and result. [Docker Engine security](https://docs.docker.com/engine/security/)

## 5. Credentials you still need, and who supplies them

| Connection | One-time setup | Normal operation |
| --- | --- | --- |
| Dashboard to GitHub | The platform operator registers a GitHub App with a webhook secret and private key. Each repository owner approves installation. To open setup PRs that add workflows, request repository contents, workflows, and pull request write access, plus Actions read access for build results. Show these permissions before installation. | The backend obtains short-lived installation tokens. Put generated files on a setup branch and submit them for review. Show a specific setup error if organization policy blocks Actions, package publishing, or installation. [GitHub App tokens](https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app) · [Repository contents permissions](https://docs.github.com/en/rest/repos/contents#create-or-update-file-contents) |
| Build to private registry | Enable Actions and package publishing for the repository. | GitHub supplies the job's temporary token. Give the publishing job `contents: read` and `packages: write`. Production SSH keys, database passwords, and backup credentials stay outside GitHub. [GitHub package publishing](https://docs.github.com/en/packages/managing-github-packages-using-github-actions-workflows/publishing-and-installing-a-package-with-github-actions) |
| Server to private GHCR image | Guide the administrator through authorizing a dedicated account with access to the package and a classic token scoped to `read:packages`. Provide a test-pull button and any organization SSO instructions. | The agent uses a protected credential store. Track expiry, alert before rotation, and test the replacement before retiring the old token. Public GHCR images can be pulled anonymously. [GHCR authentication](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry) |
| Application to database and other services | Enter environment-specific values in the dashboard over HTTPS, or select existing secret references. | Use a secret manager or encrypted storage with a separately held key. Deliver values only to the assigned runtime. Mask them in the UI and redact logs. |
| Backup worker to database and storage | Grant a dedicated backup identity sufficient read access and bucket-prefix upload access. Use a separate recovery identity for restore tests. | Test each permission using the real destination. Apply retention from the storage service and restrict the app host's ability to erase backup history. |

The wizard can remember connections, generate configuration, test permissions, and explain exactly which permission is missing. The first grant of access still belongs to the GitHub, server, database, or storage administrator.

## 6. Database backups and recovery

1. **Set recovery targets.** Ask how much recent data can be lost and how long the app can be down. For a small pilot, propose one dump nightly at 02:00 in the owner's chosen time zone, 14 days of retention, and a monthly restore drill. A successful daily dump can still lose roughly a day's writes. A missed backup extends that window. Set a restore-time target after timing the first drill.
2. **Capture a consistent backup.** For a small PostgreSQL pilot, use a compatible PostgreSQL client and a custom-format dump for each selected database. Record engine version and required extensions. Maintain a separate recovery procedure for roles, ownership, tablespaces, and any uploaded files. For a managed database, check the provider's native backup and recovery capabilities first. Larger production databases or minute-level recovery targets call for physical backups with continuous WAL archiving or managed point-in-time recovery. [PostgreSQL dump documentation](https://www.postgresql.org/docs/current/app-pgdump.html) · [Continuous archiving](https://www.postgresql.org/docs/current/continuous-archiving.html)
3. **Copy it off the host.** Use encrypted transport and encrypted storage. Record the object version or key, backup timestamp, bytes, checksum, and completion status. Verify the remote object's integrity before marking the upload successful or deleting a temporary local copy. Keep the last usable copy through failed uploads.
4. **Prove recovery.** Download the selected backup, verify its checksum, and restore into an isolated empty database with the required roles and extensions. Run an application read-only smoke test against a known record. Disable background jobs and outbound notifications in the test environment. Record elapsed time and show **Last uploaded** and **Last restore verified** separately.
5. **Handle a real incident.** The owner selects a recovery point, sees its age and the destination, and confirms a maintenance window. Pause writes, preserve the current state when possible, restore to a fresh target, validate, switch the application connection, and verify reads and writes before reopening traffic. Keep the previous target available until recovery is accepted.

Use an independent backup schedule so backups still run on days without merges. Alert on failure, overdue backups, stale restore tests, low disk, and expired storage access. Give a missed schedule one catch-up job when the agent reconnects. If you use MySQL or another engine, select and test its native backup and restore procedure before enabling that engine in the wizard.

## 7. Minimum backend contracts and failure rules

| Interface | Inputs and access | Durable result |
| --- | --- | --- |
| Create project | Signed-in owner selects installation, repository ID, branch, environment, server, image path, and build preset. Verify ownership of all selections. | Project ID and configuration status. Enabling automation requires a successful connection test. |
| Receive GitHub event | Signed delivery ID and raw payload | Store once and acknowledge promptly. Process asynchronously. If a webhook is missed, reconcile recent runs through GitHub's API from the management service. |
| Claim job and report progress | Enrolled server identity, job ID, lease, and progress | Only the assigned server can claim the job. Persist steps, heartbeat, and observed live digest. Reconcile with actual containers and proxy state after restart. |
| Request rollback | Authorized owner, environment, previous successful release, expected current release | Serialize with deployments and record a new deployment of the retained digest. Reject a stale selection if the active release changed. |
| Schedule backup or test restore | Owner, database reference, destination, time zone, retention, or selected backup ID | Save policy and job ID. Reject a test restore destination that resolves to the live database. |

Store projects, environments, servers, builds, releases, deployment jobs, backup policies, backup runs, restore tests, and audit events. Store secret references in these records. Keep a unique key per GitHub delivery, per environment/build attempt, and per backup policy/scheduled instant. Index pending jobs by server and due time, and release history by environment and creation time.

- **Two merges finish out of order.** Serialize releases per environment. Before activation, compare the candidate commit with the current target branch head. Supersede stale jobs and retry if GitHub is unavailable. A failed newest build leaves the last healthy release serving. An explicit rollback records a new desired release and invalidates older queued jobs.
- **An agent disconnects during deployment.** The current app keeps serving. On reconnect, inspect the route and containers before retrying. A lost acknowledgment must never start a second switch or rerun a database migration blindly.
- **A migration changes the schema.** Support an explicit migration step for apps that need one. Hold a deployment lock, use the application's migration history, and block activation on failure. Use backward-compatible schema changes while the previous image is eligible for rollback. Destructive changes require a separate recovery plan. Rolling back an image does not undo database writes.
- **A host is too small for two containers.** Check available memory and disk before staging the candidate. Postpone the release or select an explicit maintenance-window deployment. Protect live and rollback image digests during cleanup.
- **The management host fails.** Keep serving the live route locally. Recover the dashboard database, keys, and server inventory from independent backups. Reconcile releases and overdue jobs before re-enabling scheduling.

## 8. Delivery sequence and acceptance checks

| Phase | Build or configure | Exit check |
| --- | --- | --- |
| 1. Prove the image | Inventory the current app's build, start command, port, uploads, database, runtime secrets, CPU architecture, and background jobs. Package it and build in GitHub. | A clean staging host runs the private image by digest and serves a representative request with no Git checkout. |
| 2. Automate one merge | Add the branch-filtered workflow, release record, GitHub event receiver, and one enrolled staging agent. | A feature push leaves staging unchanged. A merge deploys the expected digest once. A failed build leaves the live digest unchanged. |
| 3. Make setup repeatable | Add the wizard, generated setup PR, credential checks, progress screen, and build-log links. | Connect a second test repository through the UI without writing workflow YAML, copying server secrets into GitHub, or reinstalling the agent. |
| 4. Make deployment recoverable | Add readiness checks, proxy switching, release history, rollback, restart recovery, and alerts. | A broken image keeps the old app reachable. Replaying a delivery and restarting the agent during a switch produce one known live release. |
| 5. Prove database recovery | Add scheduling, off-server storage, retention, isolated restore testing, and notifications. | A known record is recovered from off-server storage on a fresh target. A simulated upload failure alerts the owner and preserves the prior backup. |
| 6. Move the existing app | Rehearse cutover and rollback in staging, then follow the production checklist below. | A real merge updates production. The old polling job stays disabled. A server restart brings the app back with its data and expected digest. |

Keep the first release single-owner and single-server per environment. Add another database engine after a full restore drill on that engine. Add multi-server rollout when an application's availability requires surviving the loss of one host. Track build minutes, registry storage, host capacity for overlapping releases, backup storage, and restore transfer costs. For example, 14 daily dumps averaging 2 GB require about 28 GB before extra versions, growth, and test restores.

## 9. Migrate your current server

1. Record what the existing pull script actually does, including migrations, permissions, worker restarts, and scheduled tasks. Locate everything under the checkout that must survive deployment, especially `.env`, uploaded files, and SQLite files if present.
2. Move persistent files into dedicated volumes or external storage and runtime credentials into the chosen secret store. Rehearse with copies in staging. Take an off-server backup and complete a restore test before production cutover.
3. Configure production initially with automatic activation paused. Pre-pull the candidate image. Check the app on a private port with safe dependencies or disabled background work. Record the old service, proxy route, and the steps to switch back.
4. At cutover, disable the old polling job, coordinate any write pause or migration, activate the image, and switch the route. Test a real request, database access, upload persistence, and exactly one active worker or scheduler. If a check fails, use the rehearsed rollback procedure.
5. Observe a subsequent merge, a scheduled backup, and a controlled restart. After the agreed rollback window, retire the old checkout and revoke its Git credentials once you have verified that no volumes, uploads, secrets, cron jobs, or recovery procedures depend on that path.

**First practical step:** Pick one low-risk repository and write down its start command, port, readiness check, database engine, and persistent directories. Use those five inputs to ship the staging image in phase 1. They become the first fields in your setup wizard.
