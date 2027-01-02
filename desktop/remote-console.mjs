import { createHash, randomBytes, randomInt, randomUUID, timingSafeEqual } from 'node:crypto'
import { AdminAuth } from './admin-auth.mjs'
import { createServer } from 'node:http'
import { mkdir, readFile, stat } from 'node:fs/promises'
import { join } from 'node:path'
import { atomicJSON } from './server-update-install.mjs'
import { credentialMatches, validateConnectionKey } from './connection-key.mjs'
import { checkPassword, createPassword, validPassword, validUsername } from './account-password.mjs'

const tokenPattern = /^[A-Za-z0-9_-]{43}$/
const secret = () => randomBytes(32).toString('base64url')
const digest = value => createHash('sha256').update(value).digest('hex')
const error = (status, message) => Object.assign(new Error(message), { status })
const denied = () => error(401, '账号或密码错误，或账号暂不可用')
const accountName = row => row.username?.toLowerCase()
const blocked = row => row.disabled || row.revoked || row.deleted || row.banned || row.legacy
const maxAccounts = 10000 // gateway/internal/auth/accounts.go
const maxStoreSize = 8 * 1024 * 1024
const maxHistory = 16000
const webAdminPaths = /^\/api\/(?:accounts|settings)\/[a-z][a-z0-9/-]*$/

function registrationSettings({ registrationLimit = 100, registrationEnabled = false }) {
  if (!Number.isInteger(registrationLimit) || registrationLimit < 1 || registrationLimit > maxAccounts)
    throw error(400, '自助注册总名额需要在 1 至 10000 之间')
  if (typeof registrationEnabled !== 'boolean') throw error(400, '注册开关无效')
  return { registrationLimit, registrationEnabled }
}

function validPort(port) {
  if (!Number.isInteger(port) || port < 1024 || port > 65535) throw Error('端口需要在 1024 至 65535 之间')
  return port
}

function origin(value, local) {
  if (!value) return local
  const url = new URL(value)
  if (url.href !== local + '/' && (url.protocol !== 'https:' || url.href !== url.origin + '/'))
    throw Error('远程入口需要填写 HTTPS 根地址')
  return url.origin
}

export function remoteSettings({ registerPort = 18490, adminPort = 18491, registerOrigin, adminOrigin, ...registration } = {},
  { webAdmin = true } = {}) {
  validPort(registerPort)
  registerOrigin = origin(registerOrigin, 'http://127.0.0.1:' + registerPort)
  if (!webAdmin) return { registerPort, registerOrigin, ...registrationSettings(registration) }
  validPort(adminPort)
  if (registerPort === adminPort) throw Error('玩家注册和管理面板需要用不同的端口')
  adminOrigin = origin(adminOrigin, 'http://127.0.0.1:' + adminPort)
  if (registerOrigin === adminOrigin) throw Error('玩家注册和管理面板需要用不同的地址')
  return { registerPort, adminPort, registerOrigin, adminOrigin, ...registrationSettings(registration) }
}

async function jsonBody(req, limit = 4096) {
  if (!/^application\/json(?:\s*;\s*charset\s*=\s*(?:utf-8|"utf-8"))?$/i.test(req.headers['content-type']))
    throw error(415, '请提交 JSON 表单')
  const length = Number(req.headers['content-length'] ?? 0)
  if (length > limit) throw error(413, '表单过大')
  const chunks = []
  let total = 0
  for await (const part of req) {
    total += part.length
    if (total > limit) throw error(413, '表单过大')
    chunks.push(part)
  }
  let payload
  try { payload = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(Buffer.concat(chunks))) }
  catch { throw error(400, '表单格式有误') }
  if (!payload || typeof payload !== 'object' || Array.isArray(payload)) throw error(400, '表单格式有误')
  return payload
}

function send(res, status, body, headers = {}) {
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store',
    'X-Content-Type-Options': 'nosniff', 'Referrer-Policy': 'no-referrer',
    'Content-Security-Policy': "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'",
    ...headers
  })
  res.end(typeof body === 'string' || Buffer.isBuffer(body) ? body : JSON.stringify(body))
}

