// node --test tests/admin-auth.mjs
// Disposable local account files only. No listener or game process is started.
import test from 'node:test'
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { chmod, lstat, mkdir, mkdtemp, readFile, readdir, realpath, rm, symlink, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { basename, dirname, join } from 'node:path'
import { AdminAuth } from '../desktop/admin-auth.mjs'

const secret = () => randomBytes(32).toString('base64url')
const username = 'Admin_01'
const status = code => err => err.status === code
const read = path => readFile(path, 'utf8')

async function fixture(t) {
  const root = await realpath(tmpdir())
  const home = await mkdtemp(join(root, 'journey-admin-auth-'))
  const file = join(home, 'private', 'account.json')
  t.after(async () => {
    const actual = await realpath(home)
    assert.equal(actual, home)
    assert.equal(dirname(actual), root)
    assert.match(basename(actual), /^journey-admin-auth-[a-z0-9]+$/i)
    await rm(actual, { recursive: true, maxRetries: 3 })
  })
  return { file, auth: new AdminAuth(file), password: secret() }
}

test('local initialization is one-time and atomic even across two managers', async t => {
  const { auth, file, password } = await fixture(t)
  const other = new AdminAuth(file)
  assert.equal(await auth.available(), false)
  await assert.rejects(auth.login(username, password), status(401))
  assert.equal(await auth.available(), false)
  const results = await Promise.allSettled([auth.create(username, password), other.create(username, password)])
  assert.equal(results.filter(r => r.status === 'fulfilled').length, 1)
  assert.equal(results.find(r => r.status === 'rejected').reason.status, 409)
  const contents = await read(file)
  assert.equal(await other.available(), true)
  assert.equal(contents.includes(password), false)
  assert.deepEqual(await readdir(dirname(file)), [basename(file)])
  if (process.platform !== 'win32') {
    assert.equal((await lstat(file)).mode & 0o777, 0o600)
    assert.equal((await lstat(dirname(file))).mode & 0o777, 0o700)
  }
  await assert.rejects(auth.create('Other', secret()), status(409))
  assert.equal((await read(file)) === contents, true)
  const badName = await auth.login('Other', password).catch(e => e)
  const badPass = await auth.login(username, secret()).catch(e => e)
  assert.equal(badName.status, 401)
  assert.equal(badPass.status, 401)
  assert.equal(badName.message, badPass.message)
  assert.equal(badName.message.includes(password), false)
  const result = await other.login(username.toUpperCase(), password)
  assert.equal(result.username, username)
  assert.match(result.token, /^[a-zA-Z0-9_-]{43}$/)
  assert.equal(auth.verify(result.token), false)
  assert.equal(other.verify(result.token), true)
  assert.equal((await read(file)).includes(result.token), false)
  assert.equal(JSON.stringify(other).includes(result.token), false)
})

test('ASCII account bounds, full Unicode code points and untrimmed passwords', async t => {
  const { auth, password } = await fixture(t)
  for (const name of [null, 123, 'ab', 'A'.repeat(33), '中abc', 'abc\n', 'abc-', 'abc '])
    await assert.rejects(auth.create(name, password), status(400))
  for (const value of [undefined, [], ' '.repeat(13), '😺'.repeat(11), '😺'.repeat(129), '\ud800' + password])
    await assert.rejects(auth.create(username, value), status(400))
  const name = 'a'.repeat(32), first = ' ' + '😺'.repeat(10) + ' ', second = '😺'.repeat(128)
  await auth.create(name, first)
  await assert.rejects(auth.login(name, first.trim()), status(401))
  const { token } = await auth.login(name, first)
  await auth.change(token, first, second)
  assert.equal((await auth.login(name, second)).username, name)
})

test('logout, explicit clear and eight-hour hard expiry never refresh on use', async t => {
  const { auth, password } = await fixture(t)
  await auth.create(username, password)
  t.mock.timers.enable({ apis: ['Date'], now: Date.now() })
  for (const value of [null, {}, 'bad', secret()]) {
    assert.equal(auth.verify(value), false)
    assert.equal(auth.logout(value), false)
  }
  const login = async () => (await auth.login(username, password)).token
  const a = await login(), b = await login()
  assert.notEqual(a, b)
  assert.equal(auth.logout(a), true)
  assert.equal(auth.verify(a), false)
  assert.equal(auth.verify(b), true)
  t.mock.timers.tick(8 * 60 * 60 * 1000 - 1)
  assert.equal(auth.verify(b), true)
  t.mock.timers.tick(1)
  assert.equal(auth.verify(b), false)
  const c = await login()
  const inflight = login()
  auth.clear()
  assert.equal(auth.verify(c), false)
  await assert.rejects(inflight, status(401))
})

test('password change requires current credentials and invalidates all existing sessions', async t => {
  const { auth, file, password } = await fixture(t)
  await auth.create(username, password)
  const other = new AdminAuth(file), next = secret()
  const a = await auth.login(username, password), b = await auth.login(username, password)
  const c = await other.login(username, password)
  const before = await read(file)
  await assert.rejects(auth.change(secret(), password, next), status(401))
  await assert.rejects(auth.change(a.token, password, 'short'), status(400))
  await assert.rejects(auth.change(a.token, secret(), next), status(403))
  assert.equal(before === await read(file), true)
  assert.equal(auth.verify(a.token), true)
  const change = auth.change(a.token, password, next)
  await assert.rejects(auth.change(b.token, password, secret()), status(409))
  await assert.rejects(auth.login(username, password), status(409))
  await change
  assert.equal(auth.verify(a.token), false)
  assert.equal(auth.verify(b.token), false)
  assert.equal(other.verify(c.token), false)
  const after = await read(file)
  assert.notEqual(JSON.parse(before).salt, JSON.parse(after).salt)
  assert.equal(after.includes(next), false)
  assert.deepEqual(await readdir(dirname(file)), [basename(file)])
  await assert.rejects(auth.login(username, password), status(401))
  const loggedIn = await auth.login(username, next)
  assert.equal(loggedIn.username, username)
  assert.equal(auth.verify(loggedIn.token), true)
})

test('logout cancels a pending change and concurrent managers cannot both commit', async t => {
  const { auth, file, password } = await fixture(t)
  await auth.create(username, password)
  const { token } = await auth.login(username, password)
  const change = auth.change(token, password, secret())
  auth.logout(token)
  await assert.rejects(change, status(401))
  const second = new AdminAuth(file)
  const a = await auth.login(username, password), b = await second.login(username, password)
  const updates = [secret(), secret()]
  const results = await Promise.allSettled([
    auth.change(a.token, password, updates[0]), second.change(b.token, password, updates[1])
  ])
  const winner = results.findIndex(r => r.status === 'fulfilled')
  assert.notEqual(winner, -1)
  assert.equal(results[1 - winner].status, 'rejected')
  assert.ok([401, 409].includes(results[1 - winner].reason.status))
  assert.equal((await second.login(username, updates[winner])).username, username)
  assert.equal(auth.verify(a.token), false)
  assert.equal(second.verify(b.token), false)
})

test('malformed, inaccessible or replaced credentials fail closed and are never overwritten', async t => {
  const { auth, file, password } = await fixture(t)
  await auth.create(username, password)
  const { token } = await auth.login(username, password)
  const initial = JSON.parse(await read(file))
  for (const raw of ['{', ' '.repeat(2050), JSON.stringify({ ...initial, version: 2 }),
    JSON.stringify({ ...initial, hash: 'bad' }), JSON.stringify({ ...initial, salt: 'bad' })]) {
    await writeFile(file, raw)
    assert.equal(auth.verify(token), false)
    await assert.rejects(auth.available(), status(403))
    await assert.rejects(auth.login(username, password), status(403))
    await assert.rejects(auth.create(username, password), status(403))
    assert.equal((await read(file)) === raw, true)
  }
  if (process.platform !== 'win32') {
    await writeFile(file, JSON.stringify(initial))
    await chmod(file, 0o644)
    await assert.rejects(auth.available(), status(403))
    await rm(file)
    await symlink('absent', file)
    await assert.rejects(auth.available(), status(403))
  }
  await rm(file)
  await mkdir(file)
  await assert.rejects(auth.available(), status(403))
})

test('bounded concurrent password work and oldest-session eviction', async t => {
  const { auth, password } = await fixture(t)
  await auth.create(username, password)
  const login = () => auth.login(username, password)
  const settled = await Promise.allSettled(Array.from({ length: 6 }, login))
  assert.ok(settled.some(r => r.status === 'fulfilled'))
  assert.ok(settled.some(r => r.status === 'rejected' && r.reason.status === 429))
  auth.clear()
  const sessions = []
  for (let i = 0; i < 17; i++) sessions.push((await login()).token)
  assert.equal(auth.verify(sessions[0]), false)
  assert.ok(sessions.slice(1).every(token => auth.verify(token)))
})
