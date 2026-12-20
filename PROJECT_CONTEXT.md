# Project context

Read this file first in a new conversation. This workspace contains several related ideas and a locally implemented DeployFlow application. Follow links only for the topic being discussed. Check the actual files and tests before claiming a feature exists.

## Workspace map

| Area | State | Read next |
| --- | --- | --- |
| DeployFlow deployment platform | Go API, PostgreSQL migrations, React dashboard, and Go agent have local implementation and verification through Phases 7–8. External production checks remain. | [Start here](README.md), [implementation plan](DEPLOYFLOW_IMPLEMENTATION_PLAN.md), [backend setup](backend/README.md) |
| Deployment proof of concept | Design for a first staging flow: GitHub Actions builds, GHCR stores images, a Go agent deploys by digest, and backups can be restore-tested. This is a design document, not the running POC. | [POC architecture](ci-cd-poc-architecture.md) |
| Earlier deployment exploration | Explains the original script-free CI/CD and backup dashboard idea. Some technology suggestions predate the approved Go decision; use the full architecture for current direction. | [Platform plan](ci-cd-platform-plan.md) |
| Deployment UI design | Figma handoff and saved Figma identifiers. The old Figma scripts were removed; these files are design artifacts, not the production frontend. | [Figma handoff](design/FIGMA_HANDOFF.md) |
| Deployment implementation guide | Original file structure and agent design. The working API, frontend, and agent now live in backend and web. Read the implementation plan for current scope. | [Code structure and agent guide](DEPLOYMENT_DESK_CODE_STRUCTURE.md), [backend](backend/README.md), [web](web/src/main.tsx) |
| Deployment security plan | Proposed production controls, API rate limits, incident response, and verification gates. | [Security plan](DEPLOYMENT_DESK_SECURITY.md) |
| GitHub integration setup | Development setup for private repository access through a GitHub App, selected repositories, permissions, webhook configuration, and environment variables. | [GitHub App development setup](GITHUB_APP_DEVELOPMENT.md) |
| Secure company AI assistant | Separate product blueprint. Confirmed goal: one-company, role-aware, read-only AI search and answers with contextual protection for sensitive information. RAG, stack, roles, and release details remain proposed. | [AI blueprint](KNOWLEDGEVAULT_AI_BLUEPRINT.md) |
| Visitor location module | Separate proposal for approximate page-view locations using IP geolocation. No implementation is present here. | [Visitor location plan](visitor-location-plan.md) |

## Deployment platform at a glance

The intended user connects a GitHub repository and Linux server, configures an application and deployment branch, then follows builds and releases. GitHub Actions can publish an image to GHCR; the Go API verifies the run, digest, and source revision, then the agent deploys the approved digest. Build verification, deployment processing, rollback, file operations, PostgreSQL backup and isolated restore-test, administration, and the dashboard are implemented locally.

The DeployFlow backend and web application run locally. The [root README](README.md) now covers prerequisites, PostgreSQL setup, migrations, API and web startup, agent and GitHub setup, tests, troubleshooting, and publication preparation. The separate deployment demo was removed. See [backend setup](backend/README.md) for detailed API and agent instructions.

## DeployFlow implementation status

| Area | Implemented and checked locally | External or future work |
| --- | --- | --- |
| Accounts and workspaces | Direct signup and login, sessions, workspace membership, projects, environments, and persisted dashboard data. Phase 2 has isolated PostgreSQL and browser coverage. | Email delivery remains deferred by the user. |
| GitHub repositories | Public lookup, private repository setup through a GitHub App, branch selection, access restrictions, signed webhooks, and connection UI. Phase 3 fixture, database, and browser tests passed. | Live installation and webhook delivery need App credentials and reachable HTTPS URLs. |
| Servers and agent | One-use enrollment, hashed server credentials, rotation, revocation, heartbeat, offline state, capability reporting, command polling, server UI, and a Go agent. Migration 006 is applied to the configured local database. Phase 4 database, protocol, browser, and build checks passed. The Linux binary started in WSL. | Real systemd and Docker host behavior is unverified. |
| Deployment processing and UI | Migrations 007–009 are applied. Signed build submissions, independent run/image checks, releases, idempotent jobs, leases, audit, Docker agent execution, traffic switching, rollback, and restart reconciliation pass local fixture and PostgreSQL tests. The environment UI shows live/candidate releases, progress, safe events, history, retry, and confirmed rollback. Sidebar modules and selected projects/environments have direct routes with refresh and Back/Forward support. The Projects screen explains the setup order. Phase 6 browser coverage includes project and environment deep-link refresh. | Real GitHub/GHCR and Docker host checks remain. |
| Operations and delivery | Migrations 010–011 are applied locally. Scoped file roots, bounded text preview, versioned trash/restore, PostgreSQL targets, scheduled and manual backups, isolated restore tests, durable typed jobs, settings, credential references, audits, and platform operator administration pass local Go and disposable browser checks. The API can serve the built frontend. | Production backup storage and retention/encryption, live GitHub/GHCR, and Linux Docker host checks need external configuration. Automatic trash/backup purging, fine-grained project grants, MFA, and alert transport from the wider architecture remain future work. |
| Open source preparation | Root README, startup guide, troubleshooting, contribution notes, and expanded `.gitignore` are in place. The GitHub App setup guide now matches the implemented callback and webhook routes. Documentation links, migrations, Go tests, and the frontend build passed in the latest check. | This workspace has no `.git` repository or remote and no `LICENSE` file. Select a license, review files for secrets, and create the Git repository before publication. A ready-to-copy trusted release workflow is also not included. |

The product name is **DeployFlow** in the active UI, code identifiers, agent service, environment examples, and documentation. Existing local database configuration and data were preserved during the rename; historical task records keep their original wording. For current local evidence, read the [Phase 7–8 verification record](.codex/tasks/20261220-phase78-a91f/VERIFICATION.md) and [rename verification](.codex/tasks/20261220-deployflow-1e66ee/VERIFICATION.md). Inspect current code and rerun relevant checks before relying on saved results. Exact remote Figma comparison remains unverified.

## Working rules and maintenance

The approved scope and completion criteria are in [DEPLOYFLOW_IMPLEMENTATION_PLAN.md](DEPLOYFLOW_IMPLEMENTATION_PLAN.md). Local Phases 1–8 have been implemented and checked; the external and future items above remain. Continue to use the direct-activation and local-Figma-handoff decisions.

- Follow [AGENTS.md](AGENTS.md) and [.codex/workflow.md](.codex/workflow.md) for every project request. The workflow requires a brief explanation of a change and its verification before editing, plus clear approval for the current plan.
- For requirements and scope, use [.agents/skills/senior-business-analyst/SKILL.md](.agents/skills/senior-business-analyst/SKILL.md). For architecture and technical trade-offs, use [.agents/skills/senior-system-design-engineer/SKILL.md](.agents/skills/senior-system-design-engineer/SKILL.md).
- Check the current conversation for the active project and decisions made after these documents. A new account cannot recover unrecorded conversation decisions from this file.
- Update this index when a project changes state, a decision is approved, or a new implementation replaces a proposal. Keep detailed design in its source document and this file short.
