import { publishAndroid } from './android-channel.mjs'
import {loadSettings} from './care.mjs'
import { generateKeyPairSync, randomBytes, randomUUID } from 'node:crypto'
import { execFile } from 'node:child_process'
import { access, cp, lstat, mkdir, mkdtemp, readFile, rename, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { promisify } from 'node:util'

const run = promisify(execFile)
const executable = name => process.platform === 'win32' ? name + '.exe' : name
const read = async path => JSON.parse((await readFile(path,'utf8')).replace(/^\uFEFF/,''))
const write = (path, value) => writeFile(path, JSON.stringify(value,null,2)+'\n',{flag:'wx',mode:0o600})
const exists = path => access(path).then(()=>true, error=>{if(error.code==='ENOENT')return false;throw error})

export async function initializeHost(root) {
  const world = join(root,'world')
  const roaming = join(root,'state','roaming')
  process.env.OVERFIELD_APP_DATA = roaming
  const settingsDir = join(roaming,'OverField Desktop','server')
  const settingsPath = join(settingsDir,'settings.json')
  const {data:settings}=await loadSettings(settingsPath)
  if (!(await exists(world))) {
    if (settings.config || await exists(join(root,'gui-private-setup.json'))) throw Error('原实例目录缺失，请从备份恢复 world。')
    const stage = await mkdtemp(join(root,'.world-init-'))
    try {
      const component = join(root,'resources','game-server')
      const gateway = join(root,'resources','core',executable('overfield-server'))
      const native = await read(join(component,'template.json'))
      const game = join(stage,'game'), data = join(game,'data')
      await mkdir(join(game,'db'),{recursive:true})
      await cp(join(component,'data'),data,{recursive:true})
      const keys = generateKeyPairSync('rsa',{modulusLength:2048,privateKeyEncoding:{type:'pkcs1',format:'pem'},publicKeyEncoding:{type:'spki',format:'pem'}})
      await writeFile(join(data,'PrivateKey.pem'),keys.privateKey,{flag:'wx',mode:0o600})
      await writeFile(join(data,'PublicKey.pem'),keys.publicKey,{flag:'wx'})
      native.GucooingApiKey = randomBytes(32).toString('hex')
      native.Resources = {ResourcePath:'../../resources/game-server/Resource',DataPath:'./data'}
      native.HttpNet = {...native.HttpNet,InnerIp:'127.0.0.1',InnerPort:'50161',Tls:false}
      native.GateWay = {...native.GateWay,OuterIp:'127.0.0.1',OuterPort:50160,OuterAddr:'127.0.0.1:50160',CheckToken:true,CheckUrl:'http://127.0.0.1:18089/check-sdk-token'}
      native.Game = {...native.Game,AllAccountOpen:true}
      await write(join(game,'config.json'),native)
      await write(join(stage,'accounts.json'),[])
      await write(join(stage,'server-instance.json'),{schema:1,instance_id:randomUUID().replaceAll('-','')})
      await run(gateway,['keygen','--private',join(stage,'signing.key'),'--public',join(stage,'signing.pub')],{windowsHide:true})
      const payload=join(stage,'published-input')
      await mkdir(payload)
      await writeFile(join(payload,'welcome.txt'),'miaomiao Journey Server\n',{flag:'wx'})
      const packs={'cn-pc':['published','2026-10-21-14-05-50'],'cn-bilibili-pc':['published-bilibili','2026-10-21-14-06-13']}
      for (const [channel,[dir,program]] of Object.entries(packs))
        await run(gateway,['publish','--input',payload,'--output',join(stage,dir),'--private',join(stage,'signing.key'),'--channel',channel,'--client-version',program,'--version','1'],{windowsHide:true})
      await publishAndroid(stage,gateway,(await readFile(join(stage,'signing.pub'),'utf8')).trim())
      await write(join(stage,'server.json'),{listen:'127.0.0.1:18443',check_listen:'127.0.0.1:18089',accounts:'accounts.json',pack_dir:'published',pack_channels:{'cn-bilibili-pc':'published-bilibili','cn-android':'published-android'},lolo:{executable:'../resources/game-server/'+executable('Lolo'),working_directory:'game'}})
      await run(join(component,executable('Lolo')),['save-import','init','--database',join(game,'db','lolo.db')],{cwd:game,windowsHide:true})
      try { await rename(stage,world) } catch(error) { if (!(await exists(join(world,'server.json')))) throw error }
    } finally { await rm(stage,{force:true,recursive:true}) }
  }
  if (!(await lstat(world)).isDirectory() || !await exists(join(world,'server.json'))) throw Error('实例不完整，请恢复原 world 目录。')
  await mkdir(settingsDir,{recursive:true})
  if (!settings.config) {
    const path = settingsPath+'.'+randomUUID()+'.tmp'
    await write(path,{...settings,config:join(world,'server.json'),publicKey:join(world,'signing.pub')})
    await rename(path,settingsPath)
  }
}

