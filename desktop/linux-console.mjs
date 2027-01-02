import {execFile} from 'node:child_process'
import {randomUUID} from 'node:crypto'
import {readFile,readdir,mkdir,stat,realpath,cp} from 'node:fs/promises'
import {join,dirname,extname} from 'node:path'
import {fileURLToPath} from 'node:url'
import {promisify} from 'node:util'
import {initializeHost} from './bootstrap.mjs'
import {importInstance} from './account-import.mjs'
import {PlayerKeys} from './server-connection.mjs'
import {loadPlayerNicknames} from './player-nicknames.mjs'
import {readRoster} from './direct-admin.mjs'
import {rosterXlsx} from './roster-xlsx.mjs'
import {enableAndroid} from './android-channel.mjs'
import {safeWrite} from './care.mjs'
import {LinuxOperations,operationNames} from './linux-operations.mjs'
import {LinuxStorage,storageNames} from './linux-storage.mjs'
import {LinuxUpdater} from './linux-updater.mjs'

const run = promisify(execFile)
const fail = (status,message) => Object.assign(Error(message),{status})
const read = async path => JSON.parse(await readFile(path,'utf8'))
const file = (name,bytes) => ({name,data:Buffer.from(bytes).toString('base64')})
const checkUid = value => {
  if(!/^[1-9]\d{0,9}$/.test(String(value)) || Number(value)>4294967295) throw fail(400,'请核对 UID。')
  return Number(value)
}

// Load Vite's exact output at startup. Only the management listener gets
// these static assets. No URL ever becomes an input to fs.readFile().
export async function consoleAssets(assets) {
  const base = fileURLToPath(new URL('./rendered/',import.meta.url))
  const index = await readFile(join(base,'index.html'),'utf8')
  const types={'.css':'text/css','.js':'text/javascript','.webp':'image/webp','.png':'image/png','.woff2':'font/woff2','.svg':'image/svg+xml'}
  const directory=join(base,'assets')
  for(const entry of await readdir(directory,{withFileTypes:true})) {
    const type=types[extname(entry.name)]
    if (entry.isFile() && type && /^[\w.-]+$/.test(entry.name))
      assets.set('/assets/'+entry.name,[type,await readFile(join(directory,entry.name))])
  }
  const entry=index.match(/src="\.?(\/assets\/[\w.-]+\.js)"/)?.[1]
  const style=index.match(/href="\.?(\/assets\/[\w.-]+\.css)"/)?.[1]
  if (!assets.has(entry) || !assets.has(style)) throw Error('Rebuild the desktop renderer before packaging.')
  const loader = assets.get('/panel.js')
  loader[1] = loader[1].replace('__CONSOLE_MODULE__',entry).replace('__CONSOLE_STYLE__',style)
}

