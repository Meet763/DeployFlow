# 4. Follow one heartbeat through the real code

Open two files side by side. On the left, open [the agent](../backend/cmd/agent/main.go). On the right, open [the API's server handlers](../backend/internal/servers/handler.go). Search for the function names below. Read them in message order, even though they appear in a different order in the files.

## One conversation, five messages

| Who starts it? | Message | What changes? |
| --- | --- | --- |
| Browser | `POST /api/v1/workspaces/{workspace}/servers` with a name | The API saves a pending server and returns a one-use code. |
| Linux agent | `POST /api/v1/agent/enroll` with that code | The API consumes the code and returns a server credential. The agent saves it locally. |
| Linux agent at startup | `GET /api/v1/agent/targets` with its credential | The agent learns which routes to restore. On a fresh server the list is empty. |
| Linux agent in its loop | `POST /api/v1/agent/heartbeat` with its capabilities | The API records the time and machine details. |
| Linux agent | `GET /api/v1/agent/commands` and `GET /api/v1/agent/operations/commands` | The API returns assigned work or an empty list. The idle agent waits 20 seconds before repeating. |

`GET` asks for data. `POST` sends something to process. `{workspace}` stands for a real numeric ID. A **handler** is the function that answers a request. See [which handler is actually connected to each URL](../backend/cmd/api/main.go).

### 1. What did clicking Create server do?

[Servers.tsx](../web/src/Servers.tsx) has a function called `create`. It sends `{name}` to the workspace's servers endpoint. In Go, `Handler.Create` checks the name, generates a code, and calls `Repository.Create`. PostgreSQL stores the server record and a hash of the enrollment code. A hash is the value the API uses to check a presented secret without storing the original text. The browser receives the original code so you can use it once. [Database methods](../backend/internal/servers/repository/postgres.go)

### 2. What did the enroll command do?

Read `main` → `enroll` → `request` → `save` in the agent. Here is the actual call inside `enroll`.

```go
err = request(ctx, "POST", api+"/api/v1/agent/enroll", "", map[string]string{"code": code}, &result)
```

| Piece | Read it as |
| --- | --- |
| `ctx` | Pass along the signal that tells a request to stop, for example when the program shuts down. |
| `"POST"` and `api+"/api/v1/agent/enroll"` | Send a message to this address on your API. |
| `""` | This first request has no server credential yet. |
| `map[string]string{"code": code}` | Send an object with one field, such as `{"code":"<one-use code>"}`. |
| `&result` | Give the helper a place to write the decoded reply so the caller can use it afterward. |

On the right, `Handler.Enroll` checks the code and calls `Repository.Enroll`. The database checks expiry and previous use, consumes the code, and records the new credential's hash in one transaction. A transaction makes these updates succeed or fail together. Back on Linux, `save` writes the credential, API URL, IDs, and credential version into `agent.json`. The service can now restart and identify itself again.

### 3. What counts as a heartbeat?

Read `run` → `capabilities` → `request`. The agent builds a small object containing the operating system, processor architecture, agent version, and whether the `docker` executable was found. A simplified example of the message body follows.

```json
{"capabilities":{"os":"linux","arch":"amd64","agent_version":"0.1.0","docker_available":false}}
```

The helper attaches the saved credential using this line:

```go
req.Header.Set("Authorization", "Bearer "+credential)
```

`Handler.Heartbeat` checks that credential and asks `Repository.Heartbeat` to set `last_seen_at=now()`. That timestamp comes from the database. `Handler.List` and `Online` turn it into the status the dashboard shows. An enrolled server is online when its last heartbeat is less than 90 seconds old. If the Docker field says `true`, the executable was found. Whether the service user can actually run containers is a separate check in lesson 6.

### 4. What happens while the agent waits?

The agent asks for work over the connection it starts. With a fresh server both command lists are empty. With an assigned deployment, `processJob` pulls the approved image, starts a candidate, checks its health, and reports progress. The operations list is for other supported tasks such as backups. Read [processJob and reconcileTraffic](../backend/cmd/agent/deploy.go) once you reach the release lesson.

## Repeat the protocol test on one laptop

**PowerShell, Windows.** You can run this even before obtaining a Linux host.

```powershell
Set-Location 'D:\mt projects\backend'
go test ./cmd/agent -run '^TestAgentEnrollmentHeartbeatPollAndRotation$' -count=1 -v
```

Look for `PASS`. Open [the test](../backend/cmd/agent/main_test.go) and find `httptest.NewServer`. That starts a temporary API with known replies. The test calls the real agent functions, sees two heartbeats and two deployment polls, and checks that credential rotation updates the saved state. This is evidence for the agent's request sequence. Your changing **Last seen** time in lesson 3 is the evidence for your actual Linux machine and API.

**Explain it back.** If someone asks “How does the website know the machine is alive?”, your answer can be “The agent calls the API, the API saves the time, and the browser reads that saved time.” [Connect the repository](05-connect-a-repository.md)
