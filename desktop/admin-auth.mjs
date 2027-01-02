// Only the local initializer calls create(). HTTP handlers can authenticate
// against an existing file, but a missing or damaged file grants no access.
import { createHash, randomBytes, randomUUID, scrypt, timingSafeEqual } from 'node:crypto'
import { constants, lstatSync, renameSync } from 'node:fs'
import { link, lstat, mkdir, open, rmdir, unlink } from 'node:fs/promises'
import { dirname, resolve } from 'node:path'
import { promisify } from 'node:util'

const derive = promisify(scrypt)
const digest = token => createHash('sha256').update(token).digest('hex')
const usernameOK = value => typeof value === 'string' && /^[A-Za-z0-9_]{3,32}$/.test(value)
const tokenOK = value => typeof value === 'string' && /^[A-Za-z0-9_-]{43}$/.test(value)
const lifetime = 8 * 60 * 60 * 1000
const maxSessions = 16
const error = (status, message) => Object.assign(new Error(message), { status })
const invalid = () => error(401, '管理员账号或密码错误')
const expired = () => error(401, '管理会话已失效，请重新登录')
const inaccessible = () => error(403, '管理员账号文件不可用，请在服务器本机检查')
const conflict = () => error(409, '管理员密码正在修改，请稍后重试')
let pending = 0

function passwordOK(value) {
  if (typeof value !== 'string' || value.length > 256 || !value.isWellFormed() || !/\S/u.test(value)) return false
  const length = [...value].length
  return length >= 12 && length <= 128
}

function checkNewPassword(password) {
  if (!passwordOK(password)) throw error(400, '管理员密码需为 12 至 128 个字符，不能全为空白')
}

// v1 has fixed work factors and a 32 MiB working set per job. No client or
// on-disk field can increase the amount of memory allocated by scrypt.
async function passwordWork(password, salt, expected) {
  if (pending >= 2) throw error(429, '管理员认证繁忙，请稍后重试')
  const input = Buffer.from(password, 'utf8')
  let output
  pending++
  try {
    output = await derive(input, salt, 32, { N: 32768, r: 8, p: 3, maxmem: 64 * 1024 * 1024 })
    return expected ? timingSafeEqual(output, expected) : output.toString('base64url')
  } finally {
    input.fill(0)
    output?.fill(0)
    pending--
  }
}

async function newAccount(username, password) {
  const salt = randomBytes(16)
  return { version: 1, username, salt: salt.toString('base64url'), hash: await passwordWork(password, salt) }
}

function decode(value, size) {
  if (typeof value !== 'string') throw inaccessible()
  const bytes = Buffer.from(value, 'base64url')
  if (bytes.length !== size || bytes.toString('base64url') !== value) throw inaccessible()
  return bytes
}

function revision(info) {
  if (!info.isFile() || info.size > 2048n || (process.platform !== 'win32' && (info.mode & 0o077n) !== 0n))
    throw inaccessible()
  return [info.dev, info.ino, info.size, info.ctimeNs, info.mtimeNs].join(':')
}

function unchanged(file, expected) {
  try { return revision(lstatSync(file, { bigint: true })) === expected }
  catch { return false }
}

async function readAccount(file) {
  let info
  try { info = await lstat(file, { bigint: true }) }
  catch (err) {
    if (err.code === 'ENOENT') return null
    throw inaccessible()
  }
  try {
    const id = revision(info)
    const flags = constants.O_RDONLY | (constants.O_NOFOLLOW ?? 0) | (constants.O_NONBLOCK ?? 0)
    const handle = await open(file, flags)
    try {
      if (revision(await handle.stat({ bigint: true })) !== id) throw inaccessible()
      const data = JSON.parse(await handle.readFile('utf8'))
      if (data.version !== 1 || !usernameOK(data.username)) throw inaccessible()
      return { id, username: data.username, salt: decode(data.salt, 16), hash: decode(data.hash, 32) }
    } finally { await handle.close() }
  } catch { throw inaccessible() }
}