export class RemoteConsole {
  constructor(context) {
    this.context = context
    this.webAdmin = context.webAdmin === true
    this.adminAuth = this.webAdmin && context.adminAccountPath ? new AdminAuth(context.adminAccountPath) : null
    this.settings = remoteSettings({}, this)
    this.servers = []
    this.attempts = new Map()
    this.job = null
  }

  setRegistration({ registerOrigin = this.settings.registerOrigin, ...values }) {
    this.settings = remoteSettings({ ...this.settings, registerOrigin,
      ...registrationSettings({ ...this.settings, ...values }) }, this)
    return this.info()
  }

  registrationStatus() {
    const { registrationEnabled, registrationLimit } = this.settings
    const accepting = registrationEnabled && this.registrationUsed < registrationLimit && this.historySize < maxHistory
    return { registrationEnabled, accepting }
  }

  async setup(config, settings, accountsPath, { offline = false } = {}) {
    if (this.servers.length) throw Error('请先关闭旧的远程入口')
    this.offline = false
    this.settings = remoteSettings(settings, this)
    this.instance = config
    this.accountsPath = accountsPath
    this.storePath = this.context.registryPath ? await this.context.registryPath(accountsPath) : join(this.context.home, 'web-registration-' + digest(accountsPath) + '.json')
    this.attempts.clear()
    const store = await this.readStore({ create: true })
    if (offline) {
      this.offline = true
      return this.info()
    }
    const paths = new URL('./remote-ui/', import.meta.url)
    const loadAssets = async (html, base) => new Map(await Promise.all([
      ['/', html, 'text/html'], ['/' + base + '.js', base + '.js', 'text/javascript'],
      ['/' + base + '.css', base + '.css', 'text/css']
    ].map(async ([route, name, type]) => [route, [type + '; charset=utf-8', await readFile(new URL(name, paths), 'utf8')]])))
    this.assets = { player: await loadAssets('register.html', 'register') }
    if (this.webAdmin) {
      this.assets.admin = await loadAssets('admin.html', 'panel')
      if (this.context.consoleAssets) await this.context.consoleAssets(this.assets.admin)
    }
    try {
      await this.listen('player', this.settings.registerPort)
      if (this.webAdmin) await this.listen('admin', this.settings.adminPort)
    } catch (err) {
      await this.close()
      throw err
    }
    this.adminHash = this.webAdmin ? store.adminHash : ''
    return this.info()
  }

  info() {
    const enabled = this.servers.length === (this.webAdmin ? 2 : 1)
    return {
      enabled, ...this.settings,
      ...(enabled ? { registerUrl: this.settings.registerOrigin + '/',
        localRegisterUrl: 'http://127.0.0.1:' + this.settings.registerPort } : {}),
      ...(enabled && this.webAdmin ? { hasAdminKey: Boolean(this.adminHash), adminUrl: this.settings.adminOrigin + '/',
        localAdminUrl: 'http://127.0.0.1:' + this.settings.adminPort } : {})
    }
  }

  updateCounters(store) {
    this.historySize = store.registrations.length
    this.registrationUsed = store.registrations.filter(row => !row.legacy).length
  }

  async saveStore(store) {
    if (Buffer.byteLength(JSON.stringify(store)) > maxStoreSize || store.registrations.length > maxHistory)
      throw error(409, '请先备份并整理注册历史')
    await atomicJSON(this.storePath, store)
    this.updateCounters(store)
  }

