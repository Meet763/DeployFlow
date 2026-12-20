# 6. Follow one release to Linux

Start this lesson when the repository selection survives a refresh and your agent's **Last seen** time keeps advancing. The question now is “Can I prove the Linux machine is running the exact version I pushed?”

| New word | Meaning for the demo |
| --- | --- |
| GitHub Actions workflow | A file listing steps that GitHub runs when you push code |
| Image | The packaged application and the files it needs to start |
| GHCR | GitHub Container Registry, where the workflow publishes the image |
| Digest | The exact identity of the published image content |
| Container | A running instance of an image on Linux |
| Verified release | An image and commit the API has checked and made available for deployment |
| Health path | A URL path the agent requests to see whether the candidate responds successfully |

## Prepare a real test

**API.** The workflow runs on a GitHub machine. Give it a public HTTPS base URL that reaches the **same** DeployFlow API and database you used for this project. The SSH loopback address from lesson 3 works only on the Linux host. From outside the API machine, open `https://YOUR_API_HOST/api/v1/health` and check `ready`.

If you use your own domain and reverse proxy, point the DNS name at that proxy. For example, on a host running Caddy and the API together, a Caddy site block can forward requests to `127.0.0.1:8080`. Substitute your real domain and ensure it is reachable for HTTPS. To use that address for the browser too, build `web/dist`, set `WEB_DIST_DIR` to its absolute path and `WEB_ORIGIN` to the public HTTPS origin, restart the API, and sign in using that origin. [DeployFlow single-origin setup](../README.md#build-for-a-single-origin-deployment) · [Caddy HTTPS reverse proxy example](https://caddyserver.com/docs/quick-starts/reverse-proxy)

```caddyfile
deployflow.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

**Linux.** The supplied demo workflow builds a `linux/amd64` image. Use an `x86_64` Docker host for this demo as written. The ARM64 agent build in lesson 3 can still test a heartbeat on an ARM machine.

Install and start Docker Engine for the host's distribution. In Bash, check access **as the agent user**. For a dedicated lab host using Docker's standard group-based access, the commands below grant that account Docker access and make systemd pick up the membership. Membership grants root-level control of this host. [Docker Engine installation and Linux permissions](https://docs.docker.com/engine/install/linux-postinstall/)

```bash
sudo usermod -aG docker deployflow-agent
sudo systemctl restart deployflow-agent
sudo -u deployflow-agent docker info
```

Look for a `Server` section in `docker info`. If it reports permission denied or cannot connect, fix Docker access before queuing a deployment.

## Put the demo files in the application repo

The local [demo application](../demo-test-app/README.md) is present in this workspace and is ignored by the platform's Git configuration. A fresh clone of DeployFlow may lack that directory. The files below belong at the **root of your separate demo repo**.

| File | What to look at |
| --- | --- |
| [app.py](../demo-test-app/app.py) | `do_GET` answers `/` and `/health` with JSON including `revision`. |
| [Dockerfile](../demo-test-app/Dockerfile) | Defines the image and passes the build's commit ID to the running app. |
| [.dockerignore](../demo-test-app/.dockerignore) | Lists files Docker should leave out of the build input. |
| [deployflow-release.yml](../demo-test-app/.github/workflows/deployflow-release.yml) | On push to `main`, builds an image, publishes it, then runs the submission script. |
| [submit_build.py](../demo-test-app/.github/scripts/submit_build.py) | Gets short-lived proof of the GitHub job's identity and submits the commit and image digest to the API. |

**Windows PowerShell.** This example uses the new public repo with a README from lesson 5. Start in a parent directory outside the platform checkout. Replace `YOUR_ACCOUNT`. If you already cloned the app repo, use its directory and skip cloning.

```powershell
Set-Location $HOME
git clone https://github.com/YOUR_ACCOUNT/deployflow-demo-app.git
Set-Location .\deployflow-demo-app
$demoSource = 'D:\mt projects\demo-test-app'
Copy-Item "$demoSource\app.py","$demoSource\Dockerfile","$demoSource\.dockerignore" -Destination .
Copy-Item "$demoSource\.github" -Destination . -Recurse
git status --short --untracked-files=all
git branch --show-current
```

Look for the workflow **and** its helper script under `.github`. Use branch `main` to match the supplied workflow and the saved project connection.

## Give the workflow its destination

In the **demo GitHub repository**, open **Settings → Secrets and variables → Actions → Variables**. Add these three repository variables before pushing.

| Name | Example or where to find it |
| --- | --- |
| `DEPLOYFLOW_API_URL` | Your reachable HTTPS base URL, with no `/api/v1` suffix |
| `DEPLOYFLOW_PROJECT_ID` | The numeric project ID in the dashboard path `/projects/<id>` |
| `DEPLOYFLOW_WORKSPACE_ID` | In the signed-in browser's Network panel, open the response for `GET /api/v1/workspaces`. Match your workspace name to its numeric `id`. |

For the first full release, follow the sample repo's setup and connect using your GitHub App installation from lesson 5. Choose the same repo and branch. For the first container pull, use a **public GHCR package**. Package visibility is configured separately from repository visibility. If the first push creates a private package, make the demo package public in its package settings and push a fresh commit to repeat the test. Private packages need registry read credentials for both API and agent as described in the backend guide. [Package visibility](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility) · [Build and registry settings](../backend/README.md#build-verification-and-deployments)

**Windows PowerShell, in the separate app repo.**

```powershell
git add -- app.py Dockerfile .dockerignore .github
git commit -m "Publish the DeployFlow learning app"
git push origin main
git rev-parse HEAD
```

Write down the final full SHA. GitHub may ask you to sign in when you push. Open the repository's **Actions** tab, select **DeployFlow release**, and read the build and submission steps. The workflow requests identity proof from GitHub for this project and sends it with the image digest. An accepted submission means the API received the evidence. The API also checks the image and the completed GitHub run before the release is available. [Submission handler](../backend/internal/deployments/handler.go) · [Verification code](../backend/internal/deployments/verify.go) · [Background check](../backend/internal/deployments/reconcile.go)

## Choose the target and prove what is live

1. In DeployFlow open **Hello Demo → staging**. Under **Deployment target** choose the online lab server.
2. Set **Container port** to `8080`, the port the Python app listens on inside its container. Set **Traffic port** to an unused host port such as `18080`. Set **Health path** to `/health`. Click **Save target**.
3. Wait for your SHA to appear under **Verified release**. Select it and click **Deploy release**. Open its deployment history entry. The stages shown are **Queued → Agent accepted → Checking candidate health → Switching traffic → Live**.
4. On **Linux**, request the app through the agent's traffic port:

```bash
curl -fsS http://127.0.0.1:18080/health
```

Expected shape:

```json
{"name":"DeployFlow demo","status":"ok","revision":"<your full Git commit SHA>"}
```

Compare `revision` with the `git rev-parse HEAD` value you recorded. An exact match proves which code answered the request. This port is bound on the Linux host's loopback interface. Opening the same loopback URL on Windows contacts Windows.

| Last success you saw | Next place to look if progress stops |
| --- | --- |
| Push succeeded, no workflow run | Check the destination repo, `main`, and the workflow location under `.github/workflows`. |
| Image published, submission failed | Read the workflow's submit step. Check API reachability, IDs, and read access to the GHCR package. |
| Submission accepted, no verified release | Inspect the completed run and connected repo/branch. The verifier checks the run ID, attempt, commit, workflow path, repository, event, and successful conclusion. |
| Release available, deploy disabled | Check Owner/Admin access, a saved target, a selected release, an online agent, and whether another job is active. |
| Job failed on Linux | Read the deployment event and service journal. Check Docker access, image architecture, container port, health path, and whether the host traffic port is free. |

**One more proof when you are ready.** Push a second identifiable commit and deploy it. Verify its SHA at `/health`, then select **Roll back to previous release**, confirm, and check that the first SHA returns. The dashboard state and the app's own reply should agree. [Deployment UI](../web/src/DeploymentPanel.tsx) · [Agent image, health, and traffic code](../backend/cmd/agent/deploy.go)

## Keep a short lab record

| Check | Record your actual result |
| --- | --- |
| Tiny server heard tiny agent | Terminal A line and Terminal B reply |
| Real API reached database | Health URL and `ready` value |
| Real Linux agent reached API | Server name and two different **Last seen** times |
| Project remembered repo | Owner/repository and branch after refresh |
| A release ran on Linux | Commit SHA, returned `revision`, and deployment result |

These entries tell you which connection to revisit when a later change breaks something. For backups, restore tests, and workspace permissions after this exercise, continue with the [project testing guide](../TESTING.md).
