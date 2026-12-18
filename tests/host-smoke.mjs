import { spawn, execFileSync } from 'node:child_process'
import { createInterface } from 'node:readline'
import { dirname,join,resolve } from 'node:path'
import { readFile,writeFile,mkdir,stat,readdir,copyFile,mkdtemp,rm } from 'node:fs/promises'
import { createHash } from 'node:crypto'
import { setTimeout as delay } from 'node:timers/promises'
import { pathToFileURL } from 'node:url'
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { createServer } from 'node:net'
const source=resolve(process.argv[2])
const scratch=await mkdtemp(join(tmpdir(),'journey-host-smoke-'))
const root=join(scratch,'server')
const manifest=JSON.parse(await readFile(join(source,'app-files.json'),'utf8'))
assert.equal(manifest.kind,'server_package')
for(const row of manifest.files){
  const dest=resolve(root,row.path)
  if(!dest.startsWith(root+String.fromCharCode(92)) || !['resources','runtime','licenses','docs','服务端管理.exe','README.md','Release-notes.md'].includes(row.path.split('/')[0])) throw Error('Invalid test input')
  await mkdir(dirname(dest),{recursive:true})
  await copyFile(join(source,row.path),dest)
}
const env={...process.env,APPDATA:join(root,'qa-appdata'),OVERFIELD_NATIVE_BRIDGE:'1'}
const config=join(root,'world/server.json'), game=join(root,'world/game'), settings=join(root,'state/roaming/OverField Desktop/server/settings.json')
const { initializeHost }=await import(pathToFileURL(join(root,'resources/app/bootstrap.mjs')))
await initializeHost(root)
const json=async p=>JSON.parse(await readFile(p,'utf8'))
const save=async (p,v)=>writeFile(p,JSON.stringify(v,null,2))
const sockets=await Promise.all(Array.from({length:5},()=>new Promise((ok,fail)=>{const s=createServer();s.once('error',fail);s.listen(0,'127.0.0.1',()=>ok(s))})))
const ports=sockets.map(s=>s.address().port)
await Promise.all(sockets.map(s=>new Promise(ok=>s.close(ok))))
let cfg=await json(config);cfg.listen='127.0.0.1:'+ports[0];cfg.check_listen='127.0.0.1:'+ports[1];await save(config,cfg)
let native=await json(join(game,'config.json'))
Object.assign(native.GateWay,{OuterAddr:'127.0.0.1:'+ports[2],OuterPort:ports[2],CheckUrl:'http://127.0.0.1:'+ports[1]+'/check-sdk-token'})
native.HttpNet.InnerPort=String(ports[3]);native.LogServer.OuterAddr='127.0.0.1:'+ports[4];native.LogServer.OuterPort=ports[4];await save(join(game,'config.json'),native)
await save(settings,{...await json(settings),clientUpdateCheckOnStart:false})
assert.deepEqual(await json(join(root,'world/accounts.json')),[])
const accounts=join(root,'world/accounts.json'), gw=join(root,'resources/core/overfield-server.exe')
const args=['account-add','--accounts',accounts,'--uid','42']
const code=execFileSync(gw,args,{encoding:'utf8',windowsHide:true}).trim()
const {preparePlayerKey,PlayerKeys}=await import(pathToFileURL(join(root,'resources/app/server-connection.mjs')))
const plan=await preparePlayerKey(config,join(root,'world/signing.pub'))
assert.deepEqual(plan.candidate.profiles.map(x=>x.channel).sort(),['cn-bilibili-pc','cn-pc'])
const mobile=await preparePlayerKey(config,join(root,'world/signing.pub'),undefined,'android')
assert.deepEqual(mobile.candidate.profiles.map(p=>p.channel),['cn-android'])
await new PlayerKeys({root:join(root,'state/qa-keys')}).issue(plan,{uid:42,name:'Test',credential:code,path:join(root,'state/test.key')})
const protect=['world/accounts.json','world/signing.key','world/signing.pub','world/server-instance.json','world/game/data/PrivateKey.pem','world/game/db/lolo.db','state/test.key']
const snapshot=async()=>Object.fromEntries(await Promise.all(protect.map(async p=>[p,createHash('sha256').update(await readFile(join(root,p))).digest('hex')])))
const before=await snapshot();await initializeHost(root);assert.deepEqual(await snapshot(),before)
const proc=spawn(join(root,'runtime/node.exe'),[join(root,'resources/app/main.mjs'),'--role=server'],{cwd:root,env,windowsHide:true,stdio:['pipe','pipe','pipe']})
let err='',seq=0;proc.stderr.on('data',b=>err=(err+b).slice(-3500))
const callbacks=new Map();let ready
const readyP=new Promise((ok,fail)=>{ready=ok;proc.once('exit',code=>fail(Error('Manager exited '+code+' '+err)))})
createInterface({input:proc.stdout}).on('line',line=>{let x;try{x=JSON.parse(line)}catch{return}
 if(x.kind==='ready')ready();if(x.kind==='result'&&callbacks.has(x.id)){callbacks.get(x.id)(x.value);callbacks.delete(x.id)}
})
async function action(name,args={}){
 const id=++seq;let timer
 try{return await new Promise((ok,fail)=>{timer=setTimeout(()=>fail(Error('timeout '+name+' '+err)),30000);callbacks.set(id,value=>{if(value?.error)fail(Error(name+' '+value.error));else ok(value?.value)});proc.stdin.write(JSON.stringify({kind:'invoke',id,name,args})+'\n')})}finally{clearTimeout(timer)}
}
try {
 await readyP
 const state=await action('state');assert.equal(state.version,manifest.version);assert.equal(state.clientUpdate.phase,'idle')
 const codes=await action('connection-codes',{query:'42'})
 assert.equal(codes.active,1)
 assert.equal(codes.android,true)
 assert.equal(codes.players[0].uid,42)
 assert.equal('code' in codes.players[0],false)
 assert.equal((await action('connection-codes')).changed,0)
 await action('doctor');await action('start')
 let started=false
 for(let i=0;i<50;i++){const s=await action('state');if(s.serviceError)throw Error(s.serviceError);if(s.listening){started=true;break}await delay(300)}
 assert.ok(started,'Host never listened')
 for(const suffix of ['/manifest.json','/releases/cn-bilibili-pc/manifest.json','/releases/cn-android/manifest.json'])assert.equal((await fetch('http://127.0.0.1:'+ports[0]+suffix)).status,200)
 const online=await action('server-online-players');assert.ok(online)
 await assert.rejects(action('server-update-start'),/停止服务/)
 await action('stop');assert.equal((await action('state')).running,false)
 console.log('PASS empty host, three signed channels, personal code sync, fresh account Key, existing instance restart, GUI doctor/start/online/stop, running update lock')
}finally{proc.stdin.write(JSON.stringify({kind:'close'})+'\n');proc.stdin.end()}


await new Promise(ok=>{if(proc.exitCode!==null)ok();else proc.once('exit',ok)})
await rm(scratch,{recursive:true,force:true,maxRetries:4,retryDelay:200})