  async readStore({ create = false } = {}) {
    await mkdir(this.context.home, { recursive: true, mode: 0o700 })
    try {
      if ((await stat(this.storePath)).size > maxStoreSize) throw Error('注册记录文件过大')
      const store = JSON.parse(await readFile(this.storePath, 'utf8'))
      if (![1, 2].includes(store.version) || !tokenPattern.test(store.seed) ||
          typeof store.adminHash !== 'string' || (store.adminHash && !/^[0-9a-f]{64}$/.test(store.adminHash)))
        throw Error('注册记录格式无效')
      if (store.version === 1) {
        if (!Array.isArray(store.invites)) throw Error('旧注册记录格式无效')
        // Keep assigned UIDs and recovery metadata. Old invitations and their
        // retry tokens must never authorize retrieval on the new endpoint.
        const registrations = store.invites.filter(row => row.uid).map(({ id, uid, name, finished }) =>
          ({ id, uid, name, finished, retryUntil: 0, legacy: true }))
        const migrated = { version: 2, seed: store.seed, adminHash: store.adminHash, registrations }
        await this.saveStore(migrated)
        return migrated
      }
      if (!Array.isArray(store.registrations)) throw Error('注册记录格式无效')
      this.updateCounters(store)
      return store
    } catch (err) {
      if (err.code !== 'ENOENT' || !create) throw err
      const store = { version: 2, seed: secret(), adminHash: '', registrations: [] }
      await this.saveStore(store)
      return store
    }
  }

  async rotateAdminKey() {
    if (!this.webAdmin || (!this.offline && this.servers.length !== 2)) throw Error('请先启用管理入口')
    const store = await this.readStore()
    const key = secret()
    store.adminHash = digest(key)
    await this.saveStore(store)
    this.adminHash = store.adminHash
    this.adminAuth?.clear()
    return { key }
  }

  async listen(role, port) {
    const localOrigin = 'http://127.0.0.1:' + port
    const listener = createServer({ requestTimeout: role === 'admin' ? 300000 : 8000, headersTimeout: 6000, maxHeaderSize: 8192 },
      async (req, res) => {
        try {
          const publicOrigin = role === 'player' ? this.settings.registerOrigin : this.settings.adminOrigin
          const origins = new Set([localOrigin, publicOrigin])
          const hosts = new Set(Array.from(origins, value => new URL(value).host))
          if (!hosts.has(req.headers.host?.toLowerCase())) throw error(403, '请使用配置的入口地址')
          if (role === 'admin') {
            for (const value of origins) if (new URL(value).host !== req.headers.host.toLowerCase()) origins.delete(value)
          }
          await this.serve(req, res, role, origins)
        } catch (err) {
          if (!res.headersSent && !res.destroyed)
            send(res, err.status ?? 500, { error: err.status ? err.message : '服务器暂未完成该操作，请重试或查看管理端' })
          if (!err.status) this.context.report?.(role === 'player' ? Error('玩家账号操作失败，请检查当前实例') : err)
        }
      })
    listener.maxConnections = 80
    listener.keepAliveTimeout = 2500
    await new Promise((resolve, reject) => {
      listener.once('error', reject)
      listener.listen(port, '127.0.0.1', resolve)
    })
    this.servers.push(listener)
  }

  async close() {
    this.offline = false
    this.adminAuth?.clear()
    const listeners = this.servers.splice(0)
    await Promise.all(listeners.map(listener => new Promise(resolve => {
      listener.close(resolve)
      listener.closeAllConnections()
    })))
    this.adminHash = ''
    this.adminAuth?.clear()
  }

  throttle(key, max) {
    const now = Date.now()
    if (this.attempts.size > 640 && now >= (this.pruneAt || 0)) {
      for (const [name, times] of this.attempts) if (times.at(-1) <= now - 60000) this.attempts.delete(name)
      this.pruneAt = now + 60000
    }
    const recent = (this.attempts.get(key) || []).filter(at => at > now - 60000)
    if (recent.length >= max) throw error(429, '请求过多，请过一分钟再试')
    recent.push(now)
    this.attempts.set(key, recent)
  }