export class LinuxConsole {
  constructor(host) {
    this.host=host
    this.operations=new LinuxOperations(host)
    this.storage=new LinuxStorage(host)
    this.updater=new LinuxUpdater(host)
    this.keys = new PlayerKeys({root:join(host.home,'player-keys'),createAccount:async (path,uid) => {
      const r = await run(host.binary,['account-add','--accounts',path,'--uid',String(uid)],{windowsHide:true,timeout:15000})
      return r.stdout
    }})
  }
  async state() {
    const h=this.host, cfg=await read(h.config)
    const world=await importInstance(h.config)
    return {
      role:'server',version:h.product.version,releaseChannel:h.product.releaseChannel,windows:false,
      config:{path:'world/server.json',listen:cfg.listen,verifier:cfg.check_listen,lolo:true,tls:!!cfg.tls_cert,
        android:!!cfg.pack_channels?.['cn-android'],accounts:'world/accounts.json',
        entranceMode:world.allAccountOpen?'full':world.mode,allAccountOpen:world.allAccountOpen},
      publicKey:'world/signing.pub',running:!!h.task,listening:await h.ready(),toolkit:true,
      health:{transport:h.task?h.transport:null,saveStats:h.saveStats,stopFailed:h.stopFailed,backup:h.healthBackup,
        bootError:h.startFailed?'启动失败，请检查服务端口和配置。':'',autoStart:h.settings.autoStart},
      connectionEndpoints:h.settings.endpoints,connectionEndpointSource:'saved',
      latestConnectionKey:this.latest,codeHealth:h.codeHealth
    }
  }
  async invoke(name,args) {
    const h=this.host
    if (typeof name !== 'string' || !args || Array.isArray(args) || typeof args!=='object') throw fail(400,'操作参数无效。')
    if(name==='state') return this.state()
    if(name==='host-metrics') return h.metrics.sample(h.root,await this.players(),h.task?h.transport:null,h.settings.limit)
    if(name==='server-online-players') return this.players()
    if(name==='remote-state') return {...h.remote.info(),enabled:h.settings.web.registrationEnabled}
    if(name==='remote-registrations') {
      const {registrations,page,pages,total,registrationUsed,registrationLimit,accepting}=await h.remote.admin('/api/state',args)
      return {registrations,page,pages,total,registrationUsed,registrationLimit,accepting}
    }
    return h.exclusive(async()=>{
      const result=await this.action(name,args)
      const event = {'host-backup':'已保存实例备份','connection-endpoints':'玩家连接地址已保存',
        'host-capacity':'连接设置已保存','activity-apply':'活动策略已更新','host-key':'已换发玩家 Key',
        'server-mail-send':'全服邮件已提交','publish':'已发布签名资源包','import-apply':'已导入玩家存档',
        'batch-import-apply':'已执行批量导入','remote-enable':'已开放自助注册','remote-disable':'已暂停自助注册'}
      if(Object.hasOwn(event,name)) h.metrics.log(event[name])
      return result ?? null
    })
  }
  players() {
    const h=this.host
    return h.online.read({running:!!h.task,config:h.config})
  }
  async action(name,args) {
    const h=this.host
    if(operationNames.includes(name)) return this.operations.invoke(name,args)
    if(storageNames.includes(name)) return this.storage.invoke(name,args)
    if(['start','restart','stop'].includes(name)) { await h.operate(name); return true }
    if(['linux-update-verify','linux-update-check','linux-update-download','linux-update-install'].includes(name))
      return this.updater.invoke(name.slice(13),args)
    switch(name) {
      case 'remote-enable':
      case 'remote-disable': {
        const open=name==='remote-enable'
        if (open && args.registerPort!==h.settings.web.registerPort) throw fail(400,'端口变化请先修改 state/linux.json 并重启。')
        await h.admin('/api/settings/registration',{registrationEnabled:open,
          registrationLimit:open ? args.registrationLimit : h.settings.web.registrationLimit,
          registerOrigin:open ? args.registerOrigin : h.settings.web.registerOrigin})
        return {...h.remote.info(),enabled:open}
      }
      case 'host-confirm':
        await h.offline()
        if (args.ack!==true) throw fail(400,'请先确认已检查存档。')
        h.stopFailed=false
        return true
      case 'host-capacity':
      case 'connection-endpoints': {
        const {limit,grace,autoStart,endpoints}=h.settings
        await h.admin('/api/settings/game',name==='host-capacity'
          ? {endpoints,limit:args.limit,grace:args.grace,autoStart:args.autoStart??autoStart}
          : {endpoints:args,limit,grace,autoStart})
        return true
      }
      case 'doctor':
        return JSON.parse((await run(h.binary,['doctor','--config',h.config,'--public',h.publicKey],{windowsHide:true,timeout:30000})).stdout)
      case 'enable-android-channel':
        await h.offline()
        return enableAndroid(h.config,h.binary,h.publicKey,h.probe)
      case 'select-config':
        return {notice:'本实例使用 world/server.json。监听 '+h.address+'，游戏网关 '+h.gateway+'，会话上限 '+h.settings.limit+'。每套解压目录独立运行。'}
      case 'open-config-folder':
        return {notice:'配置位于 world/server.json 和 world/game/config.json。管理设置位于 state/linux.json。将导入文件放入 state/inbox，下次选择时可见。'}
      case 'select-key':
        return {download:file('signing.pub',await readFile(h.publicKey))}
      case 'create':
        return this.createTest()
      case 'host-key': {
        const uid=checkUid(args.uid)
        const result=await h.admin('/api/accounts/reissue',{uid,repeat:args.repeat,ack:args.ack})
        this.latest=null
        return {uid,download:file('journey-'+uid+'.key',JSON.stringify(result.key,null,2))}
      }
      case 'export-player-roster': {
        await h.codes()
        const directory=await loadPlayerNicknames(h.config,h.python)
        const players=await readRoster(h.accounts,directory)
        const disabled=players.filter(p=>p.disabled).length
        const filePath='journey-players.xlsx'
        return {total:players.length,active:players.length-disabled,disabled,warning:directory.warning,filePath,
          download:file(filePath,rosterXlsx(players))}
      }
      case 'connection-codes':
        return h.admin('/api/accounts/list',args)
      case 'connection-code-show':
      case 'connection-code-rotate':
      case 'connection-code-disable': {
        const uid=checkUid(args.uid),action=name.slice('connection-code-'.length)
        if(action!=='show' && args.ack!==true) throw fail(400,'请确认原连接码将失效。')
        return h.codes({action,uid,ack:args.ack}).catch(()=>{throw fail(409,'请确认 UID 已登记并检查连接码状态。')})
      }
      case 'connection-code-create':
      case 'export-connection-key':
      case 'account':
        return this.issue(name,args)
      case 'open-player-keys':
        return {notice:'个人 Key 保存在本机浏览器下载目录。服务器侧导出记录位于 state/player-keys，请妥善保管。'}
      default:throw fail(404,'没有此管理操作。')
    }
  }
  async issue(action,args) {
    const h=this.host, uid=checkUid(args.uid), name=String(args.name||'').trim()
    if ([...name].length>16 || /[\p{Cc}\p{Cf}<>]/u.test(name)) throw fail(400,'请核对昵称。')
    const codeOnly=action==='connection-code-create'
    const platform=args.platform || 'pc'
    if(!['pc','android'].includes(platform)) throw fail(400,'不支持该平台。')
    const plan=await h.plan(platform)
    const existing=(await read(h.accounts)).some(v=>v.uid===uid)
    if(existing && codeOnly) return h.codes({action:'show',uid})
    if(!existing) {
      await h.offline()
      if(action!=='account')
        await run(h.python,['-I','-B','-X','utf8',join(h.resources,'initialize_player.py'),'--database',h.instance.database,
          '--sdk-uid',String(uid),'--name='+(name||'玩家'+uid)],{windowsHide:true,timeout:60000})
    }
    if(action==='account' && existing) throw fail(409,'此 UID 已有账号。')
    let result
    try {
      result=await this.keys.issue(plan,{uid,name,codeOnly,credential:typeof args.credential==='string'?args.credential:''})
    } catch(e) {
      if(e.code==='EXISTING_CREDENTIAL_REQUIRED') throw fail(409,'请提供该 UID 原有的访问码或 Key 文件。')
      throw e
    }
    if(codeOnly) return h.codes({action:'show',uid,nameUID:uid,name})
    await h.codes({nameUID:uid,name})
    const key=await read(result.path)
    const path=action==='account'?'access-'+uid+'.key':'journey-'+platform+'-'+uid+'.key'
    this.latest={path,name,uid}
    return {path,name,uid,download:file(path,action==='account'?key.player.access_code:JSON.stringify(key,null,2))}
  }

