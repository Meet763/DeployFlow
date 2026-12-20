# CI/CD dashboard proof of concept

**Decision: use Go for the backend and the Linux server agent.** Build two executables from one repository. The first serves the dashboard, handles GitHub events, and schedules jobs. The second runs on the application server and carries out approved operations. Use PostgreSQL to track work, GitHub Actions to build images, and GitHub Container Registry (GHCR) to store them.

**The demonstration:** In the dashboard, connect a repository and a staging server, choose a branch, and save a build credential. Merge a change that updates the application's version page. The staging URL should show the new version and the dashboard should identify the same commit and image digest. Then demonstrate recovery from a broken release, delete a disposable upload through the file browser, and restore a database backup into a fresh database.

## 1. Why Go fits this project

| Option | When I would choose it | Cost for this POC |
| --- | --- | --- |
| **Go backend and Go agent** | Starting fresh and expecting to install the agent on multiple Linux servers. Go builds an executable, Docker publishes a Go SDK, and both programs can share job types and validation. | You maintain two independently deployed programs and produce an agent build for each supported OS and CPU architecture. Start with one Linux architecture. |
| **TypeScript backend and Go agent** | You already ship Node.js applications comfortably or have a dashboard codebase you can reuse. This was the split suggested in the product plan. | Two backend toolchains and a contract that must stay compatible across languages. Familiarity can outweigh that cost. |

