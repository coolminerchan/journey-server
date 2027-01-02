// node --test tests/registration.mjs
// All listeners and world data belong to this disposable local fixture.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createHash, randomBytes } from 'node:crypto'
import { mkdtemp, readFile, realpath, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { basename, dirname, join } from 'node:path'
import { RemoteConsole, remoteSettings } from '../desktop/remote-console.mjs'
import { checkPassword, createPassword } from '../desktop/account-password.mjs'
import { credentialMatches, validateConnectionKey } from '../desktop/connection-key.mjs'
import { syncCodes } from '../desktop/direct-admin.mjs'
import { decodeCode } from '../desktop/direct-code.mjs'
import { program, resource } from '../desktop/android-channel.mjs'

const secret = () => randomBytes(32).toString('base64url')
const digest = bytes => createHash('sha256').update(bytes).digest('hex')
const read = async path => JSON.parse(await readFile(path, 'utf8'))
const write = (path, data) => writeFile(path, JSON.stringify(data), { mode: 0o600 })
const registration = (username = 'Example_1', password = ' Example_1 ') => ({ username, password, request: secret() })
const login = ({ username, password }, platform = 'web') => ({ username, password, platform })
const native = { Origin: null, 'Content-Type': 'application/json; charset=utf-8' }

async function port() {
  const socket = createServer()
  await new Promise((resolve, reject) => socket.once('error', reject).listen(0, '127.0.0.1', resolve))
  const { port } = socket.address()
  await new Promise(resolve => socket.close(resolve))
  return port
}

async function fixture(t, { webAdmin = false, legacy, offline = false, ...options } = {}) {
  const root = await realpath(tmpdir())
  const home = await mkdtemp(join(root, 'journey-register-'))
  const accountsPath = join(home, 'accounts.json')
  const registry = join(home, 'registry.json')
  const server = { name: '本机测试', api: 'https://game.invalid', dispatch: 'https://dispatch.invalid',
    gateway: 'game.invalid:18000', public_key: randomBytes(32).toString('base64') }
  function plan(profile) {
    return { accountsPath, candidate: { format: 'overfield.connection.v1', server, profiles: [profile] } }
  }
  const pc = plan({ channel: 'cn-pc', client_version: '2026-10-21-14-05-50',
    resource_version: '2026-11-25-19-54-41', manifest_path: '/manifest.json' })
  const android = plan({ channel: 'cn-android', client_version: program,
    resource_version: resource, manifest_path: '/releases/cn-android/manifest.json' })
  const codes = opts => syncCodes(pc, android, opts)
  const context = {
    home, webAdmin, registryPath: () => registry,
    isInstance: id => id === 'local',
    async perform(fn) {
      if (context.busy) throw Object.assign(Error('忙碌'), { status: 409 })
      context.busy = true
      try { return await fn() } finally { context.busy = false }
    },
    prepareRegistration: () => pc,
    prepareLogin: platform => platform === 'android' ? android : pc,
    accountActive: uid => context.active?.has(uid) === true,
    active: new Set(),
    reports: [],
    report: err => context.reports.push(err.message),
    async provision(path, { uid, name, credential }) {
      assert.equal(path, accountsPath)
      if (context.preIssueFail) throw Error('temporary database error')
      const accounts = await read(path)
      const found = accounts.find(row => row.uid === uid)
      const hash = digest(Buffer.from(credential, 'base64url'))
      if (found) assert.equal(found.invite_sha256, hash)
      else await write(path, [...accounts, { uid, invite_sha256: hash }])
      context.active.add(uid)
      await codes({ nameUID: uid, name })
      context.created = (context.created || 0) + 1
      if (context.interrupt) throw Error('private server diagnostic ' + credential)
    },
    status: () => ({ running: true }),
    admin: (path, args) => ({ path, args }),
    operate: action => { context.action = action }
  }
  const remote = new RemoteConsole(context)
  t.after(async () => {
    await remote.close()
    const actual = await realpath(home)
    assert.equal(actual, home)
    assert.equal(dirname(actual), root)
    assert.match(basename(actual), /^journey-register-[a-z0-9]+$/i)
    await rm(actual, { recursive: true, maxRetries: 3 })
  })
  await write(accountsPath, [])
  if (legacy) await write(registry, legacy)
  const registerPort = await port()
  let adminPort = await port()
  while (adminPort === registerPort) adminPort = await port()
  const settings = { registerPort, adminPort, registrationEnabled: true, ...options }
  const info = await remote.setup('local', settings, accountsPath, { offline })
  return { context, remote, accountsPath, registry, codes, settings, player: info.localRegisterUrl, admin: info.localAdminUrl }
}

async function api(origin, path, data, status = 200, headers = {}) {
  const request = data === undefined ? {} : { method: 'POST', body: JSON.stringify(data),
    headers: { Origin: origin, 'Content-Type': 'application/json', ...headers } }
  if (request.headers?.Origin === null) delete request.headers.Origin
  const response = await fetch(origin + '/api/' + path, { ...request, signal: AbortSignal.timeout(5000) })
  assert.equal(response.status, status, path + ' returned HTTP ' + response.status)
  assert.equal(response.headers.get('cache-control'), 'no-store')
  return response.json()
}

test('explicit registration switch, bounded quota and different origins', () => {
  assert.equal(remoteSettings().registrationEnabled, false)
  assert.equal(remoteSettings().registrationLimit, 100)
  for (const registrationLimit of [0, -1, 1.5, '10', 10001]) assert.throws(() => remoteSettings({ registrationLimit }))
  assert.throws(() => remoteSettings({ registrationEnabled: 'true' }))
  assert.throws(() => remoteSettings({ registerOrigin: 'http://public.invalid' }))
  assert.throws(() => remoteSettings({ registerOrigin: 'https://public.invalid', adminOrigin: 'https://public.invalid' }))
})

test('Windows exposes one isolated player site, no administration or invitation endpoints', async t => {
  const { player, remote, context, admin } = await fixture(t, { registrationEnabled: false })
  assert.equal(admin, undefined)
  assert.equal(remote.servers.length, 1)
  await assert.rejects(remote.rotateAdminKey())
  for (const path of ['/', '/register.css', '/register.js']) assert.equal((await fetch(player + path)).status, 200)
  for (const path of ['/admin.html', '/panel.js', '/panel.css']) assert.equal((await fetch(player + path)).status, 404)
  for (const path of ['invites/create', 'invites/revoke', 'accounts/list', 'state', 'settings/save', 'service/start'])
    await api(player, path, {}, 404)
  assert.deepEqual(await api(player, 'registration'), { registrationEnabled: false, accepting: false })
  await api(player, 'register', registration(), 403)
  remote.setRegistration({ registrationEnabled: true, registerOrigin: 'https://signup.invalid' })
  assert.deepEqual(await api(player, 'registration'), { registrationEnabled: true, accepting: true })
  for (const data of [{ name: '小猫', request: secret() }, { username: 'abc', request: secret() },
    registration('　'), registration('abc\u0000'), registration('a<>'), registration('a_b '), registration('AA'),
    registration('abc\n'), registration('A'.repeat(25)), registration('用户名'), registration('abc', 'a'.repeat(7)),
    registration('abc', 'x'.repeat(73)), registration('abc', secret() + '\ud880'), registration('abc', []),
    registration('abc', ' \t\n  \u3000  '),
    { ...registration(), invite: secret() }, { ...registration(), uid: 1 }])
    await api(player, 'register', data, 400)
  await api(player, 'register', registration(), 403, native)
  await api(player, 'register', registration(), 403, { Origin: 'https://other.invalid' })
  await api(player, 'account/login', login(registration(), 'pc'), 403, { Origin: 'https://other.invalid' })
  await api(player, 'account/login', login(registration(), 'pc'), 403, { ...native, 'Sec-Fetch-Site': 'cross-site' })
  await api(player, 'account/login', login(registration()), 403, native)
  await api(player, 'account/login', login(registration(), 'linux'), 400, native)
  await api(player, 'register', registration(), 415, { 'Content-Type': 'text/plain' })
  await api(player, 'register', registration('x'.repeat(4096)), 413)
  assert.equal(context.created, undefined)
  await api(player, 'register', registration(), 200, { Origin: 'https://signup.invalid' })
  remote.setRegistration({ registerOrigin: 'https://new.invalid' })
  await api(player, 'register', registration(), 403, { Origin: 'https://signup.invalid' })
  await remote.close()
  assert.equal(remote.info().enabled, false)
  assert.equal(remote.info().registerOrigin, 'https://new.invalid')
})

test('registration and web login disclose no Key, clients get only validated platform-specific Keys', async t => {
  const { remote, player, accountsPath, registry, codes, context, settings } = await fixture(t, { registrationLimit: 1 })
  const body = registration('One_234567890123456789AB', ' A🦊bcdef ')
  const first = await api(player, 'register', body, 200, { 'Content-Type': 'application/json; charset=UTF-8' })
  assert.deepEqual(first, { username: body.username, uid: first.uid })
  assert.ok(Number.isInteger(first.uid))
  assert.deepEqual(await api(player, 'registration'), { registrationEnabled: true, accepting: false })
  await api(player, 'register', registration('OTHER'), 409)
  await api(player, 'register', { ...body, username: 'other' }, 403)
  await api(player, 'register', { ...body, password: secret() }, 403)
  await remote.close()
  await remote.setup('local', settings, accountsPath)
  const folded = { ...body, username: body.username.toLowerCase() }
  assert.deepEqual(await api(player, 'register', folded), first)
  const state = await remote.admin('/api/state', { query: '789ab', stage: '完成' })
  assert.equal(state.registrationUsed, 1)
  assert.equal(state.registrations[0].uid, first.uid)
  assert.equal(state.registrations[0].name, body.username)
  assert.equal(state.registrations[0].username, body.username)
  assert.equal(context.created, 1)
  remote.setRegistration({ registrationEnabled: false })
  await api(player, 'register', body, 403)
  assert.deepEqual(await api(player, 'account/login', login(folded)), first)
  const pc = await api(player, 'account/login', login(folded, 'pc'), 200, native)
  assert.deepEqual(pc, { direct: false, key: validateConnectionKey(pc.key) })
  assert.equal(pc.key.player.name, body.username.slice(0, 16))
  assert.equal(pc.key.player.uid, first.uid)
  assert.equal(pc.key.profiles[0].channel, 'cn-pc')
  assert.equal(await credentialMatches(accountsPath, first.uid, pc.key.player.access_code), true)
  context.directGateway = true
  const android = await api(player, 'account/login', login(body, 'android'), 200, native)
  assert.deepEqual(android, { direct: true, key: validateConnectionKey(android.key) })
  assert.equal(android.key.profiles[0].channel, 'cn-android')
  assert.deepEqual(android.key.player, pc.key.player)
  const { code } = await codes({ uid: first.uid, action: 'show' })
  assert.equal(decodeCode(code).origin, pc.key.server.api)
  const raw = await readFile(registry, 'utf8')
  const row = JSON.parse(raw).registrations[0]
  assert.equal(row.passwordHash.scheme, 'scrypt-v1')
  for (const value of [body.password, body.request, pc.key.player.access_code, code])
    assert.equal(raw.includes(value), false)
  for (const value of [body.password, body.request, pc.key.player.access_code, code, digest(body.request),
    row.passwordHash.hash, row.passwordHash.salt, 'passwordHash', 'scrypt-v1'])
    assert.equal(JSON.stringify(state).includes(value), false)
  await codes({ uid: first.uid, action: 'rotate', ack: true })
  assert.deepEqual(await api(player, 'account/login', login(body)), first)
  await codes({ uid: first.uid, action: 'disable', ack: true })
  await api(player, 'account/login', login(body, 'pc'), 401, native)
  remote.setRegistration({ registrationEnabled: true })
  await api(player, 'register', body, 409)
  assert.equal(context.created, 1)
})

test('wrong credentials, ban, revocation, missing account and rotation fail without writing or leaking state', async t => {
  const { context, player, accountsPath, registry } = await fixture(t)
  const body = registration('Player', ' Unicode🌞  ')
  const { uid } = await api(player, 'register', body)
  await api(player, 'register', registration('plAYER'), 409)
  const auth = login(body, 'pc')
  const deny = data => api(player, 'account/login', data, 401, native)
  const denial = await deny({ ...auth, username: 'unknown' })
  assert.deepEqual(await deny({ ...auth, password: body.password.trim() }), denial)
  context.active.delete(uid)
  assert.deepEqual(await deny(auth), denial)
  await api(player, 'register', body, 409)
  context.active.add(uid)
  const store = await read(registry)
  store.registrations[0].revoked = true
  await write(registry, store)
  assert.deepEqual(await deny(auth), denial)
  store.registrations[0].revoked = false
  await write(registry, store)
  const codeFile = accountsPath + '.codes.json'
  const codes = await read(codeFile)
  await rm(codeFile)
  assert.deepEqual(await deny(auth), denial)
  await write(codeFile, codes)
  const rotated = [{ uid, invite_sha256: digest(randomBytes(32)) }]
  await write(accountsPath, rotated)
  assert.deepEqual(await deny(auth), denial)
  await api(player, 'register', body, 409)
  assert.deepEqual(await read(accountsPath), rotated)
  await write(accountsPath, [])
  assert.deepEqual(await deny(auth), denial)
  await api(player, 'register', body, 409)
  assert.deepEqual(await read(accountsPath), [])
  assert.equal(context.created, 1)
})

test('v2 passwordless accounts keep existing Keys, never claimable via name, nonce or password', async t => {
  const old = registration('Old_Player')
  const uid = 1510000012
  const legacy = { version: 2, adminHash: '', seed: secret(), registrations: [
    { uid, id: 'd'.repeat(32), request: digest(old.request), name: old.username,
      finished: Date.now(), retryUntil: Date.now() + 60000 }
  ] }
  const { player, accountsPath, codes, context } = await fixture(t, { legacy })
  const credential = randomBytes(32)
  await write(accountsPath, [{ uid, invite_sha256: digest(credential) }])
  const current = await codes({ action: 'show', uid })
  await api(player, 'register', { name: old.username, request: old.request }, 400)
  await api(player, 'register', old, 403)
  await api(player, 'register', registration(old.username.toUpperCase()), 409)
  await api(player, 'account/login', login(old), 401)
  assert.equal(await credentialMatches(accountsPath, uid, credential.toString('base64url')), true)
  assert.equal((await codes({ action: 'show', uid })).code, current.code)
  assert.equal(context.created, undefined)
})

test('scrypt uses random salts, bounded work, Unicode code points and fixed parameters', async () => {
  const row = { uid: 1234, id: 'e'.repeat(32) }
  const password = '🦊'.repeat(72)
  const one = createPassword(password, row), two = createPassword(password, row)
  await assert.rejects(createPassword(password, row), { status: 429 })
  const [a, b] = await Promise.all([one, two])
  assert.notEqual(a.passwordHash.salt, b.passwordHash.salt)
  assert.notEqual(a.passwordHash.hash, b.passwordHash.hash)
  assert.notEqual(a.credential, b.credential)
  assert.equal(await checkPassword(password, { ...row, passwordHash: a.passwordHash }), a.credential)
  assert.equal(await checkPassword(password, { ...row, passwordHash: { ...a.passwordHash, scheme: 'custom' } }), null)
  await assert.rejects(createPassword(password + 'a', row))
  await assert.rejects(createPassword('🦊'.repeat(7), row))
})

test('interrupted writes retain their reservation, idempotent retry, expiry and administrative pause', async t => {
  const { remote, player, accountsPath, registry, context } = await fixture(t, { registrationLimit: 1 })
  const body = registration()
  context.interrupt = true
  const failure = await api(player, 'register', body, 500)
  assert.equal(JSON.stringify(failure).includes('private server diagnostic'), false)
  assert.deepEqual(context.reports, ['玩家账号操作失败，请检查当前实例'])
  await api(player, 'account/login', login(body), 401)
  const pending = await remote.admin('/api/state', { stage: '可继续' })
  assert.equal(pending.total, 1)
  await api(player, 'register', registration(), 409)
  remote.setRegistration({ registrationEnabled: false })
  await api(player, 'register', body, 403)
  remote.setRegistration({ registrationEnabled: true })
  context.interrupt = false
  const { uid } = await api(player, 'register', body)
  assert.equal(uid, pending.registrations[0].uid)
  assert.equal((await read(accountsPath)).length, 1)
  assert.equal(context.created, 1)
  const store = await read(registry)
  store.registrations[0].retryUntil = Date.now() - 1
  await write(registry, store)
  await api(player, 'register', body, 403)
})

test('a known pre-issuance interruption can resume but deleted issued accounts stay deleted', async t => {
  const { remote, player, context, accountsPath } = await fixture(t)
  const body = registration()
  context.preIssueFail = true
  await api(player, 'register', body, 500)
  const pending = await remote.admin('/api/state')
  assert.equal(pending.registrations.length, 1)
  context.preIssueFail = false
  await api(player, 'register', { ...body, password: secret() }, 403)
  const first = await api(player, 'register', body)
  assert.equal(first.uid, pending.registrations[0].uid)
  assert.equal(context.created, 1)
  context.interrupt = true
  const other = registration('pending')
  await api(player, 'register', other, 500)
  assert.equal(context.created, 2)
  const accounts = await read(accountsPath)
  await write(accountsPath, accounts.filter(item => item.uid === first.uid))
  context.interrupt = false
  await api(player, 'register', other, 409)
  assert.equal(context.created, 2)
  assert.equal((await read(accountsPath)).length, 1)
})

test('login throttle shares account casing and ignores spoofed proxy headers', async t => {
  const { player } = await fixture(t)
  const auth = login(registration('Player'), 'pc')
  for (let i = 0; i < 12; i++) await api(player, 'account/login', auth, 401, native)
  await api(player, 'account/login', { ...auth, username: 'pLAYer' }, 429,
    { ...native, 'X-Forwarded-For': '192.0.2.1' })
  await api(player, 'account/login', { ...auth, username: 'other' }, 401, native)
})

test('migration preserves assigned UIDs, forgets unused invitations and all old recovery data', async t => {
  const old = registration()
  const legacy = { version: 1, seed: secret(), adminHash: '', invites: [
    { id: 'a'.repeat(32), digest: digest(secret()), expires: Date.now() + 10000 },
    { id: 'b'.repeat(32), uid: 1510000001, name: old.username, request: digest(old.request), finished: Date.now() },
    { id: 'c'.repeat(32), uid: 1510000002, name: '待处理', request: digest(secret()), retryUntil: Date.now() + 10000 }
  ] }
  const { remote, registry, player } = await fixture(t, { legacy })
  const store = await read(registry)
  assert.equal(store.version, 2)
  assert.equal('invites' in store, false)
  assert.equal(store.registrations.length, 2)
  assert.equal(store.registrations.some(row => 'request' in row || 'digest' in row), false)
  const state = await remote.admin('/api/state', { stage: '需处理' })
  assert.equal(state.registrations[0].uid, 1510000002)
  assert.equal(state.registrationUsed, 0)
  await api(player, 'register', old, 409)
  await api(player, 'account/login', login(old), 401)
  const fresh = await api(player, 'register', registration('fresh'))
  assert.notEqual(fresh.uid, 1510000001)
})

test('Linux administration stays isolated, supports offline rotation and authenticated management only', async t => {
  const { remote, accountsPath, settings, registry, context } = await fixture(t, { webAdmin: true, offline: true })
  assert.equal(remote.servers.length, 0)
  const old = await remote.rotateAdminKey()
  const { key } = await remote.rotateAdminKey()
  assert.equal((await readFile(registry, 'utf8')).includes(key), false)
  await remote.close()
  const { localAdminUrl: admin, localRegisterUrl: player } = await remote.setup('local', settings, accountsPath)
  assert.equal(remote.servers.length, 2)
  assert.equal((await fetch(admin + '/panel.js')).status, 200)
  assert.equal((await fetch(admin + '/register.js')).status, 404)
  const auth = { Authorization: 'Bearer ' + key }
  await api(admin, 'state', {}, 401)
  await api(admin, 'state', {}, 401, { Authorization: 'Bearer ' + old.key })
  await api(admin, 'state', {}, 403, { ...auth, Origin: player })
  await api(player, 'state', {}, 404, auth)
  for (const path of ['invites/create', 'invites/revoke', 'register', 'account/login', 'update/install']) await api(admin, path, {}, 404, auth)
  for (const path of ['accounts/list', 'settings/save']) {
    await api(admin, path, {}, 401)
    assert.deepEqual(await api(admin, path, {}, 200, auth), { path: '/api/' + path, args: {} })
  }
  assert.equal((await api(admin, 'state', {}, 200, auth)).registrationUrl, player + '/')
  await api(admin, 'service/start', {}, 200, auth)
  await new Promise(resolve => setImmediate(resolve))
  assert.equal(context.action, 'start')
})

test('instance-wide registration throttle ignores forwarded headers and allows retries', async t => {
  const { player, context } = await fixture(t)
  const body = registration()
  const first = await api(player, 'register', body)
  for (let i = 1; i < 10; i++) await api(player, 'register', registration('user' + i))
  await api(player, 'register', registration('test'), 429, { 'X-Forwarded-For': '192.0.2.1' })
  assert.deepEqual(await api(player, 'register', body), first)
  assert.equal(context.created, 10)
})