async function save(file, data, authorize) {
  const temp = file + '.' + randomUUID() + '.tmp'
  const lock = file + '.lock'
  let staged = false, locked = false
  try {
    await mkdir(dirname(file), { recursive: true, mode: 0o700 })
    const handle = await open(temp, 'wx', 0o600)
    staged = true
    try {
      await handle.writeFile(JSON.stringify(data))
      await handle.sync()
    } finally { await handle.close() }
    if (!authorize) {
      // Publishing by link never replaces an existing file, even if another
      // local initializer wins the race after the original existence check.
      await link(temp, file)
      return
    }
    // Competing managers must check the original session's file revision
    // while holding the commit lock. Do not yield between check and rename.
    await mkdir(lock, { mode: 0o700 })
    locked = true
    if (!authorize()) throw expired()
    renameSync(temp, file)
    staged = false
  } catch (err) {
    if (err.status === 401) throw err
    if (err.code === 'EEXIST') throw authorize ? conflict() : error(409, '管理员账号已存在')
    throw inaccessible()
  } finally {
    if (locked) await rmdir(lock).catch(() => {})
    if (staged) await unlink(temp).catch(() => {})
  }
}

const expiredAt = session => Date.now() >= session.until || performance.now() >= session.deadline

export class AdminAuth {
  #file
  #sessions = new Map()
  #generation = 0
  #changing = false

  constructor(filePath) {
    this.#file = resolve(filePath)
  }

  async available() {
    return (await readAccount(this.#file)) !== null
  }

  async create(username, password) {
    if (!usernameOK(username)) throw error(400, '管理员账号需为 3 至 32 位英文字母、数字或下划线')
    checkNewPassword(password)
    if (await this.available()) throw error(409, '管理员账号已存在')
    await save(this.#file, await newAccount(username, password))
    this.clear()
    return { username }
  }

  async login(username, password) {
    if (!usernameOK(username) || !passwordOK(password)) throw invalid()
    if (this.#changing) throw conflict()
    const generation = this.#generation
    const account = await readAccount(this.#file)
    if (!account) throw invalid()
    const valid = await passwordWork(password, account.salt, account.hash)
    if (!valid || username.toLowerCase() !== account.username.toLowerCase()) throw invalid()
    if (generation !== this.#generation || this.#changing || !unchanged(this.#file, account.id)) throw expired()
    for (const [key, session] of this.#sessions) if (expiredAt(session)) this.#sessions.delete(key)
    if (this.#sessions.size >= maxSessions) this.#sessions.delete(this.#sessions.keys().next().value)
    const token = randomBytes(32).toString('base64url')
    this.#sessions.set(digest(token), {
      id: account.id, until: Date.now() + lifetime, deadline: performance.now() + lifetime
    })
    return { token, username: account.username }
  }

  verify(token) {
    if (!tokenOK(token)) return false
    const key = digest(token)
    const session = this.#sessions.get(key)
    if (!session) return false
    if (expiredAt(session) || !unchanged(this.#file, session.id)) {
      this.#sessions.delete(key)
      return false
    }
    return true
  }

  logout(token) {
    return tokenOK(token) && this.#sessions.delete(digest(token))
  }

  clear() {
    this.#generation++
    this.#sessions.clear()
  }

  async change(token, currentPassword, newPassword) {
    if (!this.verify(token)) throw expired()
    if (this.#changing) throw conflict()
    checkNewPassword(newPassword)
    this.#changing = true
    try {
      const account = await readAccount(this.#file)
      if (!account || !this.verify(token)) throw expired()
      if (!passwordOK(currentPassword) || !await passwordWork(currentPassword, account.salt, account.hash))
        throw error(403, '当前管理员密码错误')
      const updated = await newAccount(account.username, newPassword)
      await save(this.#file, updated, () => this.verify(token))
      this.clear()
    } finally { this.#changing = false }
  }
}