  async serve(req, res, role, origins) {
    const route = req.url
    const asset = req.method === 'GET' && this.assets[role].get(route)
    if (asset) return send(res, 200, asset[1], { 'Content-Type': asset[0] })
    if (role === 'player' && req.method === 'GET' && route === '/api/registration') {
      if (!this.context.isInstance(this.instance)) throw error(409, '注册入口已与当前实例断开')
      return send(res, 200, this.registrationStatus())
    }
    // No cross-site actions and no forwarded headers as authentication.
    if (req.method !== 'POST' || !route?.startsWith('/api/')) throw error(404, '页面不存在')
    const login = role === 'player' && route === '/api/account/login'
    const native = login && req.headers.origin === undefined && req.headers['sec-fetch-site'] === undefined
    if (!native && !origins.has(req.headers.origin)) throw error(403, '请使用管理端配置的入口地址')
    if (!this.context.isInstance(this.instance)) throw error(409, '远程入口已与当前实例断开')
    if (role === 'player') {
      if (login) {
        this.throttle('login', 600)
        const body = await jsonBody(req)
        if (native && body.platform === 'web') throw error(403, '请使用管理端配置的入口地址')
        return send(res, 200, await this.login(body))
      }
      if (route !== '/api/register') throw error(404, '页面不存在')
      this.throttle('registration', 120)
      const body = await jsonBody(req)
      return send(res, 200, await this.context.perform(() => this.register(body)))
    }

    if (this.adminAuth && route === '/api/admin/login') {
      this.throttle('admin-login', 40)
      const body = await jsonBody(req)
      if (Object.keys(body).some(k => k !== 'username' && k !== 'password')) throw error(400, '登录表单格式有误')
      return send(res, 200, await this.adminAuth.login(body.username, body.password))
    }
    const supplied = /^Bearer ([A-Za-z0-9_-]{43})$/.exec(req.headers.authorization ?? '')?.[1]
    const session = this.adminAuth?.verify(supplied)
    // The recovery key works exclusively on the loopback origin, even when
    // a TLS proxy connects from 127.0.0.1. Never trust forwarded headers.
    const localKey = req.headers.host === '127.0.0.1:' + this.settings.adminPort &&
      req.headers.origin === 'http://' + req.headers.host && supplied && this.adminHash &&
      timingSafeEqual(Buffer.from(digest(supplied), 'hex'), Buffer.from(this.adminHash, 'hex'))
    if (!session && !localKey) {
      this.throttle('admin-failure', 40)
      throw error(401, '请重新登录管理后台')
    }
    if (route === '/api/admin/logout') {
      if (session) this.adminAuth.logout(supplied)
      return send(res, 200, { ok: true })
    }
    if (route === '/api/admin/password') {
      if (!session) throw error(403, '请用管理员账号登录后修改密码')
      this.throttle('admin-password', 12)
      const { currentPassword, newPassword } = await jsonBody(req)
      await this.adminAuth.change(supplied, currentPassword, newPassword)
      return send(res, 200, { ok: true })
    }
    if (!localKey && !['/api/desktop', '/api/upload/archives', '/api/upload/batch'].includes(route))
      throw error(404, '页面不存在')
    if ((route === '/api/upload/archives' || route === '/api/upload/batch') && this.context.upload) {
      return send(res,200,await this.context.upload(route.split('/').pop(),req))
    }
    if (route === '/api/desktop' && this.context.desktop) {
      const {name,args} = await jsonBody(req,256 * 1024)
      return send(res,200,{value:await this.context.desktop(name,args ?? {})})
    }
    const body = await jsonBody(req)
    const result = await this.admin(route, body)
    return send(res, 200, result)
  }

  async codeRegistry() {
    const path = this.accountsPath + '.codes.json'
    let raw
    try {
      if ((await stat(path)).size > 8 * 1024 * 1024) throw Error('连接码登记文件过大')
      raw = await readFile(path, 'utf8')
    } catch (err) {
      if (err.code !== 'ENOENT') throw err
      return null
    }
    const codes = JSON.parse(raw)
    if (codes?.version !== 1 || !Array.isArray(codes.keys)) throw Error('连接码登记文件无效')
    return codes.keys
  }

  async accountActive(row, credential) {
    // A login never generates a direct code or changes an existing account.
    if (blocked(row) || !await credentialMatches(this.accountsPath, row.uid, credential)) return false
    const codes = await this.codeRegistry()
    if (!codes && row.codeBound) return false
    if (codes) {
      const found = codes.filter(item => item.uid === row.uid)
      if (found.length !== 1 || found[0].disabled !== false ||
          found[0].parent !== digest(Buffer.from(credential, 'base64url'))) return false
      row.codeBound = true
    }
    return await this.context.accountActive(row.uid) === true
  }

