import {safeWrite,updateSettings,loadSettings,spacePlan} from './care.mjs'
import {rotate,describe,backupHost,registry,instanceId} from './host-care.mjs'
import {randomBytes} from 'node:crypto'
import { HostMetrics } from './host-metrics.mjs'
import { app, BrowserWindow, dialog, ipcMain, shell } from './native-platform.mjs'
import { spawn } from 'node:child_process'
import { selectProduct } from './product.mjs'
import { AccountImport, importInstance, prepareManagedServer } from './account-import.mjs'
import { ActivityManager } from './activity-manager.mjs'
import { BatchImport, credentialRescue } from './batch-import.mjs'
import { OnlinePlayers } from './online-players.mjs'
import { gameplayOptions, setGameplayOption } from './local-gameplay-options.mjs'
import { ServerMail } from './server-mail.mjs'
import { ensureBilibiliCompatibility } from './channel-compat.mjs'
import { enableAndroid } from './android-channel.mjs'
import { syncCodes, readRoster } from './direct-admin.mjs'
import { rosterXlsx } from './roster-xlsx.mjs'
import { loadPlayerNicknames } from './player-nicknames.mjs'
import { readConnectionKey } from './connection-key.mjs'
import { PlayerKeys, preparePlayerKey, serverEndpoints } from './server-connection.mjs'
import { accountIsActive } from './account-status.mjs'
import { RemoteConsole, remoteSettings } from './remote-console.mjs'
import { existsSync, readFileSync } from 'node:fs'
import { access, mkdir, mkdtemp, open, readFile, unlink, writeFile } from 'node:fs/promises'
import { createConnection, isIP } from 'node:net'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const repo = dirname(here)
const windows = process.platform === 'win32'
const native = name => name + (windows ? '.exe' : '')
const productFile = join(here, 'product.json')
const independent = existsSync(productFile)
const product = selectProduct(independent ? JSON.parse(readFileSync(productFile, 'utf8')) : null,
  process.argv.find(arg => arg.startsWith('--role='))?.slice(7))
const role = product.role
import { ServerUpdater } from './server-update.mjs'
import { atomicJSON, cleanupHelpers } from './server-update-install.mjs'
import { homedir } from 'node:os'
app.setName(product.name)
if (windows) app.setAppUserModelId('cn.overfield.' + role)

app.setPath('userData', join(app.getPath('appData'), 'OverField Desktop', role))
const onlinePlayers = role === 'server' ? new OnlinePlayers({ root: join(app.getPath('userData'), 'online-players') }) : null
const serverMail = role === 'server' ? new ServerMail({ root: join(app.getPath('userData'), 'server-mail') }) : null
const stateFile = join(app.getPath('userData'), 'settings.json')
const page = join(here, 'rendered', 'index.html')
const resources = independent || existsSync(join(repo, 'core')) ? repo : process.resourcesPath || repo
const bundled = independent || existsSync(join(resources, 'core'))
const coreDir = bundled ? join(resources, 'core') : join(repo, 'dist', windows ? 'windows-amd64' : 'linux-amd64')
const toolkitDir = bundled ? join(resources, independent ? 'dependencies' : 'capture-toolkit') : join(dirname(repo), 'OverField-Backup')
const always = { windows }
const metrics = new HostMetrics()
let mainWindow, busy, service, gameSession, quitting, foreground
let gameNetwork = ''
let serverInfo = null
const activeCommands = new Set()
let settings = {}
const managedHome=app.getPath('userData'), defaultPath=join(dirname(resources),'world','server.json')
const stopFile=join(managedHome,'last-stop-issue.json')
let pendingStopWrite=Promise.resolve(),transport=null,saveStats=null,stopFailed=false,recovered=false,bootError=''
function feedTelemetry(out){
 const latest=Array.from(out.matchAll(/\[sessions\] (\d+) (\d+) (\d+) (\d+)\r?\n/g)).at(-1)
 if(latest)transport={active:+latest[1],waiting:+latest[2],capacity:+latest[3],rejected:+latest[4]}
 const progress=Array.from(out.matchAll(/\[save-progress\] (\d+) (\d+) (\d+)\r?\n/g)).at(-1)
 if(progress)saveStats={saved:+progress[1],failed:+progress[2],total:+progress[3]}
}
async function requireOffline(){
 if(service||await localTcp((await json(needConfig())).listen))throw Error('请正常停服，等保存完成后再操作')
}
const needsChoice=()=>!!(independent&&settings.config&&existsSync(defaultPath)&&selectedInstance()!==instanceKey(defaultPath)&&settings.confirmedInstance!==selectedInstance())
function verifyBinding(){
 if(needsChoice())throw Error('有两处实例路径，请先在总览确认要使用的实例')
}
function updateAllowed(){
 verifyBinding()
 if(stopFailed||existsSync(stopFile))throw Error('停服保存异常。请先检查原实例并备份，再到总览确认')
}
async function inspectWorld(path){
 try{
   return await describe(path,async db=>JSON.parse(await command(join(toolkitDir,'tools/python/python.exe'),
   ['-B','-X','utf8','-c',"import pathlib,sqlite3,sys,json; c=sqlite3.connect(pathlib.Path(sys.argv[1]).resolve().as_uri()+'?mode=ro',uri=True,timeout=3); print(json.dumps(dict(players=c.execute('SELECT COUNT(*) FROM of_user').fetchone()[0],last=c.execute('SELECT MAX(updated_at) FROM of_game').fetchone()[0])));c.close()",db],{timeoutMs:12000}).done))
 }catch{return {path,error:'未能读取该目录下的实例或数据库，请检查完整性与路径。'}}
}
let lastServiceError = ''
let pendingConnection = null
let remoteResumeMessage = ''
const bundledEngine = role === 'server' && bundled && existsSync(join(resources, 'game-server', native('Lolo'))) ? join(resources, 'game-server', native('Lolo')) : ''
const accountImport = new AccountImport({ instance: () => importInstance(needConfig(), bundledEngine), async invoke(instance, args) {
  try { return JSON.parse(await command(instance.executable, args, { cwd: instance.workingDirectory, timeoutMs: 120000 }).done) }
  catch (error) {
    await mkdir(app.getPath('userData'), { recursive: true })
    await writeFile(join(app.getPath('userData'), 'account-import-error.log'), new Date().toISOString() + '\n' + fileError(error), { mode: 0o600 })
    const detail = String(error.message).split(/\r?\n/).find(line => line.startsWith('Error: '))?.slice(7)
    if (/unknown command/.test(String(error.message))) throw new Error('请先更新所选实例的游戏服务组件，再使用账号恢复')
    throw new Error(detail && /[\u4e00-\u9fff]/.test(detail) ? detail : '账号恢复未完成，请查看本地恢复日志')
  }
} })

const server = native('overfield-server')
const playerKeys = new PlayerKeys({ root: join(app.getPath('userData'), 'player-keys'),
  createAccount: (accounts, uid) => cli(server, ['account-add', '--accounts', accounts, '--uid', uid]) })
