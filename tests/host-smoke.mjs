import { spawn, execFileSync } from 'node:child_process'
import { createInterface } from 'node:readline'
import { basename,dirname,join,resolve,sep } from 'node:path'
import { readFile,writeFile,mkdir,lstat,readdir,copyFile,mkdtemp,realpath,rm } from 'node:fs/promises'
import { createHash,randomBytes } from 'node:crypto'
import { setTimeout as delay } from 'node:timers/promises'
import { pathToFileURL } from 'node:url'
import assert from 'node:assert/strict'
import { tmpdir } from 'node:os'
import { createServer } from 'node:net'
assert.equal(process.platform,'win32','This integration test requires a Windows x64 package')
const source=await realpath(resolve(process.argv[2]))
const temp=await realpath(tmpdir())
const scratch=await mkdtemp(join(temp,'journey-host-smoke-'))
async function verifyScratch(){
  assert.equal(await realpath(scratch),scratch)
  assert.equal(dirname(scratch),temp)
  assert.match(basename(scratch),/^journey-host-smoke-[a-z0-9]+$/i)
  assert.ok((await lstat(scratch)).isDirectory())
}
try {
  await verifyScratch()
  await checkPackage(join(scratch,'server'))
} finally {
  await verifyScratch()
  await rm(scratch,{recursive:true,maxRetries:4,retryDelay:200})
}

async function checkPackage(root){
const manifest=JSON.parse(await readFile(join(source,'app-files.json'),'utf8'))
assert.equal(manifest.kind,'server_package')
const seen=new Set()
for(const row of manifest.files){
  const dest=resolve(root,row.path)
  const parts=row.path.split('/')
  if(!dest.startsWith(root+sep)||seen.has(dest.toLowerCase())||parts.some(x=>!x||/[\\:]/.test(x)||/[ .]$/.test(x))||
      !['resources','runtime','licenses','docs','服务端管理.exe','README.md','Release-notes.md'].includes(parts[0])) throw Error('Invalid test input')
  seen.add(dest.toLowerCase())
  const input=resolve(source,row.path)
  assert.equal(await realpath(input),input)
  assert.ok((await lstat(input)).isFile())
  await mkdir(dirname(dest),{recursive:true})
  await copyFile(input,dest)
  const file=await readFile(dest)
  assert.equal(file.length,row.bytes)
  assert.equal(createHash('sha256').update(file).digest('hex'),row.sha256)
}
assert.deepEqual((await readdir(join(root,'resources/app/remote-ui'))).sort(),['register.css','register.html','register.js'])
const env={...process.env,APPDATA:join(root,'qa-appdata'),LOCALAPPDATA:join(root,'qa-local'),
  OVERFIELD_DOCUMENTS:join(root,'qa-documents'),OVERFIELD_NATIVE_BRIDGE:'1'}
const config=join(root,'world/server.json'), game=join(root,'world/game'), settings=join(root,'state/roaming/OverField Desktop/server/settings.json')
const { initializeHost }=await import(pathToFileURL(join(root,'resources/app/bootstrap.mjs')))
await initializeHost(root)
const json=async p=>JSON.parse(await readFile(p,'utf8'))
const save=async (p,v)=>writeFile(p,JSON.stringify(v,null,2))
const sockets=await Promise.all(Array.from({length:6},()=>new Promise((ok,fail)=>{const s=createServer();s.once('error',fail);s.listen(0,'127.0.0.1',()=>ok(s))})))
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
let seq=0
proc.stderr.resume() // No raw manager logs, credentials or registration tokens in test output.
const callbacks=new Map();let ready
const readyP=new Promise((ok,fail)=>{ready=ok;proc.once('exit',code=>fail(Error('Manager exited '+code)))})
createInterface({input:proc.stdout}).on('line',line=>{let x;try{x=JSON.parse(line)}catch{return}
 if(x.kind==='ready')ready();if(x.kind==='result'&&callbacks.has(x.id)){callbacks.get(x.id)(x.value);callbacks.delete(x.id)}
})
async function action(name,args={}){
 const id=++seq;let timer
 try{return await new Promise((ok,fail)=>{timer=setTimeout(()=>fail(Error('timeout '+name)),30000);callbacks.set(id,value=>{if(value?.error)fail(Error(name+' '+value.error));else ok(value?.value)});proc.stdin.write(JSON.stringify({kind:'invoke',id,name,args})+'\n')})}finally{clearTimeout(timer);callbacks.delete(id)}
}
try {
 await readyP
 const state=await action('state');assert.equal(state.version,manifest.version);assert.equal(state.clientUpdate.phase,'idle')
 sample('manager',root,proc.pid)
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
 sample('startup',root,proc.pid)
 if(process.env.JOURNEY_HOST_SAMPLE==='1')await delay(8000)
 sample('idle',root,proc.pid)
 for(const suffix of ['/manifest.json','/releases/cn-bilibili-pc/manifest.json','/releases/cn-android/manifest.json'])assert.equal((await fetch('http://127.0.0.1:'+ports[0]+suffix)).status,200)
 await registrationSmoke({root,ports,accounts,action})
 sample('after-registration',root,proc.pid)
 const online=await action('server-online-players');assert.ok(online)
 const metrics=await action('host-metrics')
 assert.ok(metrics.cpu>=0 && metrics.cpu<=100 && metrics.diskTotal>=metrics.diskFree && metrics.memoryTotal>=metrics.memoryUsed)
 assert.ok(metrics.events.length>=3 && metrics.capacity>0)
 if (process.env.TEST_CHROMIUM) await desktopSmoke(root,action)
 await action('restart')
 assert.equal((await action('state')).listening,true)
 console.log('PASS host telemetry and graceful restart')
 await assert.rejects(action('server-update-start'),/停止服务/)
 await action('stop');assert.equal((await action('state')).running,false)
 sample('stopped',root,proc.pid)
 console.log('PASS empty host, three signed channels, personal code sync, fresh account Key, existing instance restart, GUI doctor/start/online/stop, running update lock')
}finally{
 if(proc.exitCode===null && proc.signalCode===null){
   const ended=new Promise(ok=>proc.once('exit',ok))
   proc.stdin.end(JSON.stringify({kind:'close'})+'\n')
   await ended
 }
}
}

