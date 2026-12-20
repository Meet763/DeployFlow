# 5. Connect a repository and prove the setting was saved

The project needs an answer to “Which app's code should I follow?” Use a public practice repository first. For this test you need a signed-in DeployFlow owner or admin, a project, and a repository with at least one commit and branch. You can finish it while the Linux machine is off.

## Make a small repository

In your GitHub account create a **public** repository named `deployflow-demo-app`. Add a README during creation so it has an initial commit. Note its owner and its actual branch name, for example `main`. If you already have a disposable public repo, you can use that instead.

| Git word | Meaning in this lab |
| --- | --- |
| Owner/repository | The account name and the repository name together, e.g. `alice/deployflow-demo-app` |
| Branch | A named line of work, e.g. `main`. You choose one for this project. |
| Commit and SHA | One saved revision and the ID Git uses to identify it |
| Push | Upload local commits to the GitHub repository |

## Connect it in the browser

1. Open **Projects**, select **Hello Demo**, and find **GitHub repository**.
2. Under **Repository access**, select **Public repository**.
3. Enter `YOUR_ACCOUNT/deployflow-demo-app` in **Owner/repository**. Enter the name without the `https://github.com/` prefix.
4. Click **Find repositories**. Select your repo, then click **Load branches**.
5. Choose your branch under **Deployment branch**. Click **Connect repository**.
6. Refresh the project page. Look for the same full name, branch, visibility, and `Access: active`. Record what you see.

**Why three buttons?** Finding the repo looks it up. Loading branches checks which branch names actually exist. Connecting saves your selection. You can see the difference by opening your browser's developer tools, choosing **Network**, and filtering on `github` while doing the exercise.

| Browser function | What crosses the network | Who answers |
| --- | --- | --- |
| `lookup` | `GET /api/v1/github/public-repository?full_name=...` | `PublicLookup` asks the GitHub provider for the repo. |
| `loadBranches` | `GET …/projects/{project}/github/branches?full_name=...&installation_id=0` | `Branches` returns branch names. Zero selects public access in this UI. |
| `connect` | `PUT …/projects/{project}/github` with the name, branch, and installation ID | `SelectRepository` validates the selection and stores the connection. |
| Opening the project again | `GET …/projects/{project}/github` | `GetConnection` returns the saved selection. |

Here `…` means `/api/v1/workspaces/{workspace}`. Read [the four browser calls](../web/src/GitHubConnection.tsx), [the Go handlers](../backend/internal/github/handler.go), and [the database code](../backend/internal/github/repository/postgres.go).

## When the repository is private

A **GitHub App** is a named integration that the repository owner can grant permission to. The GitHub App gives the **DeployFlow API** access to selected repositories. The Linux agent still uses its own server credential. These are separate setups.

1. Use the project's [GitHub App setup guide](../GITHUB_APP_DEVELOPMENT.md) to register the App. It lists the permissions, callback and webhook addresses, private key location, and exact `GITHUB_*` variables. A **callback** returns the installing user to DeployFlow. A **webhook** lets GitHub send installation changes to the API.
2. Configure the reachable HTTPS addresses and the API's environment, then restart the API. Use the matching browser origin and an active signed-in session for installation.
3. In the project click **Install or update GitHub App**. Choose your GitHub account and grant access to the practice repo.
4. Return to the project. Select the active account installation in **Repository access**, click **Find repositories**, then load branches and connect as before.

| Symptom | A useful check |
| --- | --- |
| Repo lookup fails | Open the repo URL in a signed-out browser for the public exercise. Check the spelling, visibility and API machine's network access. |
| No branches | Make the first commit on GitHub, confirm the branch exists, and reload branches. |
| Installed account is visible, private repo is missing | Check the App installation's selected repositories and whether it is active. |
| You can see the project but have no connect button | Use the workspace Owner or Admin account for this exercise. |

**First connection test complete.** You should now be able to point to a **server name and changing Last seen time** in Servers, and a **repository and branch that survive refresh** in Projects. Only the next lesson needs a published image. [Follow one release to Linux](06-first-release.md)
