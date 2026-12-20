import { spawn, spawnSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { chromium } from 'playwright-core'
import { createServer } from 'node:http'

const root = resolve(import.meta.dirname, '../..')
const backend = resolve(root, 'backend')
const web = resolve(root, 'web')
const psql = 'C:/Program Files/PostgreSQL/18/bin/psql.exe'
const chrome = 'C:/Program Files/Google/Chrome/Application/chrome.exe'
const db = 'deployflow_deploy_ui_test_' + randomBytes(6).toString('hex')
const admin = 'postgresql://postgres@127.0.0.1:5432/postgres?sslmode=disable'
const databaseURL = 'postgresql://postgres@127.0.0.1:5432/' + db + '?sslmode=disable'
let api, vite, browser, github, created = false, apiError = ''

function sql(url, command) {
  const result = spawnSync(psql, [url, '-w', '-v', 'ON_ERROR_STOP=1', '-t', '-A', '-c', command], { encoding: 'utf8' })
  if (result.status !== 0) throw new Error(result.stderr || result.stdout)
  return result.stdout.trim()
}
async function port() {
  const server = createServer()
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  const value = server.address().port
  await new Promise(resolve => server.close(resolve))
  return value
}
async function ready(endpoint) {
  for (let i = 0; i < 120; i++) {
    try { if ((await fetch(endpoint)).ok) return } catch {}
    await delay(250)
  }
  throw new Error('Server did not become ready: ' + endpoint + '\n' + apiError)
}
async function agent(apiURL, credential, method, path, body) {
  const response = await fetch(apiURL + path, { method, headers: { Authorization: 'Bearer ' + credential, ...(body ? { 'Content-Type': 'application/json' } : {}) }, body: body ? JSON.stringify(body) : undefined })
  const result = await response.json()
  if (!response.ok) throw new Error(JSON.stringify(result))
  return result.result
}
async function report(apiURL, credential, job, status, failure = '') {
  await agent(apiURL, credential, 'POST', `/api/v1/agent/jobs/${job.id}/report`, { generation: job.generation, lease_owner: job.lease_owner, status, failure })
}

try {
  const apiPort = await port(), webPort = await port()
  const apiURL = 'http://127.0.0.1:' + apiPort
  const origin = 'http://localhost:' + webPort
  github = createServer((request, response) => {
    response.setHeader('Content-Type', 'application/json')
    if (request.url === '/repos/public/demo') response.end(JSON.stringify({ id: 101, full_name: 'public/demo', private: false, default_branch: 'main', archived: false }))
    else if (request.url?.startsWith('/repos/public/demo/branches?')) response.end(JSON.stringify([{ name: 'main' }]))
    else { response.statusCode = 404; response.end('{}') }
  })
  await new Promise(resolve => github.listen(0, '127.0.0.1', resolve))
  sql(admin, 'CREATE DATABASE ' + db)
  created = true
  const migrate = spawnSync('go', ['run', './cmd/migrate'], { cwd: backend, env: { ...process.env, GOCACHE: resolve(backend, '.gocache'), DATABASE_URL: databaseURL }, encoding: 'utf8' })
  if (migrate.status !== 0) throw new Error(migrate.stderr)
  api = spawn('go', ['run', './cmd/api'], { cwd: backend, env: { ...process.env, GOCACHE: resolve(backend, '.gocache'), DATABASE_URL: databaseURL, API_ADDR: '127.0.0.1:' + apiPort, WEB_ORIGIN: origin, GITHUB_API_BASE_URL: 'http://127.0.0.1:' + github.address().port }, stdio: ['ignore', 'ignore', 'pipe'] })
  api.stderr.on('data', chunk => { apiError += chunk.toString() })
  vite = spawn(process.execPath, ['node_modules/vite/bin/vite.js', '--host', 'localhost', '--port', String(webPort), '--strictPort'], { cwd: web, env: { ...process.env, API_PROXY_TARGET: apiURL }, stdio: 'ignore' })
  await ready(apiURL + '/api/v1/health')
  await ready(origin)
  browser = await chromium.launch({ executablePath: chrome, headless: true })
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
  const ownerEmail = 'owner-' + randomBytes(4).toString('hex') + '@example.invalid'
  await page.goto(origin)
  await page.getByLabel('Email').fill(ownerEmail)
  await page.getByLabel('Password').fill('A safe test password 123!')
  await page.getByRole('button', { name: 'Create account' }).click()
  await page.getByRole('heading', { name: 'Welcome back' }).waitFor()
  await page.getByLabel('Password').fill('A safe test password 123!')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await page.getByRole('heading', { name: 'Your workspace overview' }).waitFor()
  await page.getByLabel('New workspace name').fill('Deploy test workspace')
  await page.getByRole('button', { name: 'Create workspace' }).click()
  await page.getByRole('button', { name: 'Deploy test workspace' }).waitFor()
  await page.getByLabel('Project name').fill('Web application')
  await page.getByRole('button', { name: 'Create project' }).last().click()
  await page.getByRole('button', { name: 'Web application' }).click()
  if (!/^\/projects\/\d+$/.test(new URL(page.url()).pathname)) throw new Error('Project deep link missing')
  await page.route('**/environments/*/target', async route => { await delay(500); await route.continue() })
  await page.getByRole('button', { name: 'staging' }).click()
  if (!/^\/projects\/\d+\/environments\/\d+$/.test(new URL(page.url()).pathname)) throw new Error('Environment deep link missing')
  await page.getByText('Loading deployment state...').waitFor()
  await page.getByText('No verified releases yet.').waitFor()
  await page.unroute('**/environments/*/target')
  await page.reload()
  await page.getByText('No verified releases yet.').waitFor()
  await page.getByLabel('Owner/repository').fill('public/demo')
  await page.getByRole('button', { name: 'Find repositories' }).click()
  await page.getByRole('button', { name: 'Load branches' }).click()
  await page.getByRole('button', { name: 'Connect repository' }).click()
  await page.getByText('Access: active').waitFor()
  await page.locator('.sidebar nav').getByRole('link', { name: 'Servers' }).click()
  await page.getByLabel('New server name').fill('Test Linux server')
  await page.getByRole('button', { name: 'Create server' }).click()
  const code = await page.locator('#servers .notice > code').textContent()
  const enrolled = await fetch(apiURL + '/api/v1/agent/enroll', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code }) })
  if (!enrolled.ok) throw new Error('Agent enrollment failed: ' + await enrolled.text())
  const enrollment = (await enrolled.json()).result
  const credential = enrollment.credential
  await agent(apiURL, credential, 'POST', '/api/v1/agent/heartbeat', { capabilities: { os: 'linux', arch: 'amd64', docker_available: true } })
  const ids = await page.evaluate(async () => {
    const get = async path => (await (await fetch(path)).json()).result
    const workspace = (await get('/api/v1/workspaces'))[0]
    const project = (await get(`/api/v1/workspaces/${workspace.id}/projects`))[0]
    const environment = (await get(`/api/v1/workspaces/${workspace.id}/projects/${project.id}/environments`))[0]
    return { workspace: workspace.id, project: project.id, environment: environment.id }
  })
  const release = (run, digit) => {
    const sha = digit.repeat(40), digest = 'sha256:' + digit.repeat(64)
    const query = `WITH build AS (INSERT INTO verified_builds(project_id,repository_id,workflow_id,run_id,run_attempt,commit_sha,branch,image_repository,image_digest) VALUES(${ids.project},101,201,${run},1,'${sha}','main','ghcr.io/public/demo','${digest}') RETURNING id) INSERT INTO releases(build_id,image_repository,image_digest,commit_sha) SELECT id,'ghcr.io/public/demo','${digest}','${sha}' FROM build RETURNING id`
    return Number(sql(databaseURL, query).split(/\r?\n/)[0])
  }
  const first = release(301, 'a'), second = release(302, 'b')
  await page.reload()
  await page.locator('.sidebar nav').getByRole('link', { name: 'Projects' }).click()
  await page.getByRole('button', { name: 'Web application' }).click()
  await page.getByRole('button', { name: 'staging' }).click()
  await page.locator('.deployment-panel').getByLabel('Server', { exact: true }).selectOption(String(enrollment.server_id))
  await page.getByRole('button', { name: 'Save target' }).click()
  await page.getByText('Deployment target saved.').waitFor()
  await page.getByLabel('Verified release').selectOption(String(first))
  await page.getByRole('button', { name: 'Deploy release' }).click()
  await page.getByText('Deployment queued.').waitFor()
  const claim = async () => {
    const result = await agent(apiURL, credential, 'GET', '/api/v1/agent/commands')
    if (result.commands.length !== 1) throw new Error('Expected one command: ' + JSON.stringify(result))
    return result.commands[0]
  }
  let job = await claim()
  await report(apiURL, credential, job, 'checking')
  await page.locator('.deployment-progress li.current').getByText('Checking candidate health').waitFor({ timeout: 15000 })
  await report(apiURL, credential, job, 'activating')
  await report(apiURL, credential, job, 'succeeded')
  await page.locator('.release-card').first().getByText('aaaaaaaaaaaa', { exact: true }).waitFor({ timeout: 15000 })
  await page.getByLabel('Verified release').selectOption(String(second))
  await page.getByRole('button', { name: 'Deploy release' }).click()
  await page.getByText('Deployment queued.').waitFor()
  job = await claim()
  await report(apiURL, credential, job, 'checking')
  await report(apiURL, credential, job, 'failed', 'Candidate health check failed.')
  await page.getByText('The recorded live release is unchanged.').waitFor({ timeout: 15000 })
  await page.locator('.release-card').first().getByText('aaaaaaaaaaaa', { exact: true }).waitFor()
  await page.getByText('Deployment event log').waitFor()
  await page.getByRole('button', { name: 'Retry deploy' }).click()
  await page.getByText('Deployment queued.').waitFor()
  job = await claim()
  await report(apiURL, credential, job, 'checking')
  await report(apiURL, credential, job, 'activating')
  await report(apiURL, credential, job, 'succeeded')
  await page.locator('.release-card').first().getByText('bbbbbbbbbbbb', { exact: true }).waitFor({ timeout: 15000 })
  page.once('dialog', dialog => dialog.accept())
  await page.getByRole('button', { name: 'Roll back to previous release' }).click()
  await page.getByText('Rollback queued.').waitFor()
  job = await claim()
  await report(apiURL, credential, job, 'checking')
  await report(apiURL, credential, job, 'activating')
  await report(apiURL, credential, job, 'succeeded')
  await page.locator('.release-card').first().getByText('aaaaaaaaaaaa', { exact: true }).waitFor({ timeout: 15000 })
  await page.getByLabel('Health path').fill('/another-health')
  await page.getByRole('button', { name: 'Save target' }).click()
  await page.getByText('Deployment conflicts with current state.').waitFor()
  if (await page.getByLabel('Health path').inputValue() !== '/another-health') throw new Error('Target input was cleared after conflict')
  sql(databaseURL, `UPDATE servers SET last_seen_at=now()-interval '5 minutes' WHERE id=${job.server_id}`)
  await page.reload()
  await page.locator('.sidebar nav').getByRole('link', { name: 'Projects' }).click()
  await page.getByRole('button', { name: 'Web application' }).click()
  await page.getByRole('button', { name: 'staging' }).click()
  await page.getByText('offline or pending').waitFor()
  if (await page.getByRole('button', { name: 'Deploy release' }).isEnabled()) throw new Error('Offline deployment action enabled')
  await page.setViewportSize({ width: 390, height: 844 })
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1)
  if (overflow) throw new Error('Mobile layout overflows horizontally')
  if (process.env.DEPLOYFLOW_CAPTURE_UI) await page.locator('.deployment-panel').screenshot({ path: resolve(web, 'phase6-mobile.png') })
  const memberEmail = 'member-' + randomBytes(4).toString('hex') + '@example.invalid'
  const signup = await fetch(apiURL + '/api/v1/auth/signup', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ email: memberEmail, password: 'A safe member password 123!' }) })
  if (!signup.ok) throw new Error('Member signup failed: ' + await signup.text())
  await page.locator('.sidebar nav').getByRole('link', { name: 'Members' }).click()
  await page.getByLabel('Existing account email').fill(memberEmail)
  await page.getByRole('button', { name: 'Add member' }).click()
  await page.getByText(memberEmail).waitFor()
  const memberContext = await browser.newContext({ viewport: { width: 390, height: 844 } })
  const memberPage = await memberContext.newPage()
  await memberPage.goto(origin)
  await memberPage.getByRole('button', { name: 'Already have an account? Sign in' }).click()
  await memberPage.getByLabel('Email').fill(memberEmail)
  await memberPage.getByLabel('Password').fill('A safe member password 123!')
  await memberPage.getByRole('button', { name: 'Sign in' }).click()
  await memberPage.getByRole('button', { name: 'Deploy test workspace' }).click()
  await memberPage.locator('.sidebar nav').getByRole('link', { name: 'Projects' }).click()
  await memberPage.getByRole('button', { name: 'Web application' }).click()
  await memberPage.getByRole('button', { name: 'staging' }).click()
  await memberPage.getByText('You can view deployments; an Owner or Admin must start one.').waitFor()
  await memberPage.keyboard.press('Tab')
  const focused = await memberPage.evaluate(() => document.activeElement?.tagName)
  if (!['BUTTON', 'A', 'INPUT', 'SELECT'].includes(focused)) throw new Error('Keyboard focus lost in environment view')
  if (await memberPage.getByRole('button', { name: 'Deploy release' }).count()) throw new Error('Member sees deployment action')
  const denied = await memberPage.evaluate(async path => (await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ release_id: 1, operation: 'deploy', idempotency_key: 'member-denied-1' }) })).status, `/api/v1/workspaces/${ids.workspace}/projects/${ids.project}/environments/${ids.environment}/deployments`)
  if (denied !== 403) throw new Error('Member deployment request was not denied: ' + denied)
  await memberContext.close()
  console.log('Phase 6 browser workflow passed (seeded releases and simulated agent reports)')
} finally {
  if (browser) await browser.close()
  if (vite?.pid) spawnSync('taskkill', ['/PID', String(vite.pid), '/T', '/F'], { stdio: 'ignore' })
  if (api?.pid) spawnSync('taskkill', ['/PID', String(api.pid), '/T', '/F'], { stdio: 'ignore' })
  vite?.kill(); vite?.unref(); api?.kill(); api?.unref(); api?.stderr?.destroy()
  if (github) { github.closeAllConnections(); await new Promise(resolve => github.close(resolve)) }
  await delay(1000)
  if (created) sql(admin, 'DROP DATABASE ' + db + ' WITH (FORCE)')
}