// Opt-in diagnostics for the disposable process tree, never query a live
// instance, persist player identifiers or expose the machine's identity.
function sample(stage,root,manager){
  if(process.env.JOURNEY_HOST_SAMPLE!=='1')return
  const script=[
    "$ErrorActionPreference='Stop'",
    '$own = Get-Process -Id ([int]$env:JOURNEY_MANAGER)',
    '$services = Get-Process -Name overfield-server,Lolo -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path.StartsWith($env:JOURNEY_FIXTURE,[StringComparison]::OrdinalIgnoreCase) }',
    '$rows = @(@($own) + @($services) | Where-Object { $_ } | ForEach-Object { [pscustomobject]@{component=$_.ProcessName;working=$_.WorkingSet64;privateBytes=$_.PrivateMemorySize64;peak=$_.PeakWorkingSet64;cpuMs=[int]$_.TotalProcessorTime.TotalMilliseconds} })',
    'ConvertTo-Json -InputObject $rows -Compress'
  ].join('\n')
  const rows=JSON.parse(execFileSync('powershell.exe',['-NoProfile','-NonInteractive','-Command',script],{
    env:{...process.env,JOURNEY_FIXTURE:root+sep,JOURNEY_MANAGER:String(manager)},windowsHide:true,encoding:'utf8'
  }))
  const total=field=>rows.reduce((sum,row)=>sum+row[field],0)
  console.log('SAMPLE '+JSON.stringify({stage,timeMs:Date.now(),working:total('working'),privateBytes:total('privateBytes'),rows}))
}

