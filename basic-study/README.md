# Learn DeployFlow from the first connection

**Start with one question. Can a program on one machine tell a program on another machine “I am here”?** When that works, you already understand the most important part of the agent. You can learn it on your laptop before you have a Linux server, a GitHub account, or a running website.

## What runs where?

| Name in this project | What it means | Where it lives |
| --- | --- | --- |
| Dashboard | The page where you give an app a name, connect its repository, and see its server | Your browser |
| API | A program that listens for requests and sends replies. It checks who is asking and saves the result | The machine running `backend/cmd/api` |
| PostgreSQL | The database where the API remembers accounts, project settings, and when it last heard from each agent | The database host, which can be your laptop |
| Linux server | The computer where you want the demo app to run. Clicking **Create server** creates its record in DeployFlow. You supply the computer | A Linux machine or virtual machine you control |
| Go agent | An ordinary program written in Go. It runs on that Linux machine, identifies itself to the API, and asks if there is work | The Linux machine |
| Repository or repo | A Git folder with the history of your app's source code | GitHub and any computer with a copy |
| Workspace → project → environment | A group you manage → an app in that group → a place to run one version of the app, such as staging | Records in DeployFlow |

## Follow one app

Imagine your app is called `hello` and your Linux machine is called `lab-linux`.

```text
You in the browser ──create hello and lab-linux──► DeployFlow API ──save──► PostgreSQL
Agent on lab-linux ──send heartbeat────────────► DeployFlow API
You in the browser ──choose owner/hello, main──► DeployFlow API ──look up branch──► GitHub

Later, when you want to run the app:
GitHub Actions builds an image ──► GHCR stores it ──► DeployFlow verifies the build
You request deployment ──► agent picks up job ──► Docker runs that image on lab-linux
```

The machine and the repository connect to different things. A server belongs to your **workspace**. A repository and branch belong to your **project**. Saving the **staging target** is the step where you choose which server should run that project's release. The agent fetches a packaged image for deployment. It does not need to clone your application source.

## Work through the lessons

| In order | What you will actually see |
| --- | --- |
| [1. Write a tiny Go server and agent](01-first-heartbeat.md) | Two terminals. One prints who called. The other prints the reply. |
| [2. Start the real API and dashboard](02-start-deployflow.md) | A database-backed health reply and a project with a staging environment |
| [3. Build or transfer the real Linux agent](03-linux-agent.md) | One executable on Linux. Build it on Windows and copy it, **or** build it directly on Linux. Both routes lead to the same enrollment and service steps. |
| [4. Follow a real heartbeat through the code](04-read-the-code.md) | A one-use code becomes a credential, then a heartbeat becomes a visible **Last seen** time |
| [5. Connect one GitHub repository](05-connect-a-repository.md) | A saved repository and branch that survive a browser refresh |
| [6. Follow one release to Linux](06-first-release.md) | A running demo app whose response identifies the exact Git commit |

**Your first finish line is lessons 1–5.** Write down the name of your Linux machine, its last-seen time, and the repository and branch shown after refreshing the project. At that point you have tested the connections you asked about. Lesson 6 uses those connections to deploy something.

Keep examples and credentials separate. Put the lesson 1 programs in a scratch folder. Use a fresh workspace, disposable server record, and demo app for the real labs. When a command includes `YOUR_ACCOUNT` or `YOUR_HOST`, replace it with your own value before running it.
