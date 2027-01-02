// node --test tests/admin-web.mjs
// Simulate the TLS terminator with Host and Origin. The only network
// destination is the disposable fixture's 127.0.0.1 HTTP listener.
import test from 'node:test'
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { createServer, request } from 'node:http'
import { mkdtemp, realpath, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { basename, dirname, join } from 'node:path'
import { AdminAuth } from '../desktop/admin-auth.mjs'
import { RemoteConsole } from '../desktop/remote-console.mjs'

const loopback = '127.0.0.1'
const adminOrigin = 'https://journey.invalid:19443'
const registerOrigin = 'https://journey.invalid:19444'
const secret = () => randomBytes(32).toString('base64url')
const action = { name: 'state', args: {} }

async function port() {
  const server = createServer()
  await new Promise((resolve, reject) => server.once('error', reject).listen(0, loopback, resolve))
  const { port } = server.address()
  await new Promise(resolve => server.close(resolve))
  return port
}

async function fixture(t, { initialized = true } = {}) {
  const root = await realpath(tmpdir())
  const home = await mkdtemp(join(root, 'journey-admin-web-'))
  const adminAccountPath = join(home, 'admin.json')
  const accounts = join(home, 'accounts.json')
  const account = { username: 'Web_Admin', password: secret() }
  const localAuth = new AdminAuth(adminAccountPath)
  const calls = []
  const remote = new RemoteConsole({
    home, webAdmin: true, adminAccountPath, isInstance: () => true, perform: fn => fn(),
    desktop(name, args) { calls.push({ name, args }); return 'authenticated' },
    status: () => ({ running: false })
  })
  t.after(async () => {
    await remote.close()
    const actual = await realpath(home)
    assert.equal(actual, home)
    assert.equal(dirname(actual), root)
    assert.match(basename(actual), /^journey-admin-web-[a-z0-9]+$/i)
    await rm(actual, { recursive: true, maxRetries: 3 })
  })
  if (initialized) await localAuth.create(account.username, account.password)
  const registerPort = await port()
  let adminPort = await port()
  while (adminPort === registerPort) adminPort = await port()
  const settings = { adminOrigin, registerOrigin, adminPort, registerPort }
  const start = () => remote.setup('local', settings, accounts)
  await remote.setup('local', settings, accounts, { offline: true })
  const { key } = await remote.rotateAdminKey()
  await remote.close()
  const { localAdminUrl } = await start()

  async function post(route, body, expected = 200, options = {}) {
    const { token, player, local, origin = player ? registerOrigin : local ? localAdminUrl : adminOrigin } = options
    const host = new URL(player ? registerOrigin : local ? localAdminUrl : adminOrigin).host
    const headers = { Host: host, 'Content-Type': 'application/json; charset=utf-8', ...options.headers }
    if (origin !== null) headers.Origin = origin
    if (token) headers.Authorization = 'Bearer ' + token
    const response = await new Promise((resolve, reject) => {
      const req = request({ hostname: loopback, port: player ? registerPort : adminPort, method: 'POST',
        path: '/api/' + route, headers, agent: false, signal: AbortSignal.timeout(10000) }, resolve)
      req.on('error', reject)
      req.end(JSON.stringify(body))
    })
    const chunks = []
    for await (const part of response) chunks.push(part)
    const status = response.statusCode
    assert.ok([expected].flat().includes(status), route + ' returned HTTP ' + status + ', expected ' + expected)
    assert.equal(response.headers['cache-control'], 'no-store')
    assert.equal(response.headers['set-cookie'], undefined)
    assert.equal(response.headers['access-control-allow-origin'], undefined)
    const data = JSON.parse(Buffer.concat(chunks).toString('utf8'))
    if (status >= 400) {
      assert.deepEqual(Object.keys(data), ['error'])
      assert.equal(typeof data.error, 'string')
      for (const value of [key, token, body.password, body.newPassword, body.currentPassword])
        if (value) assert.equal(data.error.includes(value), false)
    }
    return { status, data }
  }

  async function login(credentials = account) {
    const { data } = await post('admin/login', credentials)
    assert.deepEqual(Object.keys(data).sort(), ['token', 'username'])
    assert.equal(data.username, account.username)
    assert.equal(typeof data.token === 'string' && /^[A-Za-z0-9_-]{43}$/.test(data.token), true)
    return data.token
  }
  const desktop = (token, status = 200, options = {}) => post('desktop', action, status, { token, ...options })
  return { account, localAuth, remote, start, calls, key, post, login, desktop, localAdminUrl }
}

test('only the local initializer can create an administrator', async t => {
  const { account, localAuth, post, key } = await fixture(t, { initialized: false })
  await post('admin/login', account, [401, 403])
  for (const path of ['admin/create', 'admin/setup', 'admin/register']) {
    await post(path, account, [401, 403, 404])
    await post(path, account, 404, { local: true, token: key })
  }
  const change = { currentPassword: key, newPassword: account.password }
  await post('admin/password', change, [401, 403], { local: true, token: key })
  assert.equal(await localAuth.available(), false)
})

test('nonstandard HTTPS origins, roles, method paths and loopback-only legacy key are isolated', async t => {
  const { account, calls, key, post, login, desktop, localAdminUrl } = await fixture(t)
  for (const origin of [null, 'null', 'https://journey.invalid', 'https://other.invalid:19443', registerOrigin, localAdminUrl])
    await post('admin/login', account, 403, { origin })
  for (const Host of ['journey.invalid', 'other.invalid:19443', new URL(registerOrigin).host, new URL(localAdminUrl).host])
    await post('admin/login', account, 403, { headers: { Host } })
  await post('admin/login', account, 415, { headers: { 'Content-Type': 'text/plain' } })
  await post('admin/login', { ...account, password: 'a'.repeat(5000) }, 413)
  await desktop(undefined, 401)
  await desktop(secret(), 401)
  await desktop(key, [401, 403])
  await desktop(key, [401, 403], { origin: localAdminUrl })
  await desktop(key, [401, 403], { local: true, origin: adminOrigin })
  await desktop(key, [401, 403], { headers: {
    'X-Forwarded-Host': new URL(localAdminUrl).host, 'X-Forwarded-For': loopback, 'X-Forwarded-Proto': 'http'
  } })
  const token = await login()
  await desktop(token, 403, { origin: registerOrigin })
  for (const path of ['admin/login', 'admin/logout', 'admin/password', 'desktop', 'state'])
    await post(path, {}, 404, { player: true, token })
  for (const path of ['account/login', 'register']) await post(path, {}, 404, { token })
  assert.equal(calls.length, 0)
  assert.equal((await desktop(token)).data.value, 'authenticated')
  assert.equal((await desktop(key, 200, { local: true })).data.value, 'authenticated')
  assert.deepEqual(calls, [action, action])
  await post('admin/password', { currentPassword: account.password, newPassword: secret() },
    [401, 403], { local: true, token: key })
  await desktop(token)
})

test('password change requires the current password and invalidates every active login', async t => {
  const { account, login, desktop, post } = await fixture(t)
  const first = await login(), second = await login({ ...account, username: account.username.toLowerCase() })
  assert.equal(first === second, false)
  const update = { currentPassword: account.password, newPassword: secret() }
  await post('admin/password', update, 401)
  await post('admin/password', update, 403, { token: first, origin: registerOrigin })
  await post('admin/password', { ...update, newPassword: 'short' }, 400, { token: first })
  await post('admin/password', { ...update, currentPassword: secret() }, 403, { token: first })
  await desktop(first)
  await desktop(second)
  const changed = await post('admin/password', update, 200, { token: first })
  assert.deepEqual(changed.data, { ok: true })
  await desktop(first, 401)
  await desktop(second, 401)
  await post('admin/password', update, 401, { token: first })
  await post('admin/login', account, 401)
  await desktop(await login({ ...account, password: update.newPassword }))
})

test('logout revokes only the chosen session and restarting clears the rest', async t => {
  const { login, desktop, post, remote, start } = await fixture(t)
  const first = await login(), second = await login()
  await post('admin/logout', {}, 401)
  await post('admin/logout', {}, 403, { token: first, origin: registerOrigin })
  await desktop(first)
  await post('admin/logout', {}, 200, { token: first })
  await desktop(first, 401)
  await desktop(second)
  await remote.close()
  await start()
  await desktop(second, 401)
  await desktop(await login())
})

test('login errors are generic and throttling ignores forwarded addresses', async t => {
  const { account, post, login, desktop } = await fixture(t)
  const active = await login()
  const failed = await post('admin/login', { ...account, password: secret() }, 401)
  const unknown = await post('admin/login', { ...account, username: 'Other_Admin' }, 401)
  assert.deepEqual(failed.data, unknown.data)
  let limited = false
  for (let i = 1; i <= 45; i++) {
    const username = i % 2 ? account.username.toUpperCase() : account.username.toLowerCase()
    const result = await post('admin/login', { username, password: secret() }, [401, 429],
      { headers: { 'X-Forwarded-For': '192.0.2.' + i } })
    if (result.status === 429) { limited = true; break }
  }
  assert.equal(limited, true)
  await desktop(active)
})
