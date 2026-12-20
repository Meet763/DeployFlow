# DeployFlow testing guide

This guide covers one demo application from local setup to a real Linux deployment. It separates checks that work in this repository today from checks that require your GitHub App, registry, and server. Record the date, commit SHA, result, and any failure for each step. Never use production credentials or data for this exercise.

## 1. Local platform smoke test

Follow the [root README](README.md#start-locally) to start PostgreSQL, apply migrations, and run the API and React dashboard. Then check:

| Action | Expected result |
| --- | --- |
| Open `/overview`, sign up, and sign in | Session survives refresh. |
| Create a workspace | You become its Owner and land on Projects. |
| Create a project | A staging environment appears; the URL becomes `/projects/<project-id>`. |
| Select staging | The URL becomes `/projects/<project-id>/environments/<environment-id>`. |
| Refresh, use Back, then Forward | The selected project and environment follow the URL. |
| Open Servers, Operations, and Members | Each opens its own route without scrolling to another module. |

Run the automated checks from their own directories:

```sh
cd backend
go test ./...
```

```sh
cd web
npm ci
npm run build
npm run test:phase6
npm run test:phase7
```

The browser scripts currently use fixed Windows paths for Chrome and PostgreSQL 18. Change those paths for another machine. Their build and agent reports are fixtures; a pass does not prove a live GitHub or Docker deployment.

## 2. Prepare one demo application repository

Copy the contents of the ignored [demo-test-app](demo-test-app/README.md) directory into a **separate GitHub repository** such as `YOUR_ACCOUNT/deployflow-demo-app`. The sample listens on port `8080`, returns HTTP 200 from `/health`, and includes its Dockerfile and release workflow. Keep the GHCR package public for the first test; private access adds registry credentials.

The sample workflow is named `.github/workflows/deployflow-release.yml`. It runs on a push to `main`, requests `id-token: write`, publishes `ghcr.io/YOUR_ACCOUNT/deployflow-demo-app` by digest, and submits the OIDC token, run identity, commit SHA, repository, and digest to the [build endpoint](backend/README.md#build-verification-and-deployments). Set the three repository variables described in the sample README before pushing the deployment commit.

## 3. Connect the project and server

1. In DeployFlow, create a workspace and a project named `Demo App`. Select the staging environment. Note the workspace, project, and environment IDs from the API or route.
2. In the project panel, connect `YOUR_ACCOUNT/deployflow-demo-app` and select the workflow branch. For a private repository, configure the [GitHub App](GITHUB_APP_DEVELOPMENT.md) first.
3. On a disposable Linux host with Docker, create a server in DeployFlow. Copy the one-use enrollment code. Build, install, and enroll the [outbound agent](backend/README.md#server-enrollment-and-linux-agent) against the HTTPS API. Confirm the Servers page shows **online**. An offline server cannot deploy.
4. In the staging environment, select that server. Set container port `8080`, choose an unused loopback traffic port such as `18080`, and set health path `/health`. Save the target.

## 4. Publish, deploy, and verify

1. Push a small change to the selected branch in the demo repository. Wait for the trusted workflow to publish a digest and submit the build. The API must mark the build **verified** before the release appears in the dashboard.
2. Select that verified release and request deployment. Watch the recorded stages: queued, agent accepted, health check, traffic switch, and live. Do not count the deployment as complete until the dashboard records **succeeded** and shows the release as live.
3. On the Linux host, request `http://127.0.0.1:18080/health` and the application endpoint through the configured reverse proxy. Confirm the response corresponds to the expected commit SHA.
4. Push another commit and deploy its verified release. Test rollback to the previous healthy release, confirming the old commit is live again.
5. Test a bad health path or intentionally unhealthy candidate in staging. It should fail without changing the recorded live release or traffic route. Restore the working target after the test.

## 5. Test operations and permissions

1. Register one disposable file root and map its alias in the protected agent environment file. Browse a harmless text file, preview it, confirm trash, then restore it. Check that a changed file version and `../` path are denied.
2. Register a disposable PostgreSQL database target and a protected backup storage mount. Run a backup. Observe the completed job, object key, size, checksum, and recovery point. Run an isolated restore test and validate a known row in the fresh database. A failed backup must not replace an earlier recovery point.
3. Add a second account as a Member. Confirm it can read allowed workspace state but cannot enroll servers, trash files, run backups, or deploy. Confirm an account outside the workspace cannot read its project or jobs.

## Evidence to record

| Check | Result | Evidence or blocker |
| --- | --- | --- |
| Local migrations and Go tests | Pending | |
| Frontend build and browser tests | Pending | |
| Project and environment deep links | Pending | |
| Live GitHub build verification | Pending external setup | |
| Agent enrollment and heartbeat | Pending external Linux host | |
| Healthy deployment and rollback | Pending external Docker host | |
| Failed candidate preserves live release | Pending external Docker host | |
| Backup and isolated restore of known row | Pending external storage/database | |

The current local implementation has passed the repository's automated Go and browser checks, but live GitHub, registry, Docker, and production backup storage still require external verification. See [current limits](README.md#current-limits) before using real workloads.
