# 3. Get the real agent onto Linux and see its first heartbeat

**Choose one build method.** Both produce the same program from [the agent's Go source](../backend/cmd/agent/main.go). Then follow the common install, enrollment, and service steps once. Use a fresh Linux test host with Bash, systemd, SSH access, and a user allowed to run `sudo`. The examples assume Debian or Ubuntu conventions.

| If you have… | Use |
| --- | --- |
| The project and Go on Windows, plus SSH access to Linux | **Method A.** Create the Linux executable on Windows and transfer it. Linux needs no Go compiler for this route. |
| The project source and Go available on Linux | **Method B.** Compile directly on the server. |

## First, make the API reachable from Linux

**If you already have a reachable HTTPS API**, run this in Bash on Linux. Replace the hostname with yours. Give the agent the base URL without `/api/v1`.

```bash
API_URL='https://deployflow.example.com'
curl -fsS "$API_URL/api/v1/health"
```

**If the API is still on your Windows laptop**, you can do this first lab over your SSH connection. `127.0.0.1` on Linux points to Linux itself. An SSH forward lets you deliberately connect a port there to the API on Windows. In a new **Windows PowerShell** window, with the API already running, replace the login and hostname and run:

```powershell
ssh -N -o ExitOnForwardFailure=yes -R 127.0.0.1:18081:127.0.0.1:8080 YOUR_USER@YOUR_HOST
```

Keep that window open. In a **separate Linux Bash** session run:

```bash
API_URL='http://127.0.0.1:18081'
curl -fsS "$API_URL/api/v1/health"
```

Look for `"ready":true`. Here port 18081 exists on Linux and travels through SSH to Windows port 8080. The agent accepts HTTP on loopback with an explicit port. Use HTTPS for a remote API hostname. If SSH reports forwarding is prohibited, use a permitted HTTPS API endpoint. If the tunnel closes or the laptop sleeps, the agent loses this route. GitHub Actions will need its own reachable HTTPS URL in lesson 6.

## Method A — build on Windows, copy the executable

**Linux Bash.** Find the processor type and make a folder to receive the files.

```bash
uname -m
mkdir -p ~/deployflow-install
```

**Windows PowerShell.** Open a fresh window so the build settings only affect this shell. If Linux printed `x86_64`, use `amd64` below. For `aarch64`, replace it with `arm64`. These values describe the **destination Linux machine**.

```powershell
Set-Location 'D:\mt projects\backend'
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'
$agentBinary = Join-Path $env:TEMP 'deployflow-agent'
go build -o $agentBinary ./cmd/agent
```

After the build exits successfully, transfer the binary and the supplied service file. Use your normal SSH login. Close this build window after the transfer so future Windows Go commands use their normal target.

```powershell
scp $agentBinary .\deploy\deployflow-agent.service YOUR_USER@YOUR_HOST:deployflow-install/
```

`go build` compiles source into one executable. `-o` names the output file. `./cmd/agent` selects the whole agent package, including its Linux-specific files. `scp` copies files through SSH. You can now skip Method B.

## Method B — build directly on Linux

**Linux Bash.** You need the project's `backend` directory, including `go.mod`, `go.sum`, `cmd`, and `deploy`. If your Linux machine already has a checkout, change into its `backend` directory. Otherwise, from Windows you can copy the source files needed by this agent into your login user's home:

```powershell
Set-Location 'D:\mt projects\backend'
ssh YOUR_USER@YOUR_HOST 'mkdir -p ~/deployflow-source/backend'
scp -r go.mod go.sum cmd deploy YOUR_USER@YOUR_HOST:deployflow-source/backend/
```

On Linux with that copy, run:

```bash
cd ~/deployflow-source/backend
go version
mkdir -p ~/deployflow-install
go build -o ~/deployflow-install/deployflow-agent ./cmd/agent
cp deploy/deployflow-agent.service ~/deployflow-install/
```

For an existing checkout, replace the first `cd` with its actual backend path. If `go version` fails, use the [Go Linux installation instructions](https://go.dev/doc/install) or use Method A. The module specifies Go 1.24 and a toolchain preference in [go.mod](../backend/go.mod). A first build may need network access to obtain the toolchain.

## Both methods — install the binary and prepare its account

**Linux Bash.** Run these one at a time. Use an unused lab host or confirm these paths belong to your test installation before replacing a binary.

```bash
cd ~/deployflow-install
sudo install -m 0755 deployflow-agent /usr/local/bin/deployflow-agent
/usr/local/bin/deployflow-agent -help
id deployflow-agent || sudo useradd --system --user-group --home-dir /var/lib/deployflow-agent --shell /usr/sbin/nologin deployflow-agent
sudo install -d -m 0700 -o deployflow-agent -g deployflow-agent /var/lib/deployflow-agent
```

The help output should include `-mode`, `-api`, `-state`, `-once`, and `-code-stdin`. The service account owns its state directory. `0700` lets only its owner enter that directory. Docker can wait until deployment if this fresh server has no assigned targets, registry login, or jobs.

## Enroll once and run one real heartbeat

1. **Browser.** Open your workspace's **Servers** page. Enter `lab-linux` under **New server name**, then click **Create server**. The record starts as `pending`. Copy the code when you are ready. It works once and expires in 15 minutes.
2. **Linux Bash.** Use the same shell where you set `API_URL`, or set it again to the address whose health check passed. Paste the code at the hidden prompt and press Enter. The secret stays out of the typed command.

```bash
sudo -v
read -r -s -p 'Paste enrollment code and press Enter: ' ENROLLMENT_CODE
printf '\n'
printf '%s' "$ENROLLMENT_CODE" | sudo -u deployflow-agent /usr/local/bin/deployflow-agent -mode enroll -api "$API_URL" -code-stdin
unset ENROLLMENT_CODE
sudo stat -c '%a %U %n' /var/lib/deployflow-agent/agent.json
```

Expect `600 deployflow-agent /var/lib/deployflow-agent/agent.json`. That file holds the credential used on later requests. Check its permissions without printing its contents. If enrollment fails, resolve the error before running the next command.

3. **Linux Bash.** On this **fresh, unassigned test server**, send one heartbeat and ask once for work.

```bash
sudo -u deployflow-agent /usr/local/bin/deployflow-agent -mode run -once
echo $?
```

Expect a quiet exit and status `0`. In the browser refresh **Servers**. You should see `active`, **Last seen**, and the machine's OS and architecture. With no further heartbeat the row becomes `offline` once 90 seconds have passed. Refresh to see it. The `-once` flag still processes any jobs returned, which is why this exercise uses a new server.

## Keep it running after logout

**Linux Bash.** The supplied service file tells systemd, the Linux service manager, which executable and user to start. Install it from the common staging folder.

```bash
sudo install -m 0644 ~/deployflow-install/deployflow-agent.service /etc/systemd/system/deployflow-agent.service
sudo systemctl daemon-reload
sudo systemctl enable --now deployflow-agent
systemctl is-active deployflow-agent
sudo journalctl -u deployflow-agent -n 30 --no-pager
```

`daemon-reload` reads the service definition. `enable --now` starts it now and on future boots. Expect `active` in Linux. Refresh the browser twice about 25 seconds apart while the agent is idle. **Last seen** should advance. These are two different checks: Linux sees the process running, and DeployFlow sees messages arrive. The environment file is optional for this first lab. [Service definition](../backend/deploy/deployflow-agent.service)

| What you see | What to check first |
| --- | --- |
| `Exec format error` | Compare Linux `uname -m` to `GOARCH`, then rebuild for `GOOS=linux`. |
| Connection refused or timeout | Run the health check from Linux. Check the tunnel or HTTPS URL and the API terminal. |
| Invalid or expired enrollment code | On a pending record click **New enrollment code**. If enrollment succeeded, the saved state is already what the agent needs. |
| Permission error opening state | Check `stat` and run as the same `deployflow-agent` user that enrolled. |
| Machine stays offline | Refresh **Servers**, inspect the systemd journal, and check the API route from Linux. Reopening an SSH tunnel on the same port restores the lab route. |
| Lost state on an already enrolled test host | Revoke its old server record, create a fresh record, and enroll using the new code. |

**Checkpoint.** You have one agent running continuously and a timestamp in a different program proving the two communicated. [Trace that heartbeat through the source](04-read-the-code.md)