async function keyPlan(platform = 'pc') {
  const config = needConfig()
  if (platform === 'pc') await ensureBilibiliCompatibility(config, { allowWrite: !service, probe: localTcp })
  return preparePlayerKey(config, settings.publicKey, settings.connectionEndpoints?.[config], platform)
}
let codeHealth=null
async function playerCodes(opts={}) {
  const config=needConfig()
  const data=await json(config)
  const pc=await keyPlan()
  const mobile=data.pack_channels?.['cn-android'] ? await keyPlan('android') : null
  const summary=await syncCodes(pc,mobile,opts)
  const {created,active,disabled,total,android,api,reroute,changed}=summary
  codeHealth={config,created,active,disabled,total,android,api,reroute,changed}
  return summary
}
// This maintenance pass must not block legacy PC startup or issuance.
async function refreshCodes(opts={}) {
  try { await playerCodes(opts) }
  catch { codeHealth={config:settings.config,warning:'连接码同步未完成，请检查连接地址、签名渠道和实例备份，再手动同步。原 Key 文件仍可用。'} }
}
async function issuePlayerKey(prepared, player) {
  const value = await playerKeys.issue(prepared, player)
  await refreshCodes({nameUID:value.uid,name:value.name})
  try { await remember({ latestConnectionKey: { ...value, accountsPath: prepared.accountsPath } }) }
  catch { value.warning = '联机 Key 已生成，本次领取记录未能保存；文件仍在 Key 目录中' }
  return value
}

// PRIVATE deployment-only batch entry; production host and public runtime stay unchanged.
const batchImport = role === 'server' ? new BatchImport({
  root: join(app.getPath('userData'), 'private-batch-import'),
  instance: () => importInstance(needConfig(), bundledEngine), isRunning: () => Boolean(service),
  async invoke(args) {
    const python = join(toolkitDir, 'tools/python/python.exe')
    if (!await exists(python)) throw new Error('随包Python缺失，请恢复完整服务端运行环境')
    return command(python, ['-B','-X','utf8',join(here,'batch_import_worker.py'),...args], {timeoutMs: 600000}).done
  },
  async issueKey(row, rescue) {
    const prepared = await keyPlan(), saved = await credentialRescue(rescue)
    try {
      const issuer = new PlayerKeys({root:playerKeys.root,async createAccount(accounts,uid) {
        const credential=(await cli(server,['account-add','--accounts',accounts,'--uid',uid])).trim()
        await saved.save(credential)
        return credential
      }})
      const value=await issuer.issue(prepared,{uid:row.uid,name:row.name,credential:saved.credential})
      try {await remember({latestConnectionKey:{...value,accountsPath:prepared.accountsPath}})} catch {}
      return value
    } finally {await saved.close()}
  }
}) : null

const client = native('overfield-client')
const probe = native('overfield-gateway-probe')
const executable = name => join(coreDir, name)
const offline = null
const updateHome = join(process.env.APPDATA || join(homedir(),'AppData/Roaming'),'OverField Desktop','server')
await mkdir(updateHome, {recursive:true})
const clientUpdater = independent && existsSync(join(here, 'server-update.json')) ? new ServerUpdater({
  here, userData: updateHome, python: () => join(toolkitDir, 'tools/python/python.exe'), command, send, quit: () => app.quit()
}, { idle: () => !quitting && !gameSession && !offline?.running && !offline?.phase }) : null

const instanceKey = path => windows ? resolve(path).toLowerCase() : resolve(path)
const selectedInstance = () => settings.config ? instanceKey(settings.sourceConfig || settings.config) : null
const resumeFile = join(app.getPath('userData'), 'remote-update-resume.json')

async function runExclusive(action) {
  if (busy || quitting) throw Object.assign(new Error('请等待当前管理操作完成'), { status: 409 })
  busy = true
  foreground = Promise.resolve().then(action)
  try { return await foreground } finally { busy = false; foreground = undefined; send() }
}

const remote = new RemoteConsole({
  webAdmin: false,
  home: join(app.getPath('userData'), 'remote'),
  registryPath: accounts=>registry(join(managedHome,'remote'),accounts,settings.remoteConsole),
  isInstance: key => key === selectedInstance(),
  perform: runExclusive,
  report: error => { lastServiceError = fileError(error); send() },
  directGateway: process.env.JOURNEY_DIRECT_GATEWAY === '1',
  prepareLogin: platform => keyPlan(platform === 'android' ? 'android' : 'pc'),
  async accountActive(uid) {
    const {database} = await importInstance(needConfig(), bundledEngine)
    return accountIsActive(database,uid)
  },
  async prepareRegistration() {
    if (!service || !await localTcp(service.address)) throw Object.assign(new Error('请等服主启动服务后再注册'), { status: 503 })
    return keyPlan()
  },
  async provision(accountsPath, { uid, name, id, credential }) {
    const instance = await importInstance(needConfig(), bundledEngine)
    const python = join(toolkitDir, 'tools/python/python.exe')
    const script = bundled ? join(resources, 'initialize_player.py') : join(repo, 'scripts/initialize_player.py')
    await command(python, ['-B','-X','utf8',script,'--database',instance.database,'--sdk-uid',String(uid),
      '--name=' + name,'--registration-id',id]).done
    await command(executable(server), ['account-register','--accounts',accountsPath,'--uid',String(uid)],
      { input: credential + '\n' }).done
    await refreshCodes({nameUID:uid,name})
    metrics.log('在线登记已完成，已创建玩家账号')
  },
  async status() {
    const update = clientUpdater?.state
    const ready = service ? await localTcp(service.address) && (!service.gateway || await localTcp(service.gateway)) : false
    const online = await onlinePlayers.read({ running: Boolean(service), config: settings.config })
    const players = online.players?.map(({ uid, name, channel_id }) => ({ uid, name, channel_id }))
    return { version: product.version, running: Boolean(service), listening: ready, transport, saveStats, stopFailed,
      players: { ...online, players }, resume: remoteResumeMessage,
      update: update && { phase: update.phase, availableVersion: update.availableVersion,
        progress: update.progress, hint: update.hint } }
  },
  async operate(operation, args) {
    remoteResumeMessage = ''
    if (operation === 'start') return actions.server.start()
    if (operation === 'stop') return actions.server.stop()
    if (operation === 'restart') {
      await actions.server.stop()
      return actions.server.start()
    }
    if (!clientUpdater) throw Error('请从完整发行版运行服务端')
    if (operation === 'check') return clientUpdater.check()
    if (operation === 'download') return clientUpdater.prepare()
    if (operation !== 'install' || clientUpdater.state.phase !== 'ready' ||
        typeof args.version !== 'string' || args.version !== clientUpdater.installed?.version)
      throw Object.assign(new Error('请先下载并验证此版本'), { status: 409 })
    updateAllowed()
    let stoppedOk=false
    const wasRunning = Boolean(service), instance = selectedInstance()
    const config = await json(needConfig())
    if (!wasRunning && await localTcp(config.listen))
      throw Object.assign(new Error('当前实例由另一管理器运行，请在原管理器更新'), { status: 409 })
    try {
      await actions.server.stop()
      if (await localTcp(config.listen)) throw Error('原服务尚未关闭')
      updateAllowed()
      stoppedOk=true
      if (wasRunning) await atomicJSON(resumeFile, { instance, fromVersion: product.version, toVersion: args.version, at: Date.now() })
      return await clientUpdater.launch()
    } catch (err) {
      await unlink(resumeFile).catch(() => {})
      if (wasRunning && stoppedOk && !service) await actions.server.start().catch(error => remote.context.report(error))
      throw err
    }
  }
})

