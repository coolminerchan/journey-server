import { createHash, createHmac, randomBytes, randomInt, randomUUID, timingSafeEqual } from 'node:crypto'
import { createServer } from 'node:http'
import { mkdir, readFile, stat } from 'node:fs/promises'
import { join } from 'node:path'
import { atomicJSON } from './server-update-install.mjs'
import { credentialMatches, validateConnectionKey } from './connection-key.mjs'

const tokenPattern = /^[A-Za-z0-9_-]{43}$/
const secret = () => randomBytes(32).toString('base64url')
const digest = value => createHash('sha256').update(value).digest('hex')
const hour = 60 * 60 * 1000
const error = (status, message) => Object.assign(new Error(message), { status })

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

export function remoteSettings({ registerPort = 18490, adminPort = 18491, registerOrigin, adminOrigin } = {}) {
  validPort(registerPort)
  validPort(adminPort)
  if (registerPort === adminPort) throw Error('玩家注册和管理面板需要用不同的端口')
  registerOrigin = origin(registerOrigin, 'http://127.0.0.1:' + registerPort)
  adminOrigin = origin(adminOrigin, 'http://127.0.0.1:' + adminPort)
  if (registerOrigin === adminOrigin) throw Error('玩家注册和管理面板需要用不同的地址')
  return { registerPort, adminPort, registerOrigin, adminOrigin }
}

async function jsonBody(req) {
  if (req.headers['content-type'] !== 'application/json') throw error(415, '请提交 JSON 表单')
  const length = Number(req.headers['content-length'] ?? 0)
  if (length > 4096) throw error(413, '表单过大')
  const chunks = []
  let total = 0
  for await (const part of req) {
    total += part.length
    if (total > 4096) throw error(413, '表单过大')
    chunks.push(part)
  }
  let payload
  try { payload = JSON.parse(Buffer.concat(chunks).toString('utf8')) } catch { throw error(400, '表单格式有误') }
  if (!payload || typeof payload !== 'object' || Array.isArray(payload)) throw error(400, '表单格式有误')
  return payload
}

function send(res, status, body, headers = {}) {
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store',
    'X-Content-Type-Options': 'nosniff', 'Referrer-Policy': 'no-referrer',
    'Content-Security-Policy': "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'",
    ...headers
  })
  res.end(typeof body === 'string' ? body : JSON.stringify(body))
}

export class RemoteConsole {
  constructor(context) {
    this.context = context
    this.servers = []
    this.attempts = new Map()
    this.job = null
  }

  async setup(config, settings, accountsPath) {
    if (this.servers.length) throw Error('请先关闭旧的远程入口')
    this.settings = remoteSettings(settings)
    this.instance = config
    this.storePath = this.context.registryPath ? await this.context.registryPath(accountsPath) : join(this.context.home, 'web-registration-' + digest(accountsPath) + '.json')
    this.attempts.clear()
    const store = await this.readStore()
    const paths = new URL('./remote-ui/', import.meta.url)
    const [player, admin, js, css] = await Promise.all(['register.html', 'admin.html', 'panel.js', 'panel.css']
      .map(name => readFile(new URL(name, paths), 'utf8')))
    this.assets = {
      player, admin,
      '/panel.js': ['text/javascript; charset=utf-8', js],
      '/panel.css': ['text/css; charset=utf-8', css]
    }
    try {
      await this.listen('player', this.settings.registerPort, this.settings.registerOrigin)
      await this.listen('admin', this.settings.adminPort, this.settings.adminOrigin)
    } catch (err) {
      await this.close()
      throw err
    }
    this.adminHash = store.adminHash
    return this.info()
  }

  info() {
    const enabled = this.servers.length === 2
    return {
      enabled, ...this.settings,
      hasAdminKey: enabled && Boolean(this.adminHash),
      ...(enabled ? { registerUrl: this.settings.registerOrigin + '/', adminUrl: this.settings.adminOrigin + '/',
        localRegisterUrl: 'http://127.0.0.1:' + this.settings.registerPort,
        localAdminUrl: 'http://127.0.0.1:' + this.settings.adminPort } : {})
    }
  }

