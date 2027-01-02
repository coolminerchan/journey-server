// Linux management daemon. The two HTTP listeners share only the instance,
// not routes or credentials. Nothing in an HTTP request selects a local path.
import { execFile, spawn } from 'node:child_process'
import { randomBytes, randomUUID } from 'node:crypto'
import { access, mkdir, readFile, rm, stat } from 'node:fs/promises'
import { connect } from 'node:net'
import { join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { promisify } from 'node:util'
import { initializeHost } from './bootstrap.mjs'
import { HostMetrics } from './host-metrics.mjs'
import { LinuxConsole,consoleAssets } from './linux-console.mjs'
import { safeWrite } from './care.mjs'
import { importInstance } from './account-import.mjs'
import { syncCodes } from './direct-admin.mjs'
import { encodeCode } from './direct-code.mjs'
import { instanceId, registry, rotate } from './host-care.mjs'
import { OnlinePlayers } from './online-players.mjs'
import { loadPlayerNicknames } from './player-nicknames.mjs'
import { accountIsActive } from './account-status.mjs'
import { RemoteConsole, remoteSettings } from './remote-console.mjs'
import { preparePlayerKey, serverEndpoints } from './server-connection.mjs'

const read = async path => JSON.parse(await readFile(path, 'utf8'))
const exists = path => access(path).then(() => true, e => { if (e.code === 'ENOENT') return false; throw e })
const reject = (status, message) => Object.assign(new Error(message), {status})
const run = promisify(execFile)
const command = {windowsHide: true, timeout: 30000, maxBuffer: 1024 * 1024}
const secretError = () => reject(409,'请检查账号和连接码状态，如需恢复请换发新码。')

function probe(address) {
  const split = address.lastIndexOf(':')
  const host = address.slice(0, split).replace(/^\[|\]$/g, '')
  return new Promise(resolve => {
    const socket = connect({host, port: Number(address.slice(split + 1))})
    const stop = ok => { socket.destroy(); resolve(ok) }
    socket.once('connect', () => stop(true))
    socket.once('error', () => stop(false))
    socket.setTimeout(750, () => stop(false))
  })
}
function validateCapacity({limit, grace, autoStart}) {
  if (!Number.isInteger(limit) || limit < 1 || limit > 256 ||
      !Number.isInteger(grace) || grace < 1 || grace > 240 || typeof autoStart !== 'boolean')
    throw reject(400,'连接数应为 1 至 256，重连保留时间应为 1 至 240 秒。')
  return {limit, grace, autoStart}
}
export class LinuxHost {
  constructor(root, python = 'python3') {
    this.root = resolve(root)
    this.python = python
    this.pending = 0
    this.world = join(this.root,'world')
    this.resources = join(this.root,'resources')
    this.binary = join(this.resources,'core',process.platform === 'win32' ? 'overfield-server.exe' : 'overfield-server')
    this.home = join(this.root,'state')
    this.settingsPath = join(this.home,'linux.json')
    this.config = join(this.world,'server.json')
    this.publicKey = join(this.world,'signing.pub')
    this.online = new OnlinePlayers({root:join(this.home,'online-players')})
    this.probe = probe
    this.metrics = new HostMetrics()
    this.console = new LinuxConsole(this)
    this.remote = new RemoteConsole({
      consoleAssets, desktop:(name,args) => this.console.invoke(name,args),
      upload:(category,req) => this.exclusive(()=>this.console.storage.upload(category,req)),
      adminAccountPath:join(this.home,'admin-account.json'),
      webAdmin:true, home:join(this.home,'registration'),
      registryPath:accounts => registry(join(this.home,'registration'),accounts),
      isInstance:id => !this.closing && id === this.id,
      perform:fn => this.exclusive(fn), status:() => this.status(),
      directGateway:process.env.JOURNEY_DIRECT_GATEWAY === '1',
      prepareLogin:platform => this.plan(platform === 'android' ? 'android' : 'pc'),
      accountActive:uid => accountIsActive(this.instance.database,uid),
      prepareRegistration:async () => {
        if (!await this.ready()) throw reject(503,'游戏服务还未就绪，请稍后注册。')
        return this.plan()
      },
      provision:(path,request) => this.provision(path,request),
      operate:op => this.operate(op),
      admin:(path,args) => this.exclusive(() => this.admin(path,args)),
      report:() => console.error('A management operation failed. Check instance health and disk space.')
    })
  }

  async exclusive(fn) {
    // Short bursts of simultaneous roster reads and registrations are normal.
    // Serialize all writers, including the account-code maintenance pass.
    if (this.closing || this.pending >= 10) throw reject(409,'正在处理其他操作，请稍后重试。')
    this.pending++
    const previous = this.work
    const task = this.work = Promise.resolve(previous).catch(()=>{}).then(() => {
      if (this.closing || this.updating) throw reject(503,'服务正在停止。')
      return fn()
    })
    try { return await task } finally {
      this.pending--
      if (this.work === task) this.work = null
    }
  }

  async prepare(mode = 'run') {
    if (this.closing) throw Error('The manager has already shut down.')
    if (mode !== 'init' && !await exists(this.settingsPath)) throw Error('Run ./start.sh --init first.')
    await run(this.python,['-I','-B','-c','import sys, sqlite3; assert sys.version_info >= (3, 11)'],command)
    if (mode === 'init') {
      if (await exists(this.settingsPath) && !await exists(this.config)) throw Error('Restore the missing world from backup.')
      await initializeHost(this.root)
    }
    const cfg = await read(this.config)
    this.instance = await importInstance(this.config)
    this.gameFile = join(this.instance.workingDirectory,'config.json')
    this.accounts = resolve(this.world,cfg.accounts)
    this.id = await instanceId(this.accounts)
    if (!this.id || this.accounts !== join(this.world,'accounts.json') || !(await stat(this.instance.database)).isFile())
      throw Error('Instance identity or database is missing. Restore world and state together.')
    const product = await read(join(this.resources,'app','product.json'))
    this.product = product
    this.version = product.version + (product.releaseChannel === 'test' ? ' · 测试版' : '')
    if (!await exists(this.settingsPath)) {
      const web = remoteSettings({registrationEnabled:false, registrationLimit:100})
      await safeWrite(this.settingsPath,{version:1,instance:this.id,web,autoStart:false,
        limit:cfg.session_limit || 16, grace:cfg.resume_seconds || 30, endpoints:await serverEndpoints(this.config)})
    }
    const saved = await read(this.settingsPath)
    if (saved.version !== 1 || saved.instance !== this.id) throw Error('The saved settings belong to another world.')
    if (!saved.web || typeof saved.web.registrationEnabled !== 'boolean' || !saved.endpoints)
      throw Error('Incomplete manager settings. Restore state/linux.json.')
    this.settings = {...validateCapacity(saved),version:1,instance:this.id,web:remoteSettings(saved.web),
      endpoints:await serverEndpoints(this.config,saved.endpoints)}
    await this.plan()
    await this.plan('android')
    if (mode === 'check') {
      await run(this.binary,['doctor','--config',this.config,'--public',this.publicKey],command)
    }
    this.address = cfg.listen
    this.gateway = (await read(this.gameFile)).GateWay.OuterAddr
    if (mode === 'check' || mode === 'run') {
      const store = await registry(join(this.home,'registration'),this.accounts)
      if (!await exists(store)) throw Error('Missing registration database. Restore state and world together.')
    }
    const info = await this.remote.setup(this.id,this.settings.web,this.accounts,{offline:mode !== 'run'})
    if (mode === 'rotate' || mode === 'init' && !(await this.remote.readStore()).adminHash) {
      const {key} = await this.remote.rotateAdminKey()
      return {key}
    }
    if (mode === 'check' && !(await this.remote.readStore()).adminHash) throw Error('Missing administrator key.')
    if ((mode === 'check' || mode === 'run') && this.settings.web.adminOrigin.startsWith('https:') &&
        !await this.remote.adminAuth.available()) throw Error('Run ./start.sh --init-admin before enabling HTTPS management.')
    if (mode === 'run') {
      if (!info.hasAdminKey) {
        await this.remote.close()
        throw Error('No administrator configured. Run ./start.sh --rotate-admin.')
      }
      if (this.settings.autoStart) await this.exclusive(() => this.start()).catch(() => {
        this.startFailed = true
        console.error('Game startup failed. The management page remains available.')
      })
    }
    return info
  }

  plan(platform = 'pc') {
    return preparePlayerKey(this.config,this.publicKey,this.settings.endpoints,platform)
  }
  async codes(options = {}) {
    const result = await syncCodes(await this.plan(), await this.plan('android'), options)
    const {total,active,disabled,api,android,reroute,created,changed} = result
    this.codeHealth = {total,active,disabled,api,android,reroute,created,changed}
    return result
  }
  async provision(path,{uid,name,id,credential}) {
    if (path !== this.accounts) throw reject(409,'实例已变更，请确认当前实例。')
    await run(this.python,['-I','-B','-X','utf8',join(this.resources,'initialize_player.py'),
      '--database',this.instance.database,'--sdk-uid',String(uid),'--name='+name,'--registration-id',id],command)
    const child = run(this.binary,['account-register','--accounts',path,'--uid',String(uid)],command)
    child.child.stdin.on('error',()=>{})
    child.child.stdin.end(credential + '\n')
    await child
    await this.codes({nameUID:uid,name})
    this.metrics.log('在线登记已完成，已创建玩家账号')
  }
  async ready() {
    const task = this.task
    return Boolean(task && await probe(this.address) && await probe(this.gateway) && this.task === task)
  }
  async status() {
    const running = Boolean(this.task)
    const players = await this.online.read({running,config:this.config})
    return {version:this.version,running,listening:await this.ready(),players,
      transport:this.transport,saveStats:this.saveStats,stopFailed:!!this.stopFailed,startFailed:!!this.startFailed,
      capacity:this.settings.limit,grace:this.settings.grace,autoStart:this.settings.autoStart,
      endpoints:this.settings.endpoints}
  }

  async offline() {
    if (this.task || await probe(this.address) || await probe(this.gateway))
      throw reject(409,'请先正常停服，等待存档完成。')
  }
  async start() {
    if (this.task) return
    await this.offline()
    const cfg = await read(this.config), game = await read(this.gameFile)
    const {limit,grace,endpoints} = this.settings
    const split = endpoints.gateway.lastIndexOf(':')
    // OuterAddr stays private. Only change the address advertised to players.
    game.GateWay.OuterIp = endpoints.gateway.slice(0,split).replace(/^\[|\]$/g,'')
    game.GateWay.OuterPort = Number(endpoints.gateway.slice(split+1))
    await safeWrite(this.gameFile,game)
    await safeWrite(this.config,{...cfg,session_limit:limit,resume_seconds:grace})
    await this.codes()
    const env = {...process.env,...await this.online.prepare(this.config),...await this.console.operations.prepare()}
    this.metrics.start()
    this.lastStarted = Date.now()
    const child = spawn(this.binary,['serve','--config',this.config,'--stop-stdin'],
      {cwd:this.root,env,windowsHide:true,stdio:['pipe','pipe','pipe']})
    child.stdin.on('error',()=>{})
    this.transport = this.saveStats = null
    this.startFailed = false
    for (const stream of [child.stdout,child.stderr]) {
      let partial = ''
      stream.setEncoding('utf8')
      stream.on('data',chunk => {
        const lines = (partial + chunk).split(/\r?\n/)
        partial = lines.pop().slice(-2048)
        for (const line of lines) {
          const count = line.match(/\[sessions\] (\d+) (\d+) (\d+) (\d+)/)
          const save = line.match(/\[save-progress\] (\d+) (\d+) (\d+)/)
          if (count) this.transport = {active:+count[1],waiting:+count[2],capacity:+count[3],rejected:+count[4]}
          if (save) this.saveStats = {saved:+save[1],failed:+save[2],total:+save[3]}
        }
      })
    }
    const task = this.task = {child,stopping:false}
    task.done = new Promise(resolve => {
      child.once('error',() => resolve(false))
      child.once('close',code => resolve(code === 0 && task.stopping))
    }).then(ok => {
      if (this.task === task) {
        this.task = null
        this.stopFailed = !ok || !!this.saveStats?.failed
        this.metrics.stop(this.stopFailed)
      }
      return ok
    })
    for (let i=0; i<180 && this.task === task && !this.closing; i++) {
      if (await this.ready()) {
        this.metrics.log('资源与会话服务、游戏网关已就绪')
        return
      }
      await delay(250)
    }
    this.startFailed = true
    await this.stop()
    throw reject(503,'游戏服务未就绪。请检查实例目录、内存和本机端口。')
  }
  async stop() {
    const task = this.task
    if (!task) return
    task.stopping = true
    task.child.stdin.end()
    if (!await task.done || this.stopFailed) throw reject(503,'停止异常，存档未确认。请先检查备份。')
  }
  async operate(operation) {
    if (operation === 'stop' || operation === 'restart') await this.stop()
    if (operation === 'start' || operation === 'restart') await this.start()
  }
  async admin(path,args) {
    if (path === '/api/settings/registration') {
      const {registrationEnabled,registrationLimit,registerOrigin} = args
      if (typeof registrationEnabled !== 'boolean' || !Number.isInteger(registrationLimit) || typeof registerOrigin !== 'string')
        throw reject(400,'请核对注册开关、上限和地址。')
      let web
      try { web = remoteSettings({...this.settings.web,registrationEnabled,registrationLimit,registerOrigin}) }
      catch { throw reject(400,'请输入独立的 HTTPS 注册根地址或留空，名额需在 1 至 10000 之间。') }
      const next = {...this.settings,web}
      await safeWrite(this.settingsPath,next)
      this.settings = next
      this.remote.setRegistration(web)
      return {ok:true}
    }
    if (path === '/api/settings/game') {
      await this.offline()
      const capacity = validateCapacity(args)
      let endpoints
      try {
        if (!args.endpoints || !String(args.endpoints.name || '').trim()) throw Error()
        endpoints = await serverEndpoints(this.config,args.endpoints)
        encodeCode(endpoints.api,Buffer.alloc(12))
      } catch { throw reject(400,'请核对服名、资源与调度 HTTPS 根地址、游戏网关域名和端口。') }
      const next = {...this.settings,...capacity,endpoints}
      await safeWrite(this.settingsPath,next)
      this.settings = next
      return {ok:true}
    }
    if (path === '/api/accounts/list') {
      const directory = await loadPlayerNicknames(this.config,this.python)
      return this.codes({...directory,list:true,page:args.page,query:args.query})
    }
    const allowed = ['/api/accounts/show','/api/accounts/rotate','/api/accounts/disable','/api/accounts/reissue']
    if (!allowed.includes(path)) throw reject(404,'没有此管理操作。')
    const uid = args.uid
    if (!Number.isInteger(uid) || uid < 1 || uid > 0xffffffff) throw reject(400,'请核对 UID。')
    const action = path.slice(path.lastIndexOf('/')+1)
    if (action !== 'show' && (args.ack !== true || args.repeat !== String(uid)))
      throw reject(400,'请再次输入该玩家的 UID 确认操作。')
    if (action !== 'reissue') {
      const result = await this.codes({uid,action,ack:args.ack}).catch(() => {throw secretError()})
      return {ok:true,uid,code:result.code}
    }
    await this.offline()
    const store = await this.remote.readStore()
    const row = store.registrations.find(r => r.uid === uid)
    const plan = await this.plan()
    const existing = (await read(this.accounts)).some(r => r.uid === uid)
    if (!row && !existing) throw reject(409,'请选择已登记的玩家。')
    if (row && !row.finished && !existing) {
      // A crash can leave an allocated registration without its gateway row.
      await this.provision(this.accounts,{uid,name:row.name,id:row.id,credential:randomBytes(32).toString('base64url')})
    }
    const folder = join(this.home,'reissued')
    await mkdir(folder,{recursive:true,mode:0o700})
    const output = join(folder,randomUUID()+'.key')
    await rotate(plan,uid,row?.name || '玩家'+uid,output)
    try {
      if (row) {
        row.finished = Date.now()
        row.retryUntil = 0
        await this.remote.saveStore(store)
      }
      await this.codes({nameUID:uid,name:row?.name})
      return {uid,key:await read(output)}
    } finally { await rm(output,{force:true}) }
  }
  async close() {
    this.closing = true
    await this.remote.close()
    await this.work?.catch(()=>{})
    await this.stop()
  }
}