// IPC already holds runExclusive. Only registration history is available here.
async function registrationHistory(args = {}) {
  const id = selectedInstance()
  if (!id) throw Error('请先选择服务端实例')
  if (remote.info().enabled && remote.instance === id) return remote.admin('/api/state',args)
  const path = needConfig(), cfg = await json(path)
  const offline = new RemoteConsole({...remote.context, status:async () => ({})})
  await offline.setup(id,{registrationEnabled:false},resolve(dirname(path),cfg.accounts || 'accounts.json'),{offline:true})
  return offline.admin('/api/state',args)
}

async function exists(path) {
  try { await access(path); return true } catch { return false }
}

async function json(path) {
  const body = await readFile(path, 'utf8')
  if (body.length > 512 * 1024) throw new Error('配置文件过大')
  return JSON.parse(body.replace(/^\uFEFF/, ''))
}

async function remember(fields) {
  await updateSettings(stateFile,()=>settings,next=>{settings=next},fields)
}

async function pick(property, filter, directory = false) {
  const selection = await dialog.showOpenDialog(mainWindow, {
    properties: [directory ? 'openDirectory' : 'openFile'],
    filters: filter ? [{ name: filter[0], extensions: filter.slice(1) }] : undefined,
    defaultPath: settings[property]
  })
  return selection.canceled ? '' : selection.filePaths[0]
}

function command(bin, args, { persistent = false, cwd, env, onOutput, input, timeoutMs = 90000 } = {}) {
  const child = spawn(bin, args, { cwd, env, windowsHide: true, stdio: ['pipe', 'pipe', 'pipe'] })
  let out = '', err = ''
  // Persistent services retain a log tail; finite commands return complete
  // structured results (activity catalogs and account previews exceed 32 KiB).
  const outputLimit = persistent ? 32768 : 4 * 1024 * 1024
  child.stdout.setEncoding('utf8')
  child.stderr.setEncoding('utf8')
  child.stdin.on('error', () => {})
  if (input !== undefined) child.stdin.end(input)
  child.stdout.on('data', part => { out = (out + part).slice(-outputLimit); onOutput?.(out) })
  child.stderr.on('data', part => { err = (err + part).slice(-8192) })
  let timer
  const done = new Promise((ok, fail) => {
    child.once('error', () => fail(new Error('无法启动 ' + bin)))
    child.once('close', status => {
      clearTimeout(timer)
      if (status === 0) ok(out)
      else fail(new Error(err.trim().split(/\r?\n/).filter(Boolean).slice(-5).join('\n') || '程序退出，代码 ' + status))
    })
    if (!persistent) timer = setTimeout(() => { child.kill(); fail(new Error('操作超时')) }, timeoutMs)
  })
  const task = { child, done, stop: () => child.stdin.end() }
  activeCommands.add(task)
  done.then(() => activeCommands.delete(task), () => activeCommands.delete(task))
  return task
}

async function cli(bin, args) { return command(executable(bin), args).done }

function privateIPv4(value) {
  if (isIP(value) !== 4) return false
  const [a, b] = value.split('.').map(Number)
  return a === 127 || a === 10 || a === 192 && b === 168 || a === 172 && b >= 16 && b <= 31
}

async function inspectEquipment(input, { toolkit = toolkitDir, port, database } = {}) {
  if (!(await exists(join(toolkit, 'parse_pcap.py')))) throw new Error('数据检查组件不完整，请重新解压此工具')
  const python = join(toolkit, 'tools', 'python', 'python.exe')
  if (!windows || !(await exists(python))) throw new Error('运行组件不完整，请重新解压此工具')
  const args = ['-B', '-X', 'utf8', join(here, 'equipment_audit.py'), '--toolkit', toolkit, '--input', input]
  if (port) args.push('--port', String(port))
  if (database) args.push('--database', database)
  return { ...JSON.parse(await command(python, args, { cwd: toolkit }).done), input }
}

const fileError = err => String(err?.message || err).slice(0, 1800)
function send() { if (mainWindow && !mainWindow.isDestroyed()) mainWindow.webContents.send('desktop:changed') }
const capture = null

function localTcp(address) {
  const match = /^(\[[\da-f:]+\]|[\d.]+):(\d+)$/i.exec(address)
  if (!match) return Promise.resolve(false)
  let host = match[1].replace(/^\[|\]$/g, '')
  if (host === '0.0.0.0') host = '127.0.0.1'
  if (host === '::') host = '::1'
  return new Promise(done => {
    const sock = createConnection({ host, port: Number(match[2]) })
    const finish = result => { sock.destroy(); done(result) }
    sock.setTimeout(500, () => finish(false))
    sock.once('connect', () => finish(true))
    sock.once('error', () => finish(false))
  })
}

async function profile() {
  const managed = service
  let config, configError = ''
  if (settings.config) {
    try {
      const data = await json(settings.config)
      if (role === 'server') {
        if (typeof data.listen !== 'string' || typeof data.pack_dir !== 'string') throw new Error('请选择服务端配置')
        config = { path: settings.config, android: Boolean(data.pack_channels?.['cn-android']), listen: data.listen, verifier: data.check_listen,
          accounts: resolve(dirname(settings.config), data.accounts || 'accounts.json'), lolo: Boolean(data.lolo), tls: Boolean(data.tls_cert) }
        if (data.lolo) { try { const instance = await importInstance(settings.config); config.entranceMode = instance.allAccountOpen ? 'full' : instance.mode; config.allAccountOpen = instance.allAccountOpen } catch {} }
      } else {
        if (typeof data.manifest_url !== 'string' || typeof data.public_key !== 'string') throw new Error('请选择客户端配置')
        config = { path: settings.config, url: data.manifest_url, version: data.client_version, game: data.game_root,
          gateway: data.game_gateway, adapter: Boolean(data.adapter?.executable) }
        const args = Array.isArray(data.adapter?.args) ? data.adapter.args : []
        const endpointIndex = args.indexOf('--dispatch-url')
        config.dispatchUrl = endpointIndex >= 0 ? args[endpointIndex + 1] : (data.dispatch_url || '')
      }
    } catch (err) { configError = fileError(err) }
  }
  let connectionEndpoints, connectionEndpointError = ''
  if (role === 'server' && config) {
    try { connectionEndpoints = await serverEndpoints(settings.config, settings.connectionEndpoints?.[settings.config]) }
    catch (error) { connectionEndpointError = error.message }
  }
  return { ...always, health:{transport:service?transport:null,saveStats,stopFailed,recovered,bootError,choice:needsChoice(),backup:settings.healthBackup,resumed:remoteResumeMessage}, version: product.version, releaseChannel: product.releaseChannel, config, configError, publicKey: settings.publicKey, inspected: settings.inspected,
    running: Boolean(managed), listening: managed ? await localTcp(managed.address)
      && (!managed.gateway || await localTcp(managed.gateway)) : false, serviceError: lastServiceError,
    ...(role === 'capture' ? await capture.state() : {}), toolkit: await exists(join(capture?.toolkit || toolkitDir, 'parse_pcap.py')),
    demo: settings.demo, gameRunning: Boolean(gameSession), gameNetwork, serverInfo: serverInfo && serverInfo.config === settings.config ? serverInfo.value : null,
    ...(offline ? { offline: await offline.state(), connection: settings.connection?.summary } : {}),
    ...(role === 'server' ? { clientUpdate: clientUpdater?.state, clientUpdateCheckOnStart: settings.clientUpdateCheckOnStart !== false } : {}),
    ...(role === 'server' ? { connectionEndpoints, connectionEndpointError,
      codeHealth:codeHealth?.config===settings.config?codeHealth:null,
      connectionEndpointSource: settings.connectionEndpoints?.[settings.config] ? 'saved' : 'config',
      latestConnectionKey: settings.latestConnectionKey?.accountsPath === config?.accounts ? settings.latestConnectionKey : null } : {}), role }
}

