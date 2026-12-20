import { spawn, spawnSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { chromium } from 'playwright-core'

const root = resolve(import.meta.dirname, '../..')
const backend = resolve(root, 'backend')
const web = resolve(root, 'web')
const psql = 'C:/Program Files/PostgreSQL/18/bin/psql.exe'
const chrome = 'C:/Program Files/Google/Chrome/Application/chrome.exe'
const db = 'deployflow_ui_test_' + randomBytes(6).toString('hex')
const admin = 'postgresql://postgres@127.0.0.1:5432/postgres?sslmode=disable'
const url = 'postgresql://postgres@127.0.0.1:5432/' + db + '?sslmode=disable'
const origin = 'http://localhost:5174'
let api
let vite
let browser
let created = false

function sql(command) {
  const result = spawnSync(psql, [admin, '-w', '-v', 'ON_ERROR_STOP=1', '-c', command], { encoding: 'utf8', timeout: 10000 })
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
  sql('CREATE DATABASE ' + db)
  created = true
  const migrate = spawnSync('go', ['run', './cmd/migrate'], {
    cwd: backend, env: { ...process.env, DATABASE_URL: url }, encoding: 'utf8'
  })
  if (migrate.status !== 0) throw new Error(migrate.stderr)
  api = spawn('go', ['run', './cmd/api'], {
    cwd: backend,
    env: { ...process.env, DATABASE_URL: url, API_ADDR: '127.0.0.1:18080', WEB_ORIGIN: origin },
    stdio: 'ignore'
  })
  vite = spawn(process.execPath, ['node_modules/vite/bin/vite.js', '--host', 'localhost', '--port', '5174', '--strictPort'], {
    cwd: web, env: { ...process.env, API_PROXY_TARGET: 'http://127.0.0.1:18080' },
    stdio: 'ignore'
  })
  await ready('http://127.0.0.1:18080/api/v1/health')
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
  await page.getByLabel('Rename selected project').fill('Renamed project')
  await page.getByRole('button', { name: 'Save project name' }).click()
  await page.getByRole('button', { name: 'Renamed project' }).waitFor()
  await page.getByLabel('New environment').fill('production')
  await page.getByRole('button', { name: 'Add environment' }).click()
  await page.getByRole('button', { name: 'production' }).waitFor()
  await page.getByRole('button', { name: 'production' }).click()
  await page.getByLabel('Rename selected environment').fill('production-east')
  await page.getByRole('button', { name: 'Save environment name' }).click()
  await page.getByRole('button', { name: 'production-east' }).waitFor()
  const memberEmail = 'member-' + randomBytes(4).toString('hex') + '@example.invalid'
  const signupResponse = await page.request.post(origin + '/api/v1/auth/signup', {
    data: { email: memberEmail, password: 'A safe second password 123!' }
  })
  if (signupResponse.status() !== 202) throw new Error('Second account signup failed')
  await page.locator('.sidebar nav').getByRole('link', { name: 'Members' }).click()
  await page.getByLabel('Existing account email').fill(memberEmail)
  await page.getByRole('button', { name: 'Add member' }).click()
  await page.getByText(memberEmail).waitFor()
  await page.reload()
  await page.getByRole('heading', { name: 'Members', exact: true }).waitFor()
  await page.locator('.sidebar nav').getByRole('link', { name: 'Projects' }).click()
  await page.getByRole('button', { name: 'Renamed project' }).waitFor()
  console.log('Phase 2 browser workflow passed')
} finally {
  if (browser) await Promise.race([browser.close(), delay(5000)])
  if (vite?.pid) spawnSync('taskkill', ['/PID', String(vite.pid), '/T', '/F'], { stdio: 'ignore', timeout: 5000 })
  if (api?.pid) spawnSync('taskkill', ['/PID', String(api.pid), '/T', '/F'], { stdio: 'ignore', timeout: 5000 })
  api?.stderr?.destroy()
  api?.unref()
  await delay(1000)
  if (created) sql('DROP DATABASE ' + db + ' WITH (FORCE)')
}
