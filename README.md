# DeployFlow

DeployFlow is a self-hosted deployment dashboard for applications running on Linux servers. It connects a GitHub repository to a workspace, verifies published container releases, and asks an outbound server agent to deploy or roll back an approved image. The dashboard also provides server status, scoped file operations, PostgreSQL backups, and isolated restore tests.

The local application is implemented and tested. A real deployment needs a trusted build workflow, container registry access, and a Linux Docker host. Private repositories also need your own GitHub App; database backups need protected storage. See [Current limits](#current-limits) before connecting production systems.

## What is in this repository

| Path | Purpose |
| --- | --- |
| [`backend/`](backend/) | Go API, migrations, background reconcilers, and Linux agent |
| [`web/`](web/) | React and TypeScript dashboard built with Vite |
| [`backend/deploy/`](backend/deploy/) | Agent systemd unit and environment example |
| [`design/FIGMA_HANDOFF.md`](design/FIGMA_HANDOFF.md) | UI design handoff |
| [`backend/README.md`](backend/README.md) | Detailed API, agent, deployment, and operations guide |
| [`TESTING.md`](TESTING.md) | One-demo-app test plan, expected results, and evidence checklist |
| [`PROJECT_CONTEXT.md`](PROJECT_CONTEXT.md) | Implementation status and links to design documents |

```mermaid
flowchart LR
  Browser[Browser] --> Web[React dashboard]
  Web --> API[Go API and workers]
  API --> PG[(PostgreSQL)]
  API <--> GitHub[GitHub App and GHCR]
  Agent[Outbound Linux agent] --> API
  Agent --> Docker[Docker host]
  Agent --> Backups[Backup storage]
```

## Prerequisites

- **Go 1.24 or newer** for the API and agent.
- **Node.js 20.19 or newer within the Node 20 line, or 22.12+**, and npm for the dashboard.
- **PostgreSQL** for application state. The included browser scripts were written for local PostgreSQL 18.
- **Git** to clone the repository.

Docker and a Linux agent are **not required** to create an account and explore the local dashboard. They are required for an actual container deployment. A GitHub App is required for private repository access. PostgreSQL client tools (`pg_dump` and `pg_restore`) are required on an agent that performs backups and restore tests.

## Start locally

Run commands from the repository root. Keep the API and web app in separate terminals.

### 1. Create a database and configure the API

Create a PostgreSQL database named `deployflow` using a role that can run the included migrations. For example, with `psql` installed and a local `postgres` role:

```sh
psql -h 127.0.0.1 -U postgres -d postgres -c "CREATE DATABASE deployflow;"
```

Copy the example environment file. Use `Copy-Item backend/.env.example backend/.env` in PowerShell in place of `cp`.

```sh
cp backend/.env.example backend/.env
```

Edit `backend/.env` and set `DATABASE_URL` to your actual PostgreSQL user, password, host, port, and database. Keep `WEB_ORIGIN=http://localhost:5173` for the default local web URL. The API reads this file when started from `backend`; process environment variables take precedence. The `.env` file is ignored by Git. Do not commit credentials or private keys.

### 2. Apply migrations and start the API

```sh
cd backend
go run ./cmd/migrate
go run ./cmd/api
```

The API listens at `http://127.0.0.1:8080` by default. `http://127.0.0.1:8080/api/v1/health` should return a ready response. The API process also starts the build reconciler and backup scheduler; there is no separate worker command.

Run `go run ./cmd/migrate` again after pulling a version with new numbered migrations. The runner checks migration checksums. Do not edit a migration that has already been applied.

### 3. Start the dashboard

In a second terminal:

```sh
cd web
npm ci
npm run dev
```

Open **http://localhost:5173**. Vite forwards `/api` requests to `http://127.0.0.1:8080`. Create an account, sign in, and create a workspace. If Vite chooses a different port, change `WEB_ORIGIN` in `backend/.env` to that exact browser origin and restart the API.

The sidebar opens separate client routes: `/overview`, `/projects`, `/servers`, `/operations`, `/members`, and `/platform`. Selecting a project opens `/projects/<project-id>`; selecting its environment opens `/projects/<project-id>/environments/<environment-id>`. These routes support direct refresh and browser Back/Forward; the API serves the same frontend bundle for those paths when `WEB_DIST_DIR` is configured. Follow the [demo testing guide](TESTING.md) for the complete setup sequence.

The first login uses direct account activation; email delivery and verification are deferred in the current implementation.

### Explore the local dashboard

Create a workspace, then a project and its staging environment. Owners and Admins can add existing accounts as members, register servers, and configure resources. The Servers panel shows a one-use enrollment code, but a server will remain offline until an agent enrolls and sends a heartbeat. Build and deployment controls need verified releases and an online agent.

Platform administration is granted separately from workspace ownership. After creating the intended operator account, run this from `backend` to grant it access:

```sh
go run ./cmd/bootstrap-operator -email operator@example.com
```

The operator panel can inspect platform health and suspend or reactivate accounts and workspaces. Use a dedicated operator account and protect the database credentials used for bootstrap.

## Set up a real deployment

1. **Connect GitHub.** Public repository lookup works without an App. Private repositories need the GitHub App variables in [`backend/.env.example`](backend/.env.example) and a reachable HTTPS callback and webhook. Follow the [GitHub App setup](GITHUB_APP_DEVELOPMENT.md). The API expects the trusted workflow at `.github/workflows/deployflow-release.yml` in the application repository and an OIDC audience of `deployflow:project:PROJECT_ID`. This repository does not currently include a ready-to-copy workflow file; the [build contract](backend/README.md#build-verification-and-deployments) describes what it must submit.
2. **Enroll a Linux server.** Create a server in the dashboard and copy its one-use enrollment code. Build `backend/cmd/agent` on a Linux host, enroll it against your reachable HTTPS API, and install the [systemd service](backend/deploy/deployflow-agent.service). Follow the [agent commands](backend/README.md#server-enrollment-and-linux-agent). The agent connects outbound; the host needs Docker access for deployment jobs.
3. **Configure a target.** Select a project and environment, choose the enrolled server, container port, loopback traffic port, and health path. The agent pulls the approved image digest, tests a candidate, and switches traffic only after a healthy result. Connect a reverse proxy on the server to the loopback traffic port if the application must be public.
4. **Configure operations.** Register file root and PostgreSQL database aliases in the dashboard. Map each alias to an approved host path or database URL in a protected agent environment file based on [`deployflow-agent.env.example`](backend/deploy/deployflow-agent.env.example). Set `DEPLOYFLOW_BACKUP_ROOT` to protected storage. See [operational setup and restore tests](backend/README.md#operational-features-and-production-bundle).

Secrets belong in restricted host configuration, not in repository files, browser storage, or dashboard credential references. A credential reference records a name and agent key; revoking it does not revoke the underlying secret at its issuer.

## Build for a single-origin deployment

Build the web bundle and point the API at it:

```sh
cd web
npm ci
npm run build
```

Set `WEB_DIST_DIR` to the **absolute path** of `web/dist`, set `WEB_ORIGIN` to the public HTTPS origin, and start the API from `backend`. The API serves the built frontend and `/api/v1` on the same origin. Put the API behind your TLS reverse proxy; `API_ADDR` controls its bind address. The [backend guide](backend/README.md#operational-features-and-production-bundle) covers the agent service, backup mount, and environment variables.

## Verify changes

```sh
cd backend
go test ./...
```

```sh
cd web
npm run build
```

The browser scripts are `npm run test:phase2`, `test:phase3`, `test:phase4`, `test:phase6`, and `test:phase7`. They create disposable PostgreSQL databases and currently use fixed Windows paths for `psql` and Chrome. Adjust those paths before running on another machine. The browser deployment flows use controlled fixtures or simulated agent reports; the agent Go tests cover a real local PostgreSQL backup and isolated restore when PostgreSQL tools are available. Go integration tests may skip database cases if `DATABASE_URL` is not configured.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| API says `DATABASE_URL is required` or health is unavailable | Start from `backend`, confirm `backend/.env`, database credentials, and PostgreSQL availability. |
| Browser mutation fails after changing the web port | Set `WEB_ORIGIN` to the exact browser origin and restart the API. |
| Dashboard cannot reach the API | Start the API first; check the `/api/v1/health` URL and `API_PROXY_TARGET` if using a nondefault API address. |
| Agent stays offline or a job stays queued | Check server enrollment, agent state permissions, outbound API access, systemd status, and the server heartbeat. |
| An operation reports `configuration_missing` | Match the registered workspace ID and alias to the `DEPLOYFLOW_*` values on the assigned agent, then restart it. |
| Backup or restore test fails | Check storage mount permissions, `pg_dump`/`pg_restore`, database URLs and privileges, archive integrity, and the validation query. |

More detail is in the [backend troubleshooting guide](backend/README.md#troubleshooting).

## Current limits

The local checks cover the application, migrations, authorization boundaries, browser workflows, and an isolated PostgreSQL restore test. A live GitHub App installation, private registry pull, Linux Docker deployment, and production backup storage have **not** been verified in this workspace. The local Docker daemon was unavailable during the last integrated check.

Backup and trash retention values are stored, but automatic purging is not implemented. Production storage encryption and off-host retention must be configured separately. Fine-grained project grants, MFA, alert transport, and email delivery from the broader architecture are also pending. Review the [security plan](DEPLOYMENT_DESK_SECURITY.md) before using real production workloads.

## Contributing and license

Contributions are welcome through issues and pull requests. For code changes, run the relevant Go tests and frontend build, add a new numbered migration for schema changes, and keep credentials out of commits. The [implementation plan](DEPLOYFLOW_IMPLEMENTATION_PLAN.md) and [project context](PROJECT_CONTEXT.md) explain the current design and remaining work.

Before publishing, review the file list for secrets and generated data, choose a license, add a `LICENSE` file, and create the Git repository and remote if they do not already exist. The root `.gitignore` excludes local `.env` files, key files, caches, browser test images, and task records. **A license has not been selected yet.**