function needConfig() {
  verifyBinding()
  if (!settings.config) throw new Error('请先选择配置文件')
  return settings.config
}

const activityManager = new ActivityManager({
  async instance(uid) {
    if (role === 'server') return importInstance(needConfig(), bundledEngine)
    if (role !== 'client' || !offline) throw new Error('当前窗口不支持活动管理')
    offline.idle()
    const folder = offline.folder(uid)
    await json(join(folder, 'save.json'))
    await offline.configure(folder)
    return { executable: offline.engine, workingDirectory: join(folder, 'game') }
  },
  async invoke(instance, args) {
    try { return JSON.parse(await command(instance.executable, args, { cwd: instance.workingDirectory, timeoutMs: 60000 }).done) }
    catch (error) {
      const text = String(error.message)
      const detail = text.split(/\r?\n/).find(line => line.startsWith('Error: '))?.slice(7)
      if (/unknown command/.test(text)) throw new Error('请先更新游戏服务组件')
      throw new Error(detail && /[\u4e00-\u9fff]/.test(detail) ? detail : '活动配置未完成，请检查服务配置与组件版本')
    }
  }
})
const common = {
  async 'activity-catalog'({ uid } = {}) { return activityManager.catalog(uid) },
  async 'activity-apply'({ uid, policy, sha256 }) { return activityManager.apply(uid, policy, sha256) },
  state: profile,
  async 'gameplay-guide'() { await shell.openPath(join(dirname(resources),'docs','hosting.md')); return true },
  async 'select-config'() {
    if (remote.info().enabled) throw Error('请在「注册管理」暂停注册并关闭账号入口，再切换服务器实例')
    const config = await pick('config', ['JSON 配置', 'json'])
    if (config) await remember({ config, ...(role === 'client' ? { connection: null } : { sourceConfig: null }) })
    return Boolean(config)
  },
  async 'open-config-folder'() { await shell.openPath(dirname(needConfig())) }
}