The reason to choose Go is the agent you have to install and maintain. Builds run on GitHub, so changing the dashboard language is unlikely to materially shorten a deployment. Use React with TypeScript for the dashboard and Vite to build its static files. The Go backend serves those files and a same-origin JSON API under `/api`. React displays pipeline setup, release status, server files, and backup history. The browser sends credential inputs over HTTPS and clears them after submission. GitHub tokens and agent credentials remain server-side. Use the Docker Go SDK for container operations and SQL migrations for PostgreSQL. The deployed application can use any language its Dockerfile supports. [Go executable builds](https://go.dev/doc/tutorial/compile-install) · [Docker Engine SDKs](https://docs.docker.com/reference/api/engine/sdk/)

## 2. System boundaries

Assume one owner, one private GitHub repository with a working Dockerfile and tests, one stateless web process with a readiness endpoint, one staging Linux host with Docker, and one small PostgreSQL application database. The platform API needs a stable HTTPS address reachable by GitHub. Run it separately from the deployment target so a failed app deployment does not take down the dashboard. The staging host needs outbound HTTPS and enough memory to run the old and new app briefly together.

```mermaid
flowchart LR
    Owner[React dashboard in browser] -->|HTTPS| API[Go dashboard and worker]
    API --> Meta[(Platform PostgreSQL)]
    API -->|Setup PR and build secrets| Repo[GitHub repository]
    Repo -->|Push on selected branch| CI[GitHub Actions]
    CI -->|Publish image| Registry[GHCR]
    CI -->|Completion event via GitHub| API
    subgraph Host[Staging server]
        Agent[Go agent]
        Proxy[Reverse proxy]
        App[Application container]
        Data[(Application PostgreSQL)]
        Files[Project uploads]
        Proxy --> App
        App --> Data
        App --> Files
    end
    Agent -->|Claim jobs and report via HTTPS| API
    Agent -->|Pull image by digest| Registry
    Agent -->|Start and inspect| App
    Agent -->|Activate healthy release| Proxy
    Agent -->|Scoped file operations| Files
    Agent -->|Dump or test restore| Data
    Agent -->|Upload and retrieve backup| Bucket[Off-server object storage]
```

The management database stores configuration, release history, and job state. The application database contains the app's records. GitHub holds the checkout during builds. The staging host holds a local image, containers, the agent, and persistent data. Interpreted application files needed at runtime will be inside the image. The host needs neither a Git checkout nor a Git polling script.

## 3. Setup from the dashboard

| Screen | What you provide | What the platform does |
| --- | --- | --- |
| Repository | Install the GitHub App for a selected repository. Choose its actual deployment branch, such as `main` or `master`. | Record the installation and repository IDs. Open a setup PR containing a generated workflow. Request contents, workflows, and pull request write permissions for setup, and Actions read access for run results. |
| Server | Run a one-time enrollment command on the staging host. Supply a private GHCR pull credential. | Exchange a single-use expiring code for a revocable, server-specific identity. Test connectivity, CPU compatibility, usable disk, and an actual private image pull once the first image exists. |
| Pipeline | Select Dockerfile, build context, test preset, server, domain, port, and readiness path. | Preview the generated workflow. Use read-only PR tests. Enable the publishing job for pushes to the selected branch. If merge-only deployment is required, verify a branch rule requiring PRs and restricting bypasses. [GitHub branch protection](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches) |
| Credentials | Enter a name, value, and purpose. Choose build, application runtime, or backup. | For a build secret, use the repository public key and a standard library implementing GitHub's documented encryption procedure. Write it through the secrets API with repository Secrets write access. Store only its name and sync status locally. Keep runtime and backup credentials in a secret store and deliver them only to their intended consumer. [GitHub repository secrets](https://docs.github.com/en/rest/actions/secrets#create-or-update-a-repository-secret) |

The release workflow can publish its repository's package using the job's temporary `GITHUB_TOKEN` with package write permission. The server independently needs access to pull a private image. For GHCR, use a dedicated account with package access and a classic token scoped to `read:packages`. Provide a test and rotation action. The wizard can configure an authorized credential after the owner supplies it. [GitHub Container Registry authentication](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)

## 4. From merge to running container

1. **Build.** The generated workflow checks out the merged commit, tests it, builds and smoke-tests the image for the target architecture, then publishes it to GHCR. It saves a small release record containing repository ID, commit, run ID, run attempt, image name, and the published image digest. The digest identifies the exact image even if a tag moves.
2. **Authorize.** GitHub sends a workflow completion event. The API verifies the signature on the raw body, persists the delivery ID, and acknowledges receipt. The worker checks the run in GitHub and reads the release record from that attempt. Require the configured installation, repository, workflow, branch, push event, successful result, and approved image path. Missing or inconsistent evidence leaves the release blocked. [GitHub webhook validation](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries) · [Actions artifacts API](https://docs.github.com/en/rest/actions/artifacts)
3. **Deploy.** The agent claims a leased job over outbound HTTPS and pulls the approved digest. It starts a candidate on an internal port with the project's runtime configuration. The existing container continues to serve through the reverse proxy.
4. **Activate.** Under a per-environment deployment lock, confirm this is still the desired release and the candidate passes readiness. Switch the proxy, then check the public route and version response. Record the observed live digest. If the check fails, restore the old route and show the failed check in the dashboard.
5. **Recover.** Keep the previous healthy digest and configuration. An owner can select that release and redeploy it without rebuilding. If the agent restarts mid-switch, inspect the actual proxy route and container labels before resuming. Use a schema-compatible sample app for the POC. An image rollback cannot reverse a destructive migration.

## 5. Server files and backups

**Files.** Start with one project uploads directory on a dedicated mount. Give the file operation a filesystem identity restricted to that mount. Expose list, preview for permitted text files, move-to-trash, and restore. The API maps a project and folder ID to a server-configured root. The agent must enforce containment during the operation itself, including symlinks, and reject directories for the first delete feature. Show the relative path and confirm the selected file version before moving it. Record who acted and when. Keep Docker's socket, OS configuration, credentials, and live database storage outside the browser's accessible roots.

**Backups.** Use a manually triggered job and a scheduled job that call the same implementation. For the small test database, run a compatible PostgreSQL custom-format dump, upload it to encrypted off-server storage, verify integrity, and record object location, time, size, and checksum. Restore only to a separate disposable database with its own credentials, then read a known application record. Show the last successful upload and last verified restore separately. Record the restore duration. Choose the real retention period and recovery targets after measuring a representative database. A single database dump needs separate provisions for roles and extensions on a fresh host. [PostgreSQL dump scope](https://www.postgresql.org/docs/current/app-pgdump.html)

## 6. Backend contracts and state

| Contract | Caller and inputs | Result and failure behavior |
| --- | --- | --- |
| Create project and save named secret | Authenticated owner, authorized repo and server IDs, branch, purpose, secret value over TLS | Return project ID or secret sync status. Never echo the secret. If GitHub denies access, show the missing permission and allow retry. |
| Receive GitHub webhook | GitHub, signature, delivery ID, raw event | Invalid signature is rejected. A repeated valid delivery returns success with no duplicate job. |
| Claim job and report result | Enrolled agent, server identity, job ID, lease token, step, observed result | Claim only assigned jobs. Reject expired leases and stale progress. Retrying a completed step returns its known result. |
| List files or trash a file | Owner, project, permitted root, relative path, expected file version for deletion | Return entries or an audited operation ID. Refuse paths outside the root and files changed since preview. |
| Back up, test restore, or roll back release | Owner or scheduler, resource ID and target | Return a job ID. Enforce one active operation of each conflicting type. Reject a restore destination that resolves to the live database. |

Use four groups of PostgreSQL records:

- **Configuration:** project, GitHub installation, server, environment, secret references, approved folders, and backup policy. Map each resource to its owner. Each server receives jobs only for its own identity.
- **Releases:** build, commit, digest, desired release generation, and observed live release. Record rollback as a new desired generation. Enforce uniqueness on repository, workflow run, and attempt.
- **Operations:** webhook deliveries, durable jobs with lease expiry, backup runs, restore results, and file audit events. Create the release and its job in one transaction. Index pending jobs by server and due time. Deduplicate scheduled backups by policy and scheduled time.
- **Diagnostics:** last heartbeat, last successful deploy, recent stage failures, backup age, and last restore duration. Link to the GitHub build log. Keep logs and audit events free of credential values.

Serialize deployments per environment. If two merges finish building out of order, compare the candidate with the selected branch head before authorizing activation and reject superseded generations. If a webhook is missed, the management worker reconciles recent GitHub runs. If the host is offline, leave the deployment pending and show the last heartbeat. If the dashboard is offline, the existing proxy and container keep serving. Back up management state and secret recovery material independently of the application database.

## 7. Build order and pass criteria

| Milestone | Deliverable | Demonstration that passes |
| --- | --- | --- |
| 1. Pull and run | Go API, paired Go agent, PostgreSQL job table, staging app and proxy | Deploy a known private image by digest. The version endpoint and Docker inspection match the recorded release. The target has no repository checkout. |
| 2. Merge to deploy | GitHub App setup, generated workflow, branch selection, credential screen, verified webhook | Enter a disposable build credential in the dashboard and verify the trusted workflow can use it without logging the value. A feature push leaves staging unchanged. A merge makes the expected commit live. |
| 3. Fail and recover | Readiness gate, serialized releases, rollback and reconnect | Fail one build and one readiness check. The previous URL stays healthy. Repeat a delivery and restart the agent during activation. Verify one live route and agreement between the server and dashboard. |
| 4. Operate files | Folder browser, scoped deletion, trash restore, audit history | List a test upload, trash it, and recover it. An out-of-scope path is denied and its contents remain untouched. |
| 5. Recover data | Scheduled backup, off-server object, isolated restore and status | Add a known row, let a scheduled backup finish, then recover that row into a fresh database. A simulated upload failure must leave the prior copy available and the dashboard must show the failure. |

**First build target:** deliver milestone 1 before expanding the dashboard. It proves the part specific to your product: a server you enrolled can receive an authorized job, run exactly the requested image, and report what is actually live. Once all five milestones pass, you have evidence for the full workflow on staging. Multi-server rollouts, additional database engines, and production migration can then be sized from measured deployment time, disk usage, and restore time.