  async readStore() {
    await mkdir(this.context.home, { recursive: true })
    try {
      if ((await stat(this.storePath)).size > 8 * 1024 * 1024) throw Error('注册记录文件过大')
      const store = JSON.parse(await readFile(this.storePath, 'utf8'))
      if (store.version !== 1 || !tokenPattern.test(store.seed) || !Array.isArray(store.invites) ||
          typeof store.adminHash !== 'string' || (store.adminHash && !/^[0-9a-f]{64}$/.test(store.adminHash)))
        throw Error('注册记录格式无效')
      return store
    } catch (err) {
      if (err.code !== 'ENOENT') throw err
      const store = { version: 1, seed: secret(), adminHash: '', invites: [] }
      await atomicJSON(this.storePath, store)
      return store
    }
  }

  async rotateAdminKey() {
    if (this.servers.length !== 2) throw Error('请先启用远程入口')
    const store = await this.readStore()
    const key = secret()
    store.adminHash = digest(key)
    await atomicJSON(this.storePath, store)
    this.adminHash = store.adminHash
    return { key }
  }

  async listen(role, port, publicOrigin) {
    const localOrigin = 'http://127.0.0.1:' + port
    const listener = createServer({ requestTimeout: 8000, headersTimeout: 6000, maxHeaderSize: 8192 },
      async (req, res) => {
        try { await this.serve(req, res, role, new Set([localOrigin, publicOrigin])) } catch (err) {
          if (!res.headersSent && !res.destroyed)
            send(res, err.status ?? 500, { error: err.status ? err.message : '服务器暂未完成该操作，请重试或查看管理端' })
          if (!err.status) this.context.report?.(err)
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
    const listeners = this.servers.splice(0)
    await Promise.all(listeners.map(listener => new Promise(resolve => {
      listener.close(resolve)
      listener.closeAllConnections()
    })))
    this.adminHash = ''
  }

  throttle(key, max) {
    const minute = Math.floor(Date.now() / 60000)
    const prior = this.attempts.get(key)
    const used = prior?.minute === minute ? prior.count : 0
    if (used >= max) throw error(429, '请求过多，请过一分钟再试')
    this.attempts.set(key, { minute, count: used + 1 })
  }

  async serve(req, res, role, origins) {
    const route = req.url
    if (req.method === 'GET' && route === '/')
      return send(res, 200, this.assets[role], { 'Content-Type': 'text/html; charset=utf-8' })
    const asset = req.method === 'GET' && Object.hasOwn(this.assets, route) && route.startsWith('/') ? this.assets[route] : null
    if (asset) return send(res, 200, asset[1], { 'Content-Type': asset[0] })
    // No cross-site actions and no forwarded headers as authentication.
    if (req.method !== 'POST' || !route?.startsWith('/api/')) throw error(404, '页面不存在')
    if (!origins.has(req.headers.origin)) throw error(403, '请使用管理端配置的入口地址')
    if (!this.context.isInstance(this.instance)) throw error(409, '远程入口已与当前实例断开')
    if (role === 'player') {
      if (route !== '/api/register') throw error(404, '页面不存在')
      this.throttle('registration', 120)
      const body = await jsonBody(req)
      return send(res, 200, await this.context.perform(() => this.register(body)))
    }

    const supplied = req.headers.authorization?.replace(/^Bearer /, '')
    if (!tokenPattern.test(supplied ?? '') || !this.adminHash ||
        !timingSafeEqual(Buffer.from(digest(supplied), 'hex'), Buffer.from(this.adminHash, 'hex'))) {
      this.throttle('admin-failure', 40)
      throw error(401, '需要管理密钥')
    }
    const body = await jsonBody(req)
    const result = await this.admin(route, body)
    return send(res, 200, result)
  }

  async invite(hours) {
    if (!Number.isInteger(hours) || hours < 1 || hours > 168) throw error(400, '有效期可设为 1 至 168 小时')
    const store = await this.readStore()
    const now = Date.now()
    store.invites = store.invites.filter(row => row.uid || (!row.revoked && row.expires > now))
    if(store.invites.length>=16000)throw error(409,'请先备份并整理注册历史')
    if (store.invites.filter(row=>!row.uid&&!row.revoked&&row.expires>now).length >= 512) throw error(409, '邀请码上限已满')
    const code = secret()
    const row = { id: randomUUID().replaceAll('-', ''), digest: digest(code), expires: now + hours * hour }
    store.invites.push(row)
    await atomicJSON(this.storePath, store)
    return { id: row.id, code, expires: row.expires, registerUrl: this.settings.registerOrigin + '/' }
  }

  async register({ invite, name, request }) {
    if (typeof name !== 'string' || typeof invite !== 'string' || typeof request !== 'string' ||
        !tokenPattern.test(invite) || !tokenPattern.test(request))
      throw error(400, '请填写昵称和有效的邀请码')
    name = name.trim().normalize('NFC')
    if (!name || [...name].length > 16 || /[\p{Cc}\p{Cf}<>]/u.test(name))
      throw error(400, '昵称需为 1 至 16 个可显示字符')
    const store = await this.readStore()
    const row = store.invites.find(item => item.digest === digest(invite))
    const now = Date.now()
    const requestHash = digest(request)
    if(row?.uid&&!row.revoked && (row.request!==requestHash||row.retryUntil<=now||row.name!==name)) throw error(403,'登记已开始，请使用原页面和原昵称继续。超过 15 分钟或丢失原页面时请联系服主核实并换发。')
    if (!row || row.revoked || (row.uid ? row.retryUntil <= now || row.request !== requestHash || row.name !== name : row.expires <= now))
      throw error(403, '邀请码无效、已过期或已使用')
    const prepared = await this.context.prepareRegistration()
    if (!row.uid) {
      // Use a disjoint, signed-32-bit-safe SDK UID range. SQLite and the
      // gateway both reject a collision instead of adopting an old account.
      const used = new Set(store.invites.map(invitation => invitation.uid))
      do { row.uid = randomInt(1500000000, 1900000000) } while (used.has(row.uid))
      Object.assign(row, { request: requestHash, name, retryUntil: now + 15 * 60000 })
      await atomicJSON(this.storePath, store)
    }
    const credential = createHmac('sha256', Buffer.from(store.seed, 'base64url'))
      .update(row.id + ':' + request + ':' + row.uid).digest('base64url')
    if (!row.finished) {
      await this.context.provision(prepared.accountsPath, { uid: row.uid, name, id: row.id, credential })
      row.finished = Date.now()
      await atomicJSON(this.storePath, store)
    }
    if (!await credentialMatches(prepared.accountsPath,row.uid,credential)) throw error(409,'此账号凭据已经变更，请联系服主确认')
    const key = validateConnectionKey({ ...prepared.candidate, player: { uid: row.uid, name, access_code: credential } })
    return { uid: row.uid, key }
  }

  async admin(path, args) {
    if (path === '/api/state') {
      const store = await this.readStore()
      const now=Date.now(), query=String(args.query||'').trim().slice(0,32)
      const rows=store.invites.filter(r=>!r.revoked&&(r.uid||r.expires>now))
       .map(({id,expires,uid,name,finished,retryUntil})=>({id,expires,uid,name,finished,retryUntil,
         stage:finished?'完成':uid?(retryUntil>now?'可继续':'需处理'):'可用'}))
       .filter(r=>(!query||String(r.uid||'').includes(query)||(r.name||'').includes(query))&&(!args.stage||args.stage===r.stage)).reverse()
      const pages=Math.max(1,Math.ceil(rows.length/40)),page=Math.max(1,Math.min(pages,Number.isSafeInteger(args.page)?args.page:1))
      return {...await this.context.status(),inviteUrl:this.settings.registerOrigin+'/',invites:rows.slice((page-1)*40,page*40),
        page,pages,total:rows.length,job:this.job}
    }
    if (path === '/api/invites/create') return this.context.perform(() => this.invite(args.hours))
    if (path === '/api/invites/revoke') return this.context.perform(async () => {
      const store = await this.readStore(), row = store.invites.find(item => item.id === args.id)
      if (!row || row.finished) throw error(409, '仅可撤销未完成的邀请码')
      row.revoked = true; row.revokedAt=Date.now()
      await atomicJSON(this.storePath, store)
      return { ok: true }
    })
    const operation = {
      '/api/service/start': 'start', '/api/service/stop': 'stop', '/api/service/restart': 'restart',
      '/api/update/check': 'check', '/api/update/download': 'download', '/api/update/install': 'install'
    }[path]
    if (!operation) throw error(404, '页面不存在')
    if (this.job?.status === 'running') throw error(409, '正在进行另一项管理操作')
    this.job = { operation, status: 'running' }
    // Acknowledge before work starts, including the command that closes the listener.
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