const actions = {
  server: {
    ...common,
    async 'host-metrics'() {
      const config = settings.config
      const current = await onlinePlayers.read({running:!!service,config})
      const capacity = config && (await json(config).catch(()=>null))?.session_limit
      return metrics.sample(config && existsSync(config) ? dirname(config) : resources,current,service?transport:null,capacity)
    },
    async restart() {
      await actions.server.stop()
      return actions.server.start()
    },
    async 'host-summary'(){
      const path=settings.sourceConfig||settings.config||defaultPath
      const current=await inspectWorld(path)
      const local=instanceKey(path)!==instanceKey(defaultPath)&&await exists(defaultPath)?await inspectWorld(defaultPath):null
      const space=await spacePlan(dirname(resources),[],'server')
      return {current,local,space}
    },
    async 'host-bind'({choice}){
      if(service)throw Error('请先停服')
      const old=settings.sourceConfig||settings.config
      const path=choice==='local'?defaultPath:old
      const info=await inspectWorld(path)
      if(info.error||!info.instance)throw Error('实例身份不完整，请先核对数据目录')
      const accounts=resolve(dirname(path),(await json(path)).accounts)
      const same=info.instance===settings.remoteConsole?.instanceId||instanceKey(old)===instanceKey(path)
      if(settings.remoteConsole?.accountsPath&&same)await registry(join(managedHome,'remote'),accounts,settings.remoteConsole)
      await remote.close()
      await remember({config:path,sourceConfig:null,publicKey:join(dirname(path),'signing.pub'),confirmedInstance:instanceKey(path),
        connectionEndpoints:{...settings.connectionEndpoints,...(same&&settings.connectionEndpoints?.[old]?{[path]:settings.connectionEndpoints[old]}:{})},
        remoteConsole:null,latestConnectionKey:null})
      return true
    },
    async 'host-capacity'({limit,grace}){
      await requireOffline()
      if(!Number.isInteger(limit)||limit<1||limit>256||!Number.isInteger(grace)||grace<1||grace>240)throw Error('允许 1～256 个会话，重连保留 1～240 秒')
      const path=settings.sourceConfig||needConfig()
      await safeWrite(path,{...await json(path),session_limit:limit,resume_seconds:grace})
      return true
    },
    async 'host-backup'(){
      await requireOffline()
      const parent=await pick('snapshotParent',null,true)
      if(!parent)return false
      const cfg=settings.sourceConfig||needConfig()
      const path=await backupHost(cfg,dirname(resources),managedHome,parent)
      await remember({healthBackup:{path,at:Date.now(),config:cfg}})
      return path
    },
    async 'host-confirm'({ack}){
      await requireOffline()
      if(ack!==true)throw Error('请先核实停服记录和备份')
      await pendingStopWrite
      await unlink(stopFile).catch(e=>{if(e.code!=='ENOENT')throw e})
      stopFailed=false
      return true
    },
    async 'host-key'({uid,repeat,ack}){
      await requireOffline()
      if(!ack||!(/^[1-9]\d{0,9}$/.test(uid))||uid!==repeat||Number(uid)>0xffffffff)throw Error('请核对两次输入的 UID 并确认旧 Key 将失效')
      const plan=await keyPlan(),number=Number(uid)
      const selected=await dialog.showSaveDialog(mainWindow,{title:'保存新 Key，请使用新文件名',defaultPath:'联机-'+uid+'-换发.key'})
      if(selected.canceled||!selected.filePath)return false
      if(!selected.filePath.toLowerCase().endsWith('.key'))throw Error('请选择 .key 文件')
      const storePath=await registry(join(managedHome,'remote'),plan.accountsPath,settings.remoteConsole)
      const store=await exists(storePath)?JSON.parse(await readFile(storePath,'utf8')):null
      const row=(store?.registrations ?? store?.invites)?.find(r=>r.uid===number&&!r.revoked)
      if(row&&!row.finished&&!JSON.parse(await readFile(plan.accountsPath,'utf8')).some(r=>r.uid===number))
        await remote.context.provision(plan.accountsPath,{uid:number,name:row.name,id:row.id,credential:randomBytes(32).toString('base64url')})
      const result=await rotate(plan,number,row?.name||'玩家'+uid,selected.filePath)
      if(row){row.finished=Date.now();row.retryUntil=0;await safeWrite(storePath,store)}
      await remember({latestConnectionKey:null})
      await refreshCodes({nameUID:number,name:row?.name})
      return result
    },
    async 'remote-state'() { return remote.info() },
    async 'remote-enable'(values) {
      const instance = selectedInstance()
      if (!instance) throw Error('请先选择服务端实例')
      const settingsValue = remoteSettings({...values, registrationEnabled:true}, {webAdmin:false})
      const prepared = await keyPlan()
      if (remote.info().enabled) {
        if (remote.instance !== instance || remote.settings.registerPort !== settingsValue.registerPort)
          throw Error('更换实例或端口前请先关闭账号入口')
        await remember({remoteConsole: {...settings.remoteConsole,settings: settingsValue}})
        return remote.setRegistration(settingsValue)
      }
      const info = await remote.setup(instance, settingsValue, prepared.accountsPath)
      try { await remember({ remoteConsole: { instance, instanceId:await instanceId(prepared.accountsPath), settings: settingsValue, accountsPath: prepared.accountsPath } }) }
      catch (err) { await remote.close(); throw err }
      return info
    },
    async 'remote-pause'() {
      if (!remote.info().enabled || !settings.remoteConsole) throw Error('账号入口尚未开启')
      const next = {...remote.settings, registrationEnabled:false}
      await remember({remoteConsole:{...settings.remoteConsole,settings:next}})
      metrics.log('已暂停新账号注册，保留玩家登录')
      return remote.setRegistration(next)
    },
    async 'remote-disable'() { await remember({ remoteConsole: null }); await remote.close(); metrics.log('已关闭注册和登录入口'); return true },
    async 'remote-registrations'(args) { return registrationHistory(args) },
    async 'server-update-check'() { if (!clientUpdater) throw new Error('请使用包含更新组件的完整服务端'); return clientUpdater.check() },
    async 'server-update-download'() { if (!clientUpdater) throw new Error('请先更新完整服务端'); return clientUpdater.prepare() },
    async 'server-update-start'() { updateAllowed(); if (!clientUpdater) throw new Error('请先更新完整服务端'); if (service || (settings.config && await localTcp((await json(settings.config)).listen))) throw Error('请先正常停止服务再安装更新'); return clientUpdater.launch() },
    async 'server-update-auto'({ enabled }) { await remember({ clientUpdateCheckOnStart: Boolean(enabled) }); return true },

    async 'connection-endpoints'(values) {
      const config = needConfig()
      const checked = await serverEndpoints(config, values)
      await remember({ connectionEndpoints: { ...settings.connectionEndpoints, [config]: checked } })
      await refreshCodes()
      return true
    },
    async 'open-player-keys'() {
      const cfg = await json(needConfig()), accounts = resolve(dirname(needConfig()), cfg.accounts || 'accounts.json')
      const latest = settings.latestConnectionKey
      const folder = latest?.accountsPath === accounts && await exists(latest.path) ? dirname(latest.path) : playerKeys.exportDirectory(accounts)
      await mkdir(folder, { recursive: true })
      await shell.openPath(folder)
      return true
    },
    async 'enable-android-channel'() {
      updateAllowed()
      await requireOffline()
      const config = settings.sourceConfig || needConfig()
      const result = await enableAndroid(config,executable(server),settings.publicKey,localTcp)
      if (settings.sourceConfig && bundledEngine) {
        const current = await prepareManagedServer(config, settings.config, bundledEngine)
        if (current !== settings.config) await remember({config:current, sourceConfig:null})
      }
      await refreshCodes()
      return result
    },
    async 'export-player-roster'() {
      const config=needConfig()
      const current=()=>{ if(needConfig()!==config)throw Error('实例已切换，请重新导出') }
      const now=new Date(), pad=n=>String(n).padStart(2,'0')
      const date=[now.getFullYear(),pad(now.getMonth()+1),pad(now.getDate())].join('')
      const time=[now.getHours(),now.getMinutes(),now.getSeconds()].map(pad).join('')
      const selection=await dialog.showSaveDialog(mainWindow,{
        title:'导出全部玩家名单，使用新文件名',defaultPath:'玩家名单-'+date+'-'+time+'.xlsx',
        filters:[{name:'Excel 工作簿',extensions:['xlsx']}]
      })
      if(!selection || selection.canceled || !selection.filePath)return null
      current()
      const target=selection.filePath
      const filePath=/[.]xlsx$/i.test(target)?target:target+'.xlsx'
      const {accounts}=await json(config)
      const {names,warning}=await loadPlayerNicknames(config, join(toolkitDir,'tools/python/python.exe'))
      const players=await readRoster(resolve(dirname(config),accounts||'accounts.json'),{names,warning})
      const bytes=rosterXlsx(players)
      const disabled=players.reduce((n,p)=>n+Number(p.disabled),0)
      current()
      let handle
      try {
        handle=await open(filePath,'wx',0o600)
        await handle.writeFile(bytes)
        await handle.sync()
        await handle.close()
      } catch(e) {
        if(handle){
          await handle.close().catch(()=>{})
          await unlink(filePath).catch(()=>{})
        }
        if(e.code==='EEXIST')throw Error('文件已存在，请换一个文件名。原文件已保留。')
        throw Error('无法保存 Excel，请检查所选目录的写入权限和磁盘空间。')
      }
      return {total:players.length,active:players.length-disabled,disabled,warning,filePath}
    },
    async 'connection-codes'({query='',page=1}={}) {
      const config=needConfig()
      const {names,warning}=await loadPlayerNicknames(config, join(toolkitDir,'tools/python/python.exe'))
      if(needConfig()!==config)throw Error('实例已切换，请重新查询')
      return playerCodes({list:true,query,page,names,warning})
    },
    async 'connection-code-show'({uid}) {
      return playerCodes({action:'show',uid})
    },
    async 'connection-code-rotate'({uid,ack}) {
      return playerCodes({action:'rotate',uid,ack})
    },
    async 'connection-code-disable'({uid,ack}) {
      return playerCodes({action:'disable',uid,ack})
    },
    async 'connection-code-create'({uid,name=''}) {
      if (typeof name!=='string'||[...name.trim()].length>16||/[\p{Cc}\p{Cf}<>]/u.test(name))
        throw Error('玩家昵称最多 16 个可显示字符')
      return actions.server['export-connection-key']({uid,name,platform:'pc',codeOnly:true})
    },
    async 'export-connection-key'({ uid, name = '', platform = 'pc',codeOnly=false }) {
      if (!['pc','android'].includes(platform)) throw Error('客户端平台无效')
      if (!/^[1-9]\d{0,9}$/.test(uid) || Number(uid) > 0xffffffff) throw new Error('请输入有效的玩家 UID')
      const config = needConfig(), cfg = await json(config), prepared = await keyPlan(platform), accountsPath = prepared.accountsPath
      const accounts = await exists(accountsPath) ? JSON.parse(await readFile(accountsPath, 'utf8')) : []
      const existing = accounts.some(item => item.uid === Number(uid))
      let running = Boolean(service) || await localTcp(cfg.listen)
      if (!running && cfg.lolo?.working_directory) {
        const nativeConfig = await json(resolve(dirname(config), cfg.lolo.working_directory, 'config.json'))
        running = await localTcp(nativeConfig.GateWay?.OuterAddr || (nativeConfig.GateWay?.OuterIp || '127.0.0.1') + ':' + nativeConfig.GateWay?.OuterPort)
      }
      if (!existing && running) throw new Error('新增玩家请先停止服务，导入或初始化角色后再生成联机 Key')
      if (codeOnly && existing) return playerCodes({action:'show',uid})
      if (codeOnly) await playerCodes()
      const selection = codeOnly ? {canceled:false} : await dialog.showSaveDialog(mainWindow, { title: platform === 'android' ? '保存安卓联机 Key' : '保存玩家联机 Key', defaultPath: (platform === 'android' ? '安卓联机-' : '联机-') + uid + '.key' })
      if (selection.canceled) return false
      if (!running && cfg.lolo && (!existing || platform === 'pc')) {
        const instance = await importInstance(config, bundledEngine)
        await command(instance.executable, ['save-import', 'init', '--database', instance.database]).done
        const python = join(toolkitDir, 'tools/python/python.exe')
        const script = bundled ? join(resources, 'initialize_player.py') : join(repo, 'scripts/initialize_player.py')
        await command(python, ['-B', '-X', 'utf8', script, '--database', instance.database, '--sdk-uid', uid, '--name', name.trim() || '玩家' + uid]).done
      }
      if(codeOnly) {
        const issued=await playerKeys.issue(prepared,{uid,name:name.trim(),codeOnly:true})
        return playerCodes({action:'show',uid,nameUID:issued.uid,name:issued.name})
      }
      try {
        return await issuePlayerKey(prepared, { uid, name: name.trim(), path: selection.filePath })
      } catch (error) {
        if (error.code !== 'EXISTING_CREDENTIAL_REQUIRED') throw error
        const previous = await pick('existingCredential', ['这个 UID 原来的访问码或联机 Key', 'key', 'txt'])
        if (!previous) return false
        const raw = (await readFile(previous, 'utf8')).trim()
        const credential = raw.startsWith('{') ? (await readConnectionKey(previous)).player.access_code : raw
        return issuePlayerKey(prepared, { uid, name: name.trim(), path: selection.filePath, credential })
      }
    },
    async 'initialize-player'({ uid }) {
      if (!/^[1-9]\d{0,9}$/.test(uid) || Number(uid) > 4294967295) throw new Error('请输入有效的数字 UID')
      const config = needConfig()
      const data = await json(config)
      if (service || await localTcp(data.listen)) throw new Error('请先停止本机服务，让账号初始化在离线状态完成')
      const database = await pick('database', ['游戏存档', 'db', 'sqlite', 'sqlite3'])
      if (!database) return
      const script = bundled ? join(resources, 'initialize_player.py') : join(repo, 'scripts', 'initialize_player.py')
      const portablePython = join(toolkitDir, 'tools', 'python', 'python.exe')
      const python = windows ? (await exists(portablePython) ? portablePython : 'python.exe') : 'python3'
      return JSON.parse(await command(python, ['-B', '-X', 'utf8', script,
        '--database', database, '--sdk-uid', uid, '--name', 'UID ' + uid]).done)
    },
    async 'select-key'() {
      const publicKey = await pick('publicKey', ['签名公钥', 'pub', 'pem'])
      if (publicKey) await remember({ publicKey })
      return Boolean(publicKey)
    },
    async create() {
      const folder = await pick('demo', null, true)
      if (!folder) return
      const demo = await mkdtemp(join(folder, 'OverField-local-'))
      const payload = join(demo, 'sample')
      const version = '2026-10-21-14-05-50'
      const serverConfig = join(demo, 'server.json')
      const publicKey = join(demo, 'signing.pub')
      const secretKey = join(demo, 'signing.key')
      await mkdir(payload)
      await writeFile(join(payload, 'readme.txt'), 'OverField local signed package fixture\n')
      await cli(server, ['keygen', '--private', secretKey, '--public', publicKey])
      await cli(server, ['publish', '--input', payload, '--output', join(demo, 'published'),
        '--private', secretKey, '--client-version', version, '--version', '1'])
      await writeFile(serverConfig, JSON.stringify({
        listen: '127.0.0.1:18443', check_listen: '127.0.0.1:18089', accounts: 'accounts.json', pack_dir: 'published'
      }, null, 2))
      await writeFile(join(demo, 'client.json'), JSON.stringify({
        manifest_url: 'http://127.0.0.1:18443/manifest.json', public_key: 'signing.pub', channel: 'cn-pc',
        client_version: version, install_dir: 'installed'
      }, null, 2))
      await remember({ config: serverConfig, publicKey, demo })
      return { path: demo, client: join(demo, 'client.json') }
    },
    async doctor() {
      if (!settings.publicKey) throw new Error('请先选择签名公钥')
      return JSON.parse(await cli(server, ['doctor', '--config', needConfig(), '--public', settings.publicKey]))
    },
    async start() {
      verifyBinding()
      if (clientUpdater?.state.phase === 'restarting') throw Error('正在安装服务端更新');
      if (service) return
      let config = settings.sourceConfig || needConfig()
      if (bundledEngine) {
        const previous = await json(config)
        if (typeof previous.listen === 'string' && await localTcp(previous.listen)) throw new Error('监听地址已被占用，请先停止旧服务')
        const original = config
        await mkdir(app.getPath('userData'), { recursive: true })
        config = await prepareManagedServer(config, join(app.getPath('userData'), 'server-active.json'), bundledEngine)
        if (config !== settings.config || config !== original) await remember({ config, sourceConfig: config === original ? null : original,
          connectionEndpoints: { ...settings.connectionEndpoints, ...(settings.connectionEndpoints?.[original] ? { [config]: settings.connectionEndpoints[original] } : {}) } })
      }
      const { listen, lolo } = await json(config)
      if (typeof listen !== 'string') throw new Error('配置缺少 listen')
      if (await localTcp(listen)) throw new Error('监听地址已被占用')
      let gateway
      if (lolo?.working_directory) {
        const nativeConfig = await json(resolve(dirname(config), lolo.working_directory, 'config.json'))
        gateway = nativeConfig.GateWay?.OuterAddr
        if (typeof gateway !== 'string') throw new Error('游戏服务配置缺少网关地址')
        if (await localTcp(gateway)) throw new Error('游戏网关地址已被占用')
      }
      lastServiceError = ''
      await ensureBilibiliCompatibility(config, { allowWrite: true, probe: localTcp })
      await refreshCodes()
      const onlineEnvironment = await onlinePlayers.prepare(config)
      const mailEnvironment = await serverMail.prepare(config)
      transport=null;saveStats=null;bootError=''
      const task = command(executable(server), ['serve', '--config', config, '--stop-stdin'],
        { persistent: true, onOutput:feedTelemetry, env: { ...process.env, ...onlineEnvironment, ...mailEnvironment } })
      service = { ...task, address: listen, gateway }
      metrics.start()
      task.done.then(()=>metrics.stop(false),()=>metrics.stop(true))
      task.done.catch(async err => {
        lastServiceError=fileError(err)
        stopFailed=true
        pendingStopWrite=safeWrite(stopFile,{at:Date.now(),saveStats}).catch(()=>{})
        await pendingStopWrite
      }).finally(() => {
        if (service?.child === task.child) service = undefined
        send()
      })
      task.child.once('spawn', send)
      for(let i=0;i<150;i++){
        if(service?.child!==task.child){await task.done;throw Error('服务提前退出，请检查端口与实例')}
        if(await localTcp(listen)&&(!gateway||await localTcp(gateway))){
          if(service?.child===task.child){
            metrics.log('资源与会话服务、游戏网关已就绪')
            if(existsSync(resumeFile)){
              const intent=await json(resumeFile).catch(()=>null)
              if(intent?.instance===selectedInstance()&&[intent.fromVersion,intent.toVersion].includes(product.version))
                await unlink(resumeFile).catch(()=>{})
            }
            return true
          }
        }
        await new Promise(r=>setTimeout(r,200))
      }
      throw Error('服务进程已启动，30 秒内未确认两个监听端口，暂不确认恢复完成')
    },
    async 'server-gameplay-options'() {
      const instance = await importInstance(settings.config)
      return gameplayOptions(instance.dataDirectory)
    },
    async 'server-gameplay-option-set'({ key, enabled }) {
      if (service) throw new Error('请先正常停止当前服务')
      const instance = await importInstance(settings.config)
      await setGameplayOption(instance.dataDirectory, key, enabled)
      return gameplayOptions(instance.dataDirectory)
    },
    async 'server-redemption-create'(definition) { return serverMail.createCode(definition,{ running:Boolean(service), config:settings.config }) },
    async 'server-wardrobe-preview'({ uid }) { return serverMail.wardrobe(uid, null, { running:Boolean(service), config:settings.config }) },
    async 'server-wardrobe-all'() { return serverMail.wardrobeAll({ running:Boolean(service), config:settings.config }) },
    async 'server-wardrobe-status'({ uid }) {
      const id = Number(uid)
      if (!Number.isSafeInteger(id) || id <= 0 || id > 0xffffffff) throw new Error('请输入有效的玩家 UID')
      return serverMail.request(serverMail.active({ running:Boolean(service), config:settings.config }), 'wardrobe-status', { uid:id })
    },
    async 'server-wardrobe-apply'({ uid, sha256 }) { return serverMail.wardrobe(uid, sha256, { running:Boolean(service), config:settings.config }) },
    async 'server-host-events'({ operation, target, id, text } = {}) {
      if (!['state','preview','schedule','cancel','announce'].includes(operation)) throw new Error('未知的操作')
      const cur = serverMail.active({running:Boolean(service),config:settings.config})
      return serverMail.request(cur, 'events-'+operation, {event:{target,id,text}})
    },
    async 'server-mail-state'({ page = 0 } = {}) { return serverMail.state({ running:Boolean(service), config:settings.config }, page) },
    async 'server-mail-preview'(content) { return serverMail.preview(content,{ running:Boolean(service), config:settings.config }) },
    async 'server-mail-send'({ id } = {}) { return serverMail.send(id,{ running:Boolean(service), config:settings.config }) },
    async 'server-mail-discard'({ id } = {}) { return serverMail.discard(id,{ running:Boolean(service), config:settings.config }) },
    async 'server-online-players'() {
      return onlinePlayers.read({ running: Boolean(service), config: settings.config })
    },
    async stop() {
      if (!service) return
      const current = service
      current.stop()
      try{await current.done}catch{
        throw Error('服务异常退出，保存未确认。请先备份并检查实例，自动更新已暂停')
      }
      if (service === current) service = undefined
    },
    async publish({ version, clientVersion }) {
      if (!/^[1-9]\d{0,14}$/.test(version) || !/^\d{4}(-\d{2}){5}$/.test(clientVersion)) throw new Error('检查版本编号和客户端版本格式')
      const config = needConfig()
      const { pack_dir } = await json(config)
      if (typeof pack_dir !== 'string') throw new Error('配置缺少 pack_dir')
      const input = await pick('source', null, true)
      if (!input) return
      const key = await pick('private', ['签名私钥', 'key', 'pem'])
      if (!key) return
      await cli(server, ['publish', '--input', input, '--output', resolve(dirname(config), pack_dir),
        '--private', key, '--client-version', clientVersion, '--version', version])
      return { version }
    },
    async account({ uid }) {
      if (!/^[1-9]\d{0,9}$/.test(uid) || Number(uid) > 4294967295) throw new Error('请输入有效的数字 UID')
      const config = needConfig()
      const { accounts } = await json(config)
      if (typeof accounts !== 'string' || !accounts) throw new Error('配置缺少 accounts')
      const selection = await dialog.showSaveDialog(mainWindow, {
        title: '保存访问码（仅交给对应玩家）', defaultPath: 'access-' + uid + '.key'
      })
      if (selection.canceled) return
      const handle = await open(selection.filePath, 'wx', 0o600)
      let issued = false
      try {
        const token = await cli(server, ['account-add', '--accounts', resolve(dirname(config), accounts), '--uid', uid])
        issued = true
        await handle.writeFile(token, 'utf8')
      } finally {
        await handle.close()
        if (!issued) await unlink(selection.filePath)
      }
      return { path: selection.filePath }
    },
    async 'audit-migration'() {
      const input = await pick('capture', ['账号或家园备份 ZIP', 'zip'])
      if (!input) return
      const database = await pick('database', ['游戏存档', 'db', 'sqlite', 'sqlite3'])
      if (!database) return
      return inspectEquipment(input, { database })
    },
    async 'batch-import-state'() { return batchImport.state() },
    async 'batch-import-preview'({directory=false}={}) {
      if(typeof directory!=='boolean') throw new Error('文件选择类型无效')
      const input=await pick('batchImportInput',directory?null:['账号备份或专用补充合集','zip'],directory)
      return input ? batchImport.preview(input,directory?'folder':'file') : false
    },
    async 'batch-import-apply'({token}={}) {
      if(service) throw new Error('请先正常退出游戏并停止服务，再全部执行')
      return batchImport.apply(token)
    },
    async 'batch-import-open-keys'() {const prepared=await keyPlan();return shell.openPath(playerKeys.exportDirectory(prepared.accountsPath))},
    async 'import-preview'() {
      const archive = await pick('capture', ['账号或家园备份 ZIP', 'zip'])
      return archive ? accountImport.preview(archive) : false
    },
    async 'import-apply'({ replaceExisting = false, owner, uid }) {
      if (service) throw new Error('请先正常退出游戏并停止服务，再导入账号')
      const name = accountImport.pending?.value.name || ''
      const receipt = await accountImport.apply(replaceExisting, { owner, uid })
      if (receipt.kind !== 'garden') {
        try { receipt.connection_key = await issuePlayerKey(await keyPlan(), { uid: receipt.uid, name }) }
        catch (error) { receipt.key_warning = '账号已导入，联机 Key 尚未生成：' + error.message }
      }
      return receipt
    },
    async 'import-world-history'() {
      if (service) throw new Error('请先正常退出游戏并停止服务，再补充探索历史')
      return accountImport.worldHistory()
    },
    async 'entrance-policy'({ mode }) {
      if (service) throw new Error('请先停止服务，再修改入口模式')
      return accountImport.policy(mode)
    },
    async snapshot({ mode }) {
      if (!['backup', 'verify', 'stage-restore'].includes(mode)) throw new Error('无效操作')
      const script = bundled ? join(resources, 'save_snapshot.py') : join(repo, 'scripts', 'save_snapshot.py')
      const cfg = needConfig()
      let args
      if (mode === 'backup') {
        const { accounts } = await json(cfg)
        if (typeof accounts !== 'string' || !accounts) throw new Error('配置缺少账号存储路径')
        const { database } = await importInstance(cfg, bundledEngine)
        const parent = await pick('snapshotParent', null, true)
        if (!parent) return
        const target = join(parent, 'snapshot-' + new Date().toISOString().replaceAll(':', '-'))
        args = ['--database', database, '--accounts', resolve(dirname(cfg), accounts), '--output', target]
      } else {
        const snapshot = await pick('snapshot', null, true)
        if (!snapshot) return
        if (mode === 'verify') args = [snapshot]
        else {
          const parent = await pick('restoreParent', null, true)
          if (!parent) return
          args = ['--output', join(parent, 'restore-' + new Date().toISOString().replaceAll(':', '-')), snapshot]
        }
      }
      const portablePython = join(toolkitDir, 'tools', 'python', 'python.exe')
      const python = windows ? (await exists(portablePython) ? portablePython : 'python.exe') : 'python3'
      const reply = await command(python, ['-B', '-X', 'utf8', script, mode, '--config', cfg, ...args]).done
      return { path: mode === 'verify' ? undefined : reply.trim() }
    }
  },
}