async function registrationSmoke({root,ports,accounts,action}){
  const site='http://127.0.0.1:'+ports[5],api='http://127.0.0.1:'+ports[0]
  const {decodeCode}=await import(pathToFileURL(join(root,'resources/app/direct-code.mjs')))
  const post=async (base,route,{data,bearer,status=200,origin=base}={})=>{
    const headers=bearer?{Authorization:'Bearer '+bearer}:{Origin:origin,'Content-Type':'application/json'}
    const response=await fetch(base+route,{method:'POST',headers,body:JSON.stringify(data),redirect:'error',signal:AbortSignal.timeout(30000)})
    assert.equal(response.status,status,'Unexpected HTTP result for '+route)
    if(status===200)return response.json()
    await response.body.cancel()
  }
  const setup=await action('remote-enable',{registerPort:ports[5],registrationLimit:1})
  assert.ok(setup.enabled&&setup.registrationEnabled)
  assert.equal(setup.localRegisterUrl,site)
  assert.ok(!('adminUrl' in setup)&&!('adminPort' in setup))
  const get=path=>fetch(site+path,{redirect:'error',signal:AbortSignal.timeout(5000)})
  const page=await (await get('/')).text()
  assert.ok(page.includes('/register.js')&&!page.includes('/panel.js'))
  assert.equal((await get('/panel.js')).status,404)
  await post(site,'/api/state',{data:{},status:404})
  const name='DeskCat',account={username:name,password:randomBytes(18).toString('hex')}
  const data={...account,request:randomBytes(32).toString('base64url')}
  const login=(platform,status=200)=>post(site,'/api/account/login',{data:{...account,platform},status})
  await post(site,'/api/register',{data,status:403,origin:'https://other.invalid'})
  const player=await post(site,'/api/register',{data})
  assert.ok(player.uid>0 && player.uid!==42 && player.username===name && !player.key && !player.code)
  const retry=await post(site,'/api/register',{data})
  assert.deepEqual(retry,player)
  await post(site,'/api/register',{data:{...account,username:'DeskCat2',request:randomBytes(32).toString('base64url')},status:409})
  player.key=(await login('pc')).key
  assert.equal(player.key.player.uid,player.uid)
  assert.equal((await login('android')).key.profiles[0].channel,'cn-android')
  await action('remote-pause')
  assert.equal((await action('remote-state')).registrationEnabled,false)
  assert.equal((await login('web')).uid,player.uid)
  assert.equal((await (await get('/api/registration')).json()).accepting,false)
  assert.equal(JSON.parse(await readFile(accounts,'utf8')).length,2)
  const history=await action('remote-registrations',{query:name,stage:'完成'})
  assert.ok(history.registrationUsed===1&&history.total===1&&history.registrations[0].uid===player.uid)
  assert.ok(!JSON.stringify(history).includes(account.password)&&!JSON.stringify(history).includes(data.request))
  const roster=await action('connection-codes',{query:name})
  assert.ok(roster.players.some(p=>p.uid===player.uid&&p.nickname===name&&!p.disabled&&!('code' in p)))
  const shown=await action('connection-code-show',{uid:player.uid})
  player.code=shown.code
  assert.ok(player.code)
  const session=await post(api,'/api/session',{bearer:player.key.player.access_code})
  assert.ok(Number(session.uid)===player.uid&&session.token)
  const {origin,credential}=decodeCode(player.code)
  assert.equal(origin,api)
  for(const [platform,channel] of [['pc','cn-pc'],['android','cn-android']]){
    const connection=await post(api,'/api/connection/'+platform,{bearer:credential})
    assert.ok(connection.player.uid===player.uid&&connection.profiles.some(p=>p.channel===channel))
  }
  await action('connection-code-disable',{uid:player.uid,ack:true})
  await post(api,'/api/connection/pc',{bearer:credential,status:401})
  await login('pc',401)
  await action('remote-disable')
  assert.equal((await action('remote-state')).enabled,false)
  assert.equal((await action('remote-registrations',{query:name})).total,1)
  console.log('PASS Windows registration, retry, quota, nickname, Key session, PC/Android direct lookup, code revocation and offline history')
}


async function desktopSmoke(root,action) {
 const {chromium}=await import(pathToFileURL(process.env.TEST_CHROMIUM))
 const browser=await chromium.launch({headless:true,args:['--disable-background-networking','--disable-sync','--disable-component-update','--disable-crash-reporter']})
 try {
   const page=await browser.newPage({viewport:{width:1366,height:895}})
   page.setDefaultTimeout(12000)
   const problems=[]
   page.on('pageerror',e=>problems.push(e.message))
   const rendered=join(root,'resources/app/rendered')
   // Give the production renderer its normal origin with no external traffic.
   await page.route('**/*',async route=>{
     const url=new URL(route.request().url())
     const path=resolve(rendered,'.'+url.pathname)
     if(url.origin!=='https://app.local'||!path.startsWith(rendered+sep))return route.abort()
     return route.fulfill({path})
   })
   await page.exposeFunction('testIPC',async (name,args)=>{
     try{return {value:await action(name,args)}}catch(e){return {error:e.message}}
   })
   await page.addInitScript(()=>{window.desktop={act:(name,args)=>window.testIPC(name,args),onChange:()=>()=>{}}})
   await page.goto('https://app.local/index.html?role=server')
   await page.locator('[data-action=stop]').waitFor()
   await page.waitForFunction(()=>document.querySelector('.srv-metrics')?.textContent.includes('%'))
   await page.waitForTimeout(6400)
   if(process.env.SCREENSHOTS) await page.screenshot({path:join(process.env.SCREENSHOTS,'windows-dashboard.png')})
   for(const name of ['注册管理','在线玩家','账号与存档','烟花与公告','活动档期','全服邮件','资源发布','版本更新','运行概览']) {
     const tab=page.locator('nav button').filter({hasText:name})
     await tab.click()
     await page.waitForTimeout(250)
     assert.equal(await tab.getAttribute('aria-current'),'page')
     assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
     if(name==='注册管理' && process.env.SCREENSHOTS)
       await page.screenshot({path:join(process.env.SCREENSHOTS,'windows-registration-final.png')})
   }
   assert.deepEqual(problems,[])
   console.log('PASS Windows renderer against live manager IPC, all nine sections and live metrics')
 } finally {await browser.close()}
}