  async createTest() {
    const h=this.host
    await h.offline()
    const tests=join(h.home,'test-instances')
    await mkdir(tests,{recursive:true,mode:0o700})
    if(await realpath(tests)!==tests || (await readdir(tests)).length>=3)
      throw fail(409,'请先整理 state/test-instances 下的测试实例，最多保留三份。')
    const name=randomUUID()
    const root=join(tests,name)
    await mkdir(root,{mode:0o700})
    // Copy only managed program files. Never clone a live database, secrets,
    // or the parent state folder into a new instance.
    const manifest=await read(join(h.root,'app-files.json'))
    for(const item of manifest.files) {
      if (!/^(resources|licenses|docs|sources)\/|^(start\.sh|journey-server\.service)$/.test(item.path) ||
          item.path.split('/').some(n=>['.','..',''].includes(n)) || /[\\:]/.test(item.path)) throw fail(400,'清单路径无效。')
      const src=join(h.root,item.path)
      if (await realpath(src)!==src || !(await stat(src)).isFile()) throw fail(400,'请核对程序文件。')
      const dest=join(root,item.path)
      await mkdir(dirname(dest),{recursive:true})
      await cp(src,dest,{force:false,errorOnExist:true})
    }
    await safeWrite(join(root,'app-files.json'),manifest)
    const env=process.env.OVERFIELD_APP_DATA
    try { await initializeHost(root) } finally {
      if(env===undefined) delete process.env.OVERFIELD_APP_DATA
      else process.env.OVERFIELD_APP_DATA=env
    }
    return {client:'state/test-instances/'+name,notice:'独立实例已生成。请先运行该目录下的 ./start.sh --init 生成管理员密钥。切勿与原服共用监听端口。'}
  }
}