  async notIssued(uid) {
    const accounts = JSON.parse(await readFile(this.accountsPath, 'utf8'))
    return Array.isArray(accounts) && !accounts.some(item => item.uid === uid) &&
      !(await this.codeRegistry())?.some(item => item.uid === uid)
  }

  async registrationReady() {
    const prepared = await this.context.prepareRegistration()
    if (prepared.accountsPath !== this.accountsPath || !this.context.isInstance(this.instance))
      throw error(409, '注册入口已与当前实例断开')
  }

  async login({ username, password, platform, ...extra }) {
    if (Object.keys(extra).length || !['pc', 'android', 'web'].includes(platform)) throw error(400, '登录信息格式有误')
    if (!validUsername(username) || !validPassword(password)) throw denied()
    const name = username.toLowerCase()
    this.throttle('login:' + digest(name), 12)
    const instance = this.instance, path = this.storePath
    const snapshot = (await this.readStore()).registrations.find(item => accountName(item) === name)
    const credential = await checkPassword(password, snapshot)
    if (!credential || !snapshot.finished || snapshot.legacy) throw denied()
    // Expensive password work stays outside the mutation lock. Re-read the
    // registration under the lock in case an operator changed it meanwhile.
    return this.context.perform(async () => {
      if (instance !== this.instance || path !== this.storePath || !this.context.isInstance(instance)) throw denied()
      const row = (await this.readStore()).registrations.find(item => accountName(item) === name)
      if (!row?.finished || row.id !== snapshot.id || row.uid !== snapshot.uid ||
          row.passwordHash?.scheme !== snapshot.passwordHash.scheme || row.passwordHash.salt !== snapshot.passwordHash.salt ||
          row.passwordHash.hash !== snapshot.passwordHash.hash || !await this.accountActive(row, credential)) throw denied()
      if (platform === 'web') return { uid: row.uid, username: row.username }
      const prepared = await this.context.prepareLogin(platform)
      if (prepared.accountsPath !== this.accountsPath || !this.context.isInstance(instance)) throw denied()
      const key = validateConnectionKey({ ...prepared.candidate, player: { uid: row.uid, name: row.name, access_code: credential } })
      if (key.profiles.some(profile => profile.channel === 'cn-android') !== (platform === 'android'))
        throw error(503, '暂时没有可用的客户端配置')
      return { key, direct: this.context.directGateway === true }
    })
  }

