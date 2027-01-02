// Run from the checkout against an extracted package, using only its public
// components and ephemeral loopback ports. The live world is never opened.
import assert from 'node:assert/strict'
import { copyFile, cp, mkdir, mkdtemp, readFile, realpath, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { basename, dirname, join, resolve } from 'node:path'
import { setTimeout as sleep } from 'node:timers/promises'
import { pathToFileURL } from 'node:url'
import { LinuxHost } from '../desktop/linux-host.mjs'
import { credentialMatches } from '../desktop/connection-key.mjs'
import { initializeHost } from '../desktop/bootstrap.mjs'

const source = resolve(process.argv[2])
const tmp = await realpath(tmpdir())
const root = await mkdtemp(join(tmp,'journey-web-smoke-'))
const resources = join(root,'resources')
const python = process.env.TEST_PYTHON || 'python3'
const get = async p => JSON.parse(await readFile(join(root,p),'utf8'))
const put = (p,v) => writeFile(join(root,p), JSON.stringify(v))
const exe = process.platform === 'win32' ? '.exe' : ''
let manager, browser
try {
  for (const directory of ['game-server/data','game-server/Resource'])
    await cp(join(source,'resources',directory),join(resources,directory),{recursive:true})
  for (const name of ['core/overfield-server'+exe,'game-server/Lolo'+exe,'game-server/template.json','app/product.json','initialize_player.py','save_snapshot.py']) {
    await mkdir(dirname(join(resources,name)),{recursive:true})
    await copyFile(join(source,'resources',name),join(resources,name))
  }
  await initializeHost(root)
  const sockets = await Promise.all(Array.from({length:7},()=>new Promise((ok,fail)=>{
    const server = createServer(socket => socket.destroy())
    server.once('error',fail)
    server.listen(0,'127.0.0.1',()=>ok(server))
  })))
  const [api,verify,gate,dispatch,log,registerPort,adminPort] = sockets.map(x=>x.address().port)
  const addr = p => '127.0.0.1:'+p
  const url = p => 'http://'+addr(p)
  const cfg = await get('world/server.json'), game = await get('world/game/config.json')
  Object.assign(cfg,{listen:addr(api),check_listen:addr(verify)})
  Object.assign(game.GateWay,{OuterAddr:addr(gate),OuterPort:gate,CheckUrl:url(verify)+'/check-sdk-token'})
  Object.assign(game.LogServer,{OuterAddr:addr(log),OuterPort:log})
  game.HttpNet.InnerPort = String(dispatch)
  await put('world/server.json',cfg)
  await put('world/game/config.json',game)
  manager = new LinuxHost(root,python)
  const {key} = await manager.prepare('init')
  assert.ok(key && !(await manager.prepare('init')).key)
  await manager.prepare('check')
  const config = await get('state/linux.json')
  assert.equal(config.web.registrationEnabled,false)
  config.web = {registerPort,adminPort,registrationEnabled:false,registrationLimit:2}
  await put('state/linux.json',config)
  await Promise.all(sockets.map(s=>new Promise(ok=>s.close(ok))))
  const web = url(adminPort), reg = url(registerPort)
  await manager.prepare()
  async function post(path,body={},port=web,secret=key,expected=200) {
    const r = await fetch(port+'/api/'+path,{method:'POST',headers:{Origin:port,'Content-Type':'application/json',
      ...(secret ? {Authorization:'Bearer '+secret} : {})},body:JSON.stringify(body)})
    const data = await r.json()
    assert.equal(r.status,expected,path+' returned '+r.status+' '+(data.error||''))
    return data
  }
  await post('state',{},web,'',401)
  await post('state',{},reg,'',404)
  assert.equal((await fetch(reg+'/panel.js')).status,404)
  assert.equal((await fetch(web+'/register.js')).status,404)
  await post('register',{},reg,'',403)
  const settings = await post('state')
  assert.equal(settings.registrationEnabled,false)
  await post('settings/game',{endpoints:{...settings.endpoints,name:'星灯小镇'},limit:12,grace:45,autoStart:false})
  await post('settings/registration',{registrationEnabled:true,registrationLimit:2,registerOrigin:''})
  await post('service/start')
  async function waitForService(on) {
    for(let i=0;i<240;i++) {
      const value = await post('state')
      if(value.job?.status === 'failed') throw Error(value.job.message)
      if(value.job?.status === 'done' && value.listening===on && value.running===on) return
      await sleep(250)
    }
    throw Error('Service readiness timeout')
  }
  await waitForService(true)
  assert.equal((await get('world/server.json')).session_limit,12)
  assert.equal((await get('world/server.json')).resume_seconds,45)
  console.log('PASS fresh instance, second init, loopback listener isolation, authenticated settings, service startup')
  const account={username:'CloudCat_01',password:crypto.randomUUID()}
  const login=(platform,expected=200)=>post('account/login',{...account,platform},reg,'',expected)
  let user
  if (process.env.TEST_CHROMIUM) {
    const {chromium} = await import(pathToFileURL(process.env.TEST_CHROMIUM))
    browser = await chromium.launch({headless:true,downloadsPath:root,args:['--disable-background-networking','--disable-sync','--disable-component-update','--disable-crash-reporter']})
    const panel = await browser.newPage({viewport:{width:1210,height:850}})
    const player = await browser.newPage({viewport:{width:390,height:830}})
    panel.setDefaultTimeout(30000)
    const errors = []
    panel.on('pageerror',e=>console.error('Panel:',e.message))
    panel.on('console',m=>{ if(m.type()==='error') console.error('Panel:',m.text().slice(0,140)) })
    for (const page of [panel,player]) page.on('pageerror',e=>errors.push(e.message))
    await panel.goto(web)
    await panel.locator('#login input').fill(key)
    await panel.locator('#login button').click()
    await panel.locator('nav').waitFor()
    const navigate=async name=>{
      const menu=panel.locator('[aria-label="展开导航"]')
      if (await menu.isVisible()) await menu.click()
      await panel.locator('nav button').filter({hasText:name}).click()
    }
    await panel.locator('[data-action=stop]').waitFor()
    await navigate('注册管理')
    await panel.getByText('暂停注册',{exact:true}).click()
    await panel.locator('input[name=registrationLimit]').fill('3').catch(async err=>{
      console.error('Pause result',await panel.locator('.signup-entry').innerText())
      throw err
    })
    await panel.getByRole('button',{name:'开放自助注册'}).click()
    await panel.getByText('暂停注册',{exact:true}).waitFor()
    assert.equal((await post('state')).registrationLimit,3)
    await player.goto(reg)
    if(process.env.SCREENSHOTS) await player.screenshot({path:join(process.env.SCREENSHOTS,'mobile-registration.png')})
    const code='JOURNEY-SERVER-1:'+reg
    await player.locator('#username').waitFor()
    assert.equal(await player.locator('#code').textContent(),code)
    await player.evaluate(()=>Object.defineProperty(navigator,'clipboard',{value:{writeText:async s=>{ window.lastCode=s }}}))
    await player.locator('#copy').click()
    assert.equal(await player.evaluate(()=>window.lastCode),code)
    await player.locator('#username').fill(account.username)
    await player.locator('#password').fill(account.password)
    await player.locator('#confirm').fill('wrong-confirmation')
    await player.locator('#submit').click()
    assert.match(await player.locator('#status').textContent(),/不一致/)
    await player.locator('#confirm').fill(account.password)
    const response = player.waitForResponse(r=>r.url()===reg+'/api/register')
    await player.locator('#submit').click()
    user = await (await response).json()
    assert.deepEqual(Object.keys(user).sort(),['uid','username'])
    await player.locator('#result').waitFor({timeout:5000})
    assert.equal(await player.locator('#uid').textContent(),String(user.uid))
    assert.equal(await player.locator('#password').inputValue(),'')
    assert.equal(await player.locator('#code').textContent(),code)
    await player.locator('#signin').click()
    await player.locator('#username').fill(account.username.toLowerCase())
    await player.locator('#password').fill(account.password)
    const signIn = player.waitForResponse(r=>r.url()===reg+'/api/account/login')
    await player.locator('#submit').click()
    assert.equal((await signIn).status(),200)
    await player.locator('#result').waitFor({timeout:5000})
    assert.equal(await player.locator('#uid').textContent(),String(user.uid))
    assert.equal(await player.locator('#code').textContent(),code)
    assert.equal(await player.evaluate(()=>JSON.stringify(sessionStorage).includes('password')),false)
    await navigate('账号与存档')
    assert.ok(await panel.locator('[data-action=connection-endpoints]').isDisabled())
    await panel.locator('[data-action=connection-codes]').click()
    await panel.locator('.nl-uid').waitFor()
    assert.equal(await panel.locator('.nl-uid').innerText(),String(user.uid))
    if(process.env.SCREENSHOTS) await panel.screenshot({path:join(process.env.SCREENSHOTS,'linux-accounts.png')})
    await panel.locator('.nl-row button').first().click()
    await panel.locator('.nl-code input').waitFor()
    assert.ok((await panel.locator('.nl-code input').inputValue()).startsWith('J'))
    await panel.locator('.nl-reveal button').first().click()
    const exporting=panel.waitForEvent('download')
    await panel.locator('[data-action=export-player-roster]').click()
    assert.ok((await exporting).suggestedFilename().endsWith('.xlsx'))
    await navigate('运行概览')
    await panel.locator('[data-action=stop]').waitFor()
    await panel.waitForTimeout(3200)
    if(process.env.SCREENSHOTS) await panel.screenshot({path:join(process.env.SCREENSHOTS,'linux-dashboard.png')})
    await panel.setViewportSize({width:390,height:824})
    for (const name of ['在线玩家','烟花与公告','全服邮件','活动档期','资源发布','注册管理','账号与存档','版本更新','运行概览']) {
      await navigate(name)
      await panel.waitForTimeout(180)
      assert.ok(await panel.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),name+' overflows')
    }
    await panel.locator('[aria-label="退出管理"]').click()
    await panel.locator('#login').waitFor()
    assert.deepEqual(errors,[])
    console.log('PASS real browser admin login, settings, mobile registration, server string, web login, roster download, player lookup, 390px panels, logout')
  } else {
    user = await post('register',{...account,request:Buffer.from(crypto.getRandomValues(new Uint8Array(32))).toString('base64url')},reg,'')
  }
  assert.ok(user.uid && !user.key && !user.code)
  await post('settings/registration',{registrationEnabled:false,registrationLimit:3,registerOrigin:''})
  const pc = await login('pc'), mobile = await login('android')
  assert.equal(pc.key.player.uid,user.uid)
  assert.equal(mobile.key.player.uid,user.uid)
  assert.equal(mobile.key.profiles[0].channel,'cn-android')
  assert.equal(pc.direct,process.env.JOURNEY_DIRECT_GATEWAY==='1')
  user.key=pc.key
  user.code=(await post('accounts/show',{uid:user.uid})).code
  assert.ok(user.code)
  assert.ok(await credentialMatches(manager.accounts,user.uid,user.key.player.access_code))
  const uid = user.uid, confirm = {uid,repeat:String(uid),ack:true}
  await post('accounts/reissue',confirm,web,key,409)
  const [roster, duplicate] = await Promise.all([post('accounts/list',{query:account.username}),post('accounts/list',{query:account.username})])
  assert.equal(duplicate.matched,1)
  assert.equal(roster.matched,1)
  assert.ok(!JSON.stringify(roster).includes(user.code))
  await post('accounts/disable',{uid},web,key,400)
  await post('accounts/disable',confirm)
  await login('pc',401)
  await post('accounts/show',{uid},web,key,409)
  const changed = await post('accounts/rotate',confirm)
  assert.ok(changed.code && changed.code !== user.code)
  await post('service/stop')
  await waitForService(false)
  const next = await post('accounts/reissue',confirm)
  await login('android',401)
  assert.ok(await credentialMatches(manager.accounts,uid,next.key.player.access_code))
  assert.ok(!await credentialMatches(manager.accounts,uid,user.key.player.access_code))
  await manager.close()
  manager = new LinuxHost(root,python)
  await manager.prepare()
  assert.equal((await post('state')).registrationUsed,1)
  assert.equal((await post('state')).capacity,12)
  assert.equal((await post('accounts/list')).total,1)
  await manager.close()
  manager = new LinuxHost(root,python)
  const rotated = await manager.prepare('rotate')
  await manager.prepare()
  await post('state',{},web,key,401)
  await post('state',{},web,rotated.key)
  console.log('PASS issued Key, code revoke/replace, offline reissue, original Key invalidation, restart persistence, admin rotation')
} finally {
  await browser?.close()
  await manager?.close()
  if (await realpath(root)===root && dirname(root)===tmp && /^journey-web-smoke-[a-zA-Z0-9]+$/.test(basename(root)))
    await rm(root,{recursive:true,force:true})
}
