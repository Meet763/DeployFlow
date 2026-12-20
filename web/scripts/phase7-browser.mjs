import { spawn, spawnSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { createServer } from 'node:http'
import { chromium } from 'playwright-core'

const root = resolve(import.meta.dirname, '../..'), backend = resolve(root, 'backend'), web = resolve(root, 'web')
const psql = 'C:/Program Files/PostgreSQL/18/bin/psql.exe', chrome = 'C:/Program Files/Google/Chrome/Application/chrome.exe'
const db = 'deployflow_ops_ui_test_' + randomBytes(6).toString('hex')
const admin = 'postgresql://postgres@127.0.0.1:5432/postgres?sslmode=disable'
const dsn = `postgresql://postgres@127.0.0.1:5432/${db}?sslmode=disable`
let api, browser, created = false, apiError = ''
function sql(url, command) {
  const result = spawnSync(psql, [url, '-w', '-v', 'ON_ERROR_STOP=1', '-t', '-A', '-c', command], { encoding: 'utf8', timeout: 10000 })
  if (result.status !== 0) throw new Error(result.stderr || result.stdout)
  return result.stdout.trim()
}
async function port() {
  const server = createServer()
  await new Promise(done => server.listen(0, '127.0.0.1', done))
  const value = server.address().port
  await new Promise(done => server.close(done))
  return value
}
async function ready(url) {
  for (let i = 0; i < 120; i++) { try { if ((await fetch(url)).ok) return } catch {} await delay(250) }
  throw new Error(`API not ready: ${apiError}`)
}
async function agentCall(origin, credential, method, path, data) {
  const response = await fetch(origin + path, { method, headers: { Authorization: `Bearer ${credential}`, ...(data ? { 'Content-Type': 'application/json' } : {}) }, body: data ? JSON.stringify(data) : undefined })
  const body = await response.json()
  if (!response.ok) throw new Error(JSON.stringify(body))
  return body.result
}

try {
  const origin = `http://127.0.0.1:${await port()}`
  sql(admin, `CREATE DATABASE ${db}`); created = true
  const migrate = spawnSync('go', ['run', './cmd/migrate'], { cwd: backend, env: { ...process.env, GOCACHE: resolve(backend, '.gocache'), DATABASE_URL: dsn }, encoding: 'utf8' })
  if (migrate.status !== 0) throw new Error(migrate.stderr)
  api = spawn('go', ['run', './cmd/api'], { cwd: backend, env: { ...process.env, GOCACHE: resolve(backend, '.gocache'), DATABASE_URL: dsn, API_ADDR: origin.slice(7), WEB_ORIGIN: origin, WEB_DIST_DIR: resolve(web, 'dist') }, stdio: ['ignore', 'ignore', 'pipe'] })
  api.stderr.on('data', chunk => { apiError += chunk.toString() })
  await ready(origin + '/api/v1/health')
  browser = await chromium.launch({ executablePath: chrome, headless: true })
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
  const email = `ops-${randomBytes(4).toString('hex')}@example.invalid`
  await page.goto(origin)
  await page.getByRole('link', { name: 'DeployFlow' }).waitFor()
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill('A safe test password 123!')
  await page.getByRole('button', { name: 'Create account' }).click()
  await page.getByRole('heading', { name: 'Welcome back' }).waitFor()
  await page.getByLabel('Password').fill('A safe test password 123!')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await page.getByRole('heading', { name: 'Your workspace overview' }).waitFor()
  await page.getByLabel('New workspace name').fill('Operations test')
  await page.getByRole('button', { name: 'Create workspace' }).click()
  await page.getByRole('button', { name: 'Operations test' }).waitFor()
  await page.locator('.sidebar nav').getByRole('link', { name: 'Servers' }).click()
  if (new URL(page.url()).pathname !== '/servers') throw new Error('Servers URL did not change')
  await page.getByLabel('New server name').fill('Operations node')
  await page.getByRole('button', { name: 'Create server' }).click()
  const code = await page.locator('#servers .notice > code').textContent()
  const enrolled = await fetch(origin + '/api/v1/agent/enroll', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code }) })
  if (!enrolled.ok) throw new Error(await enrolled.text())
  const { credential } = (await enrolled.json()).result
  await agentCall(origin, credential, 'POST', '/api/v1/agent/heartbeat', { capabilities: { os: 'linux', arch: 'amd64', docker_available: true } })
  const ids = await page.evaluate(async () => {
    const get = async path => (await (await fetch(path)).json()).result
    return { workspace: (await get('/api/v1/workspaces'))[0].id, server: (await get(`/api/v1/workspaces/${(await get('/api/v1/workspaces'))[0].id}/servers`))[0].id }
  })
  await page.reload()
  await page.locator('.sidebar nav').getByRole('link', { name: 'Operations' }).click()
  if (new URL(page.url()).pathname !== '/operations') throw new Error('Operations URL did not change')
  const panel = page.getByRole('region', { name: 'Operations' })
  await panel.getByLabel('Server').selectOption(String(ids.server))
  await panel.getByLabel('Root name').fill('Uploads')
  await panel.getByRole('button', { name: 'Register root' }).click()
  await panel.getByText('File root registered.').waitFor()
  await panel.getByLabel('Relative path inside root').fill('note.txt')
  await panel.getByRole('button', { name: 'Preview file' }).click()
  const claimed = await agentCall(origin, credential, 'GET', '/api/v1/agent/operations/commands')
  if (claimed.commands?.[0]?.kind !== 'file_stat') throw new Error('File preview was not queued')
  const job = claimed.commands[0]
  await agentCall(origin, credential, 'POST', `/api/v1/agent/operations/${job.id}/report`, { lease_owner: job.lease_owner, status: 'succeeded', result: { name: 'note.txt', type: 'file', size: 10, modified_at: new Date().toISOString(), version: 'a'.repeat(64) } })
  await panel.getByText('Version:').waitFor({ timeout: 15000 })
  page.once('dialog', dialog => dialog.accept())
  await panel.getByRole('button', { name: 'Move to trash' }).click()
  await panel.getByText('file trash queued.').waitFor()
  const forbidden = await page.evaluate(async ({ workspace }) => {
    const response = await fetch(`/api/v1/workspaces/${workspace}/file-roots/1/operations`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ kind: 'file_trash', path: '../outside', expected_version: 'a'.repeat(64), idempotency_key: crypto.randomUUID(), confirmed: true }) })
    return response.status
  }, ids)
  if (forbidden !== 422) throw new Error(`Traversal accepted: ${forbidden}`)
  const workspaceID = ids.workspace
  const bootstrap = spawnSync('go', ['run', './cmd/bootstrap-operator', '-email', email], { cwd: backend, env: { ...process.env, GOCACHE: resolve(backend, '.gocache'), DATABASE_URL: dsn }, encoding: 'utf8' })
  if (bootstrap.status !== 0) throw new Error(bootstrap.stderr || bootstrap.stdout)
  await page.reload()
  await page.locator('.sidebar nav').getByRole('link', { name: 'Platform' }).click()
  if (new URL(page.url()).pathname !== '/platform') throw new Error('Platform URL did not change')
  await page.getByRole('region', { name: 'Platform administration' }).getByText('Operations test').waitFor()
  const health = await page.evaluate(async () => (await fetch('/api/v1/admin/health')).status)
  if (health !== 200) throw new Error('Operator health unavailable')
  const cross = await page.evaluate(async workspace => (await fetch(`/api/v1/workspaces/${workspace + 9000}/operations`)).status, workspaceID)
  if (cross !== 403) throw new Error(`Cross-workspace operations leaked: ${cross}`)
  const row = page.locator('.platform-admin .file-entries li').filter({ hasText: 'Operations test' })
  page.once('dialog', dialog => dialog.accept())
  await row.getByRole('button', { name: 'Suspend' }).click()
  await row.getByRole('button', { name: 'Reactivate' }).waitFor()
  const suspended = await page.evaluate(async workspace => (await fetch(`/api/v1/workspaces/${workspace}/operations`)).status, workspaceID)
  if (suspended !== 403) throw new Error(`Suspended workspace remained accessible: ${suspended}`)
  page.once('dialog', dialog => dialog.accept())
  await row.getByRole('button', { name: 'Reactivate' }).click()
  await row.getByRole('button', { name: 'Suspend' }).waitFor()
  await page.goBack()
  await page.getByRole('heading', { name: 'Operations', exact: true }).waitFor()
  await page.goForward()
  await page.getByRole('heading', { name: 'Platform', exact: true }).waitFor()
  console.log('Phase 7 browser PASS: production frontend serving, file preview/trash confirmation, path rejection, operator screen, suspension, cross-workspace denial')
} finally {
  if (browser) await Promise.race([browser.close(), delay(5000)])
  if (api?.pid) spawnSync('taskkill', ['/PID', String(api.pid), '/T', '/F'], { stdio: 'ignore', timeout: 5000 })
  api?.stderr?.destroy()
  api?.unref()
  if (created) { try { sql(admin, `DROP DATABASE ${db} WITH (FORCE)`) } catch (error) { console.error('Cleanup:', error.message) } }
}
