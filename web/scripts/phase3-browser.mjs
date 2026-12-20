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
const db = 'deployflow_github_ui_test_' + randomBytes(6).toString('hex')
const admin = 'postgresql://postgres@127.0.0.1:5432/postgres?sslmode=disable'
const url = 'postgresql://postgres@127.0.0.1:5432/' + db + '?sslmode=disable'
let origin
let api
let vite
let browser
let github
let apiError = ''
let created = false

function sql(command) {
  const result = spawnSync(psql, [admin, '-w', '-v', 'ON_ERROR_STOP=1', '-c', command], { encoding: 'utf8' })
  if (result.status !== 0) throw new Error(result.stderr || result.stdout)
}

async function ready(endpoint) {
  for (let i = 0; i < 120; i++) {
    try {
      const response = await fetch(endpoint)
      if (response.ok) return
    } catch {}
    await delay(250)
  }
  throw new Error('Server did not become ready: ' + endpoint)
}

try {
  const reservePort = async () => {
    const server = createServer()
    await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
    const port = server.address().port
    await new Promise(resolve => server.close(resolve))
    return port
  }
  const apiPort = await reservePort()
  const webPort = await reservePort()
  origin = 'http://localhost:' + webPort
  github = createServer((request, response) => {
    response.setHeader('Content-Type', 'application/json')
    if (request.url === '/repos/public/demo') response.end(JSON.stringify({ id: 101, full_name: 'public/demo', private: false, default_branch: 'main', archived: false }))
    else if (request.url?.startsWith('/repos/public/demo/branches?')) response.end(JSON.stringify([{ name: 'main' }, { name: 'release' }]))
    else { response.statusCode = 404; response.end('{}') }
  })
  await new Promise(resolve => github.listen(0, '127.0.0.1', resolve))
  const githubURL = 'http://127.0.0.1:' + github.address().port
  sql('CREATE DATABASE ' + db)
  created = true
  const migrate = spawnSync('go', ['run', './cmd/migrate'], {
    cwd: backend, env: { ...process.env, GOCACHE: resolve(root, '.gocache'), DATABASE_URL: url }, encoding: 'utf8'
  })
  if (migrate.status !== 0) throw new Error(migrate.stderr)
  api = spawn('go', ['run', './cmd/api'], {
    cwd: backend,
    env: { ...process.env, GOCACHE: resolve(root, '.gocache'), DATABASE_URL: url, API_ADDR: '127.0.0.1:' + apiPort, WEB_ORIGIN: origin, GITHUB_API_BASE_URL: githubURL },
    stdio: ['ignore', 'ignore', 'pipe']
  })
  api.stderr.on('data', chunk => { apiError += chunk.toString() })
  vite = spawn(process.execPath, ['node_modules/vite/bin/vite.js', '--host', 'localhost', '--port', String(webPort), '--strictPort'], {
    cwd: web, env: { ...process.env, API_PROXY_TARGET: 'http://127.0.0.1:' + apiPort },
    stdio: 'ignore'
  })
  try { await ready('http://127.0.0.1:' + apiPort + '/api/v1/health') } catch (error) { throw new Error(error.message + '\n' + apiError) }
  await ready(origin)
  browser = await chromium.launch({ executablePath: chrome, headless: true })
  const page = await browser.newPage()
  const email = 'owner-' + randomBytes(4).toString('hex') + '@example.invalid'
  await page.goto(origin)
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill('A safe test password 123!')
  await page.getByRole('button', { name: 'Create account' }).click()
  await page.getByRole('heading', { name: 'Welcome back' }).waitFor()
  await page.getByLabel('Password').fill('A safe test password 123!')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await page.getByRole('heading', { name: 'Your workspace overview' }).waitFor()
  await page.getByLabel('New workspace name').fill('Test workspace')
  await page.getByRole('button', { name: 'Create workspace' }).click()
  await page.getByRole('button', { name: 'Test workspace' }).waitFor()
  await page.getByLabel('Project name').fill('Test project')
  await page.getByRole('button', { name: 'Create project' }).last().click()
  await page.getByRole('button', { name: 'Test project' }).waitFor()
  await page.getByRole('button', { name: 'Test project' }).click()
  await page.getByLabel('Owner/repository').fill('public/demo')
  await page.getByRole('button', { name: 'Find repositories' }).click()
  await page.getByRole('button', { name: 'Load branches' }).click()
  await page.getByLabel('Deployment branch').selectOption('release')
  await page.getByRole('button', { name: 'Connect repository' }).click()
  await page.locator('.github-connection strong').getByText('public/demo').waitFor()
  await page.reload()
  await page.getByRole('heading', { name: 'Projects', exact: true }).waitFor()
  await page.locator('.sidebar nav').getByRole('link', { name: 'Projects' }).click()
  await page.getByRole('button', { name: 'Test project' }).click()
  await page.locator('.github-connection strong').getByText('public/demo').waitFor()
  await page.getByRole('button', { name: 'Disconnect repository' }).click()
  await page.getByText('No repository connected to this project.').waitFor()
  console.log('Phase 3 browser workflow passed')
} finally {
  if (browser) await browser.close()
  if (vite?.pid) spawnSync('taskkill', ['/PID', String(vite.pid), '/T', '/F'], { stdio: 'ignore' })
  if (api?.pid) spawnSync('taskkill', ['/PID', String(api.pid), '/T', '/F'], { stdio: 'ignore' })
  vite?.kill()
  vite?.unref()
  api?.kill()
  api?.unref()
  api?.stderr?.destroy()
  if (github) { github.closeAllConnections(); await new Promise(resolve => github.close(resolve)) }
  await delay(1000)
  if (created) sql('DROP DATABASE ' + db + ' WITH (FORCE)')
}
