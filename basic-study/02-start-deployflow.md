# 2. Start the real API and dashboard

Use your **Windows development machine** for this lesson. Keep the project files in `D:\mt projects`. You will start two programs. The API talks to PostgreSQL. The dashboard lets your browser talk to the API.

## Check the tools

In PowerShell run each command. A version number means that tool is available in this terminal.

```powershell
go version
node --version
npm --version
psql --version
```

Use Go 1.24 or newer and the project's supported Node version (20.19+ on the 20 line, or 22.12+). PostgreSQL needs both a running database server and the `psql` client. If only `psql` is missing from your terminal, check the PostgreSQL installation's `bin` directory. [Project prerequisites](../README.md#prerequisites)

## Terminal A — give the API a database

If you already have a working DeployFlow development database and `backend/.env`, use them and go to the migration step. Otherwise, with your local PostgreSQL service running, create a database once. Enter the local PostgreSQL administrator password when prompted.

```powershell
Set-Location 'D:\mt projects\backend'
psql -h 127.0.0.1 -U postgres -d postgres -c "CREATE DATABASE deployflow;"
if (!(Test-Path .env)) { Copy-Item .env.example .env }
notepad .env
```

Set the following values in `.env`. Replace the example password with your database password. A password containing URL punctuation needs URL encoding in the connection string. Keep real credentials in this local file.

```dotenv
DATABASE_URL=postgresql://postgres:YOUR_ENCODED_PASSWORD@127.0.0.1:5432/deployflow?sslmode=disable
WEB_ORIGIN=http://localhost:5173
```

`DATABASE_URL` tells the API which database to open. This example uses a local connection. `WEB_ORIGIN` is the address you will open in your browser. Leave GitHub App settings empty for the first connection exercise.

From `D:\mt projects\backend` run these one at a time.

```powershell
go run ./cmd/migrate
go run ./cmd/api
```

The migration program creates the tables the API uses. Continue after it exits successfully. The API then stays running in Terminal A. A quiet terminal is normal. Open `http://127.0.0.1:8080/api/v1/health` in the browser. Look for `"message":"Ready."` and `"ready":true`. This particular endpoint asks PostgreSQL to respond before it returns success. [Health route and startup code](../backend/cmd/api/main.go)

## Terminal B — open the dashboard

```powershell
Set-Location 'D:\mt projects\web'
npm ci
npm run dev
```

Open `http://localhost:5173`. If Vite printed another port, use that address and update `WEB_ORIGIN` to match, then restart the API. During development Vite forwards browser requests starting with `/api` to the backend.

1. Create an account and sign in.
2. Create a workspace such as `Learning Lab`. Its creator becomes the Owner.
3. Inside the workspace, create a project named `Hello Demo`. Open its staging environment.
4. Refresh. The project and staging environment should still be there. The numbers in `/projects/<project-id>/environments/<environment-id>` identify those records.

| First thing that fails | Check here |
| --- | --- |
| `psql` cannot reach port 5432 | Check the PostgreSQL service and the database port. If the password is rejected, check the role and password. |
| Migration or API reports a missing database URL | Check that your current directory is `backend` and the filename is exactly `.env`. |
| No reply at port 8080 | Read Terminal A. Check its startup error or configured `API_ADDR`. |
| Health succeeds but the page cannot save | Keep both terminals open. Check the address shown by Vite, `WEB_ORIGIN`, and the browser's failed request. |

**Checkpoint.** You can show two separate observations now. The health endpoint proves the API can reach its database. The refreshed project proves the browser can use that API. Leave the API running while you connect the Linux agent. [Build or transfer the Linux agent](03-linux-agent.md)