  async register({ username, password, request, ...extra }) {
    const { registrationEnabled, registrationLimit } = this.settings
    if (!registrationEnabled) throw error(403, '服主已暂停注册')
    if (Object.keys(extra).length || typeof request !== 'string' || !tokenPattern.test(request))
      throw error(400, '注册信息有误，请检查表单后重试')
    if (!validUsername(username)) throw error(400, '账号需为 3 至 24 位英文字母、数字或下划线')
    if (!validPassword(password)) throw error(400, '密码需为 8 至 72 个字符')
    const store = await this.readStore()
    const now = Date.now()
    const requestHash = digest(request)
    const lower = username.toLowerCase()
    let row = store.registrations.find(item => item.request === requestHash)
    let credential, provision = false
    if (row) {
      this.throttle('retry:' + requestHash, 12)
      if (row.legacy || !(row.retryUntil > now) || accountName(row) !== lower ||
          !(credential = await checkPassword(password, row)))
        throw error(403, '请在 15 分钟内使用原页面和相同的账号密码重试')
      if (!row.finished && row.retryProvision === true && !blocked(row) && await this.notIssued(row.uid)) {
        await this.registrationReady()
        provision = true
      }
    } else {
      if (this.registrationUsed >= registrationLimit) throw error(409, '自助注册名额已满，请联系服主')
      if (store.registrations.length >= maxHistory) throw error(409, '请联系服主整理注册记录')
      if (store.registrations.some(item => (accountName(item) ?? item.name?.toLowerCase()) === lower))
        throw error(409, '该账号已被使用')
      await this.registrationReady()
      // Reverse proxies usually connect from loopback. Never use untrusted
      // forwarded headers to exempt a request from this instance-wide cap.
      this.throttle('new-account', 10)
      // Use a disjoint, signed-32-bit-safe SDK UID range. SQLite and the
      // gateway both reject a collision instead of adopting an old account.
      const accounts = JSON.parse(await readFile(this.accountsPath, 'utf8'))
      if (!Array.isArray(accounts) || accounts.length >= maxAccounts) throw error(409, '账号数量已达上限，请联系服主')
      const used = new Set([...accounts, ...store.registrations, ...await this.codeRegistry() ?? []].map(item => item.uid))
      row = { id: randomUUID().replaceAll('-', ''), request: requestHash, username, name: username.slice(0, 16),
        created: now, retryUntil: now + 15 * 60000 }
      do { row.uid = randomInt(1500000000, 1900000000) } while (used.has(row.uid))
      const created = await createPassword(password, row)
      row.passwordHash = created.passwordHash
      credential = created.credential
      store.registrations.push(row)
      provision = true
    }
    if (provision) {
      // Retry only a known pre-issuance failure. Clear the permission before
      // touching either store. Unknown outcomes are never blindly replayed.
      delete row.retryProvision
      await this.saveStore(store)
      try {
        await this.context.provision(this.accountsPath, { uid: row.uid, name: row.name, id: row.id, credential })
      } catch (err) {
        if (await this.notIssued(row.uid)) {
          row.retryProvision = true
          await this.saveStore(store)
        }
        throw err
      }
    }
    if (!await this.accountActive(row, credential)) throw error(409, '登记未完成或账号已变更，请联系服主核实')
    if (!row.finished) {
      row.finished = Date.now()
      await this.saveStore(store)
    }
    return { uid: row.uid, username: row.username }
  }

  async admin(path, args = {}) {
    if (path === '/api/state') {
      const store = await this.readStore()
      const now=Date.now(), query=String(args.query||'').trim().slice(0,32).toLowerCase()
      const rows=store.registrations
       .map(({id,created,uid,name,username,finished,retryUntil})=>({id,created,uid,name:username||name,username,finished,retryUntil,
         stage:finished?'完成':retryUntil>now?'可继续':'需处理'}))
       .filter(r=>(!query||String(r.uid||'').includes(query)||(r.name||'').toLowerCase().includes(query))&&(!args.stage||args.stage===r.stage)).reverse()
      const pages=Math.max(1,Math.ceil(rows.length/40)),page=Math.max(1,Math.min(pages,Number.isSafeInteger(args.page)?args.page:1))
      return {...await this.context.status(),...this.registrationStatus(),registrationUrl:this.settings.registerOrigin+'/',
        registrationUsed:this.registrationUsed,registrationLimit:this.settings.registrationLimit,
        registrations:rows.slice((page-1)*40,page*40),
        page,pages,total:rows.length,job:this.job}
    }
    if (!this.webAdmin) throw error(404, '页面不存在')
    if (webAdminPaths.test(path) && this.context.admin) return this.context.admin(path, args)
    const operation = {
      '/api/service/start': 'start', '/api/service/stop': 'stop', '/api/service/restart': 'restart'
    }[path]
    if (!operation) throw error(404, '页面不存在')
    if (this.job?.status === 'running') throw error(409, '正在进行另一项管理操作')
    this.job = { operation, status: 'running' }
    // Acknowledge before work starts so long service operations don't time out.
    setImmediate(() => {
      this.context.perform(() => this.context.operate(operation, args))
        .then(() => { this.job = { operation, status: 'done' } })
        .catch(err => {
          this.context.report?.(err)
          this.job = { operation, status: 'failed', message: err.status ? err.message : '操作失败，请查看本机管理端' }
        })
    })
    return { started: true }
  }
}