ipcMain.handle('desktop:action', async (event, name, args) => {
  if (event.sender !== mainWindow?.webContents || event.senderFrame !== event.sender.mainFrame ||
      !event.senderFrame.url.startsWith(pathToFileURL(page).href + '?')) return { error: '会话不可用' }
  const handlers = actions[role]
  if (!Object.hasOwn(handlers, name)) return { error: '此窗口不支持该操作' }
  const handler = handlers[name]
  if (name === 'state') { try { return { value: await profile() } } catch (error) { return { error: fileError(error) } } }
  if (role === 'server' && ['server-online-players', 'server-mail-state', 'server-gameplay-options','remote-state','host-summary','host-metrics'].includes(name)) {
    try { return { value: await handler(args || {}) } } catch (error) { return { error: fileError(error) } }
  }
  try { if(role==='server'&&!['host-bind','select-config'].includes(name))verifyBinding(); return { value: await runExclusive(() => handler(args)) } }
  catch (err) { return { error: fileError(err) } }
})

async function resumeRemoteUpdate() {
  let intent
  try { intent = await json(resumeFile) } catch { return }
  updateAllowed()
  if (intent.instance !== selectedInstance() || !Number.isSafeInteger(intent.at) ||
      intent.at > Date.now() + 5000 || Date.now() - intent.at > 30 * 60000) return
  const journal = await json(join(dirname(resources), '.server-update.json')).catch(() => ({}))
  const updated = product.version === intent.toVersion && journal.phase === 'committed' && journal.version === intent.toVersion
  const oldAvailable = product.version === intent.fromVersion && journal.phase !== 'applying'
  if (!updated && !oldAvailable) {bootError='更新版本与恢复记录不符，请核对后手动启动。';return}
  if((intent.attempts||0)>=2){bootError='已停止自动重试。请检查实例与端口后手动启动。';return}
  await atomicJSON(resumeFile,{...intent,attempts:(intent.attempts||0)+1})
  remoteResumeMessage='正在启动实例并检查网关'
  await runExclusive(() => actions.server.start())
  remoteResumeMessage = updated ? '更新已安装，原实例和游戏网关已就绪。' : '更新未完成，原版实例和游戏网关已恢复。'
  send()
}

app.whenReady().then(async () => {
  const read=await loadSettings(stateFile)
  settings=read.data; recovered=read.recovered
  stopFailed=await exists(stopFile)
  if(stopFailed)saveStats=(await json(stopFile).catch(()=>null))?.saveStats||null
  mainWindow = new BrowserWindow({
    title: product.name, width: 1180, height: 800, minWidth: 940, minHeight: 640,
    autoHideMenuBar: true, backgroundColor: '#131419',
    webPreferences: { preload: join(here, 'preload.cjs'), sandbox: true, contextIsolation: true, nodeIntegration: false }
  })
  mainWindow.webContents.setWindowOpenHandler(() => ({ action: 'deny' }))
  mainWindow.webContents.on('will-navigate', event => event.preventDefault())
  const config = settings.remoteConsole
  // A legacy private enrollment listener must never silently become public.
  if (!needsChoice() && config?.settings?.registrationEnabled === true && config.instance === selectedInstance()) {
    try { await remote.setup(config.instance, config.settings, config.accountsPath) }
    catch (err) { remote.context.report(err) }
  }
  await mainWindow.loadFile(page, { query: { role } })
  try { await resumeRemoteUpdate() } catch (err) { bootError='未能确认更新后恢复，已保留重启记录。请检查实例并启动。';remote.context.report(err) }
  if (clientUpdater) setTimeout(async () => {
    if (!busy && !quitting && !await clientUpdater.restorePrepared().catch(()=>false) && settings.clientUpdateCheckOnStart !== false) void clientUpdater.check().catch(() => {})
  }, 1800).unref()
  if (clientUpdater) setTimeout(() => void cleanupHelpers(updateHome), 3000).unref()
})

app.on('window-all-closed', () => app.quit())
let drainComplete = false
app.on('before-quit', event => {
  if (drainComplete) return
  if (quitting) {
    event.preventDefault()
    return
  }
  capture?.updater.cancel()
  clientUpdater?.cancel()
  if (!(service || capture?.current || capture?.analysisTask || gameSession || offline?.running || foreground || activeCommands.size)) return
  event.preventDefault()
  quitting = true
  const tasks = [service, capture?.current || capture?.analysisTask, gameSession, foreground && { done: foreground, stop() {} }].filter(Boolean)
  const pending = [...tasks, ...activeCommands]
  void (async () => {
    try {
      await offline?.stop()
    } catch (error) {
      console.error('Offline shutdown failed', error)
    }
    for (const task of tasks) {
      try { task.stop() } catch (error) { console.error('Task shutdown failed', error) }
    }
    await Promise.allSettled(pending.map(task => task.done))
    await pendingStopWrite
    drainComplete = true
    app.quit()
  })()
})
