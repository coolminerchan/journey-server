// node tests/linux-operations.mjs <extracted package>
// Copy only public resources. This test creates its own temporary world and
// exercises the actual game engine without ever opening a production database.
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { copyFile, cp, mkdir, mkdtemp, readFile, realpath, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { basename, dirname, join, resolve } from 'node:path'
import { initializeHost } from '../desktop/bootstrap.mjs'
import { LinuxHost } from '../desktop/linux-host.mjs'
import { LinuxOperations, operationNames } from '../desktop/linux-operations.mjs'

const source = resolve(process.argv[2])
const tmp = await realpath(tmpdir())
const root = await mkdtemp(join(tmp, 'journey-operations-'))
const get = async p => JSON.parse(await readFile(join(root, p), 'utf8'))
const put = (p, data) => writeFile(join(root, p), JSON.stringify(data))
const addr = port => '127.0.0.1:' + port
const url = port => 'http://' + addr(port)
const suffix = process.platform === 'win32' ? '.exe' : ''
const sockets = []
let host

async function fixture() {
  for (const path of ['game-server/data', 'game-server/Resource'])
    await cp(join(source,'resources',path), join(root,'resources',path), { recursive: true })
  for (const path of ['core/overfield-server'+suffix, 'game-server/Lolo'+suffix, 'game-server/template.json',
    'app/product.json', 'initialize_player.py', 'save_snapshot.py']) {
    const to = join(root, 'resources', path)
    await mkdir(dirname(to), { recursive: true })
    await copyFile(join(source,'resources',path), to)
  }
  await initializeHost(root)
  for (let i = 0; i < 7; i++) {
    const socket = createServer()
    sockets.push(socket)
    await new Promise((ok, fail) => socket.once('error',fail).listen(0, '127.0.0.1', ok))
  }
  const [api, verify, gate, dispatch, log, adminPort, registerPort] = sockets.map(s => s.address().port)
  const config = await get('world/server.json')
  const game = await get('world/game/config.json')
  Object.assign(config,{listen:addr(api), check_listen:addr(verify)})
  Object.assign(game.GateWay,{OuterAddr:addr(gate), OuterPort:gate, CheckUrl:url(verify)+'/check-sdk-token'})
  Object.assign(game.LogServer,{OuterAddr:addr(log), OuterPort:log})
  game.HttpNet.InnerPort = String(dispatch)
  await put('world/server.json', config)
  await put('world/game/config.json', game)
  host = new LinuxHost(root, process.env.TEST_PYTHON || 'python3')
  const { key } = await host.prepare('init')
  assert.ok(key)
  const settings = await get('state/linux.json')
  settings.web = {registerPort, adminPort, registrationEnabled: false, registrationLimit: 3}
  await put('state/linux.json', settings)
  await Promise.all(sockets.map(s => new Promise(ok => s.close(ok))))
  await host.prepare()
  return { admin:url(adminPort), player:url(registerPort), key }
}

try {
  const { admin, player, key } = await fixture()
  const ops = host.console.operations
  assert.ok(ops instanceof LinuxOperations)
  const direct = process.argv.includes('--direct')
  const visited = new Set()
  async function post(name, args, server = admin, token = key, origin = server) {
    const response = await fetch(server + '/api/desktop', {
      method:'POST', headers:{Origin:origin, Authorization:'Bearer '+token, 'Content-Type':'application/json'},
      body:JSON.stringify({name,args}), redirect:'error', signal:AbortSignal.timeout(65000)
    })
    const result = await response.json()
    if (!response.ok || result.error) {
      assert.ok(!result.error?.includes(root) && !result.error?.includes(key))
      throw Object.assign(Error(result.error || 'Unexpected response'),{status:response.status})
    }
    return result.value
  }
  async function invoke(name, args = {}) {
    visited.add(name)
    const result = direct ? await host.exclusive(() => ops.invoke(name, args)) : await post(name, args)
    const text = JSON.stringify(result)
    assert.ok(!text.includes(JSON.stringify(root).slice(1,-1)) && !text.includes(key))
    return result
  }
  if (!direct) {
    await assert.rejects(post('server-gameplay-options',{},admin,''), {status:401})
    await assert.rejects(post('server-gameplay-options',{},player,''), {status:404})
    await assert.rejects(post('server-gameplay-options',{},admin,key,player), {status:403})
  }
  await assert.rejects(invoke('unknown-action'), {status:404})
  await assert.rejects(invoke('server-mail-state'), {status:409})
  const initial = await invoke('server-gameplay-options')
  assert.equal(typeof initial.redemption_codes_enabled, 'boolean')
  for (const key of ['redemption_codes_enabled','wardrobe_unreleased_claim_enabled']) {
    assert.equal((await invoke('server-gameplay-option-set',{key, enabled:true}))[key], true)
  }
  await assert.rejects(invoke('server-gameplay-option-set',{key:'invalid',enabled:true}))
  const first = await invoke('activity-catalog')
  assert.ok(first.choices.length && first.scene_themes.length && first.sha256)
  assert.ok(!('path' in first || 'backup' in first))
  const policy = {...first.policy, premium_free:!first.policy.premium_free}
  const next = await invoke('activity-apply',{policy,sha256:first.sha256})
  assert.equal(next.policy.premium_free,policy.premium_free)
  assert.notEqual(next.sha256,first.sha256)
  assert.equal((await invoke('activity-catalog')).sha256,next.sha256)
  await assert.rejects(invoke('activity-apply',{policy:{data:'x'.repeat(131072)},sha256:next.sha256}),{status:413})
  await assert.rejects(invoke('activity-apply',{policy,sha256:first.sha256}), {status:409})
  console.log('PASS activity catalog, policy persistence, stale update rejection and gameplay switches')

  await host.start()
  const uid = 1530000031
  await host.provision(host.accounts,{uid,name:'本地测试',id:randomBytes(16).toString('hex'),credential:randomBytes(32).toString('base64url')})
  await assert.rejects(invoke('server-gameplay-option-set',{key:'redemption_codes_enabled',enabled:false}), {status:409})
  const mail = await invoke('server-mail-state')
  assert.ok(mail.ready && mail.resources.length && mail.upgrade_materials.length)
  await assert.rejects(invoke('server-mail-send',{id:'../../invalid'}))
  await assert.rejects(invoke('server-mail-discard',{id:'../../invalid'}))
  const draft = {sender:'管理测试', title:'测试邮件', content:'测试'.repeat(2600), days:2, awards:[{item_id:108,num:1}]}
  const before = await invoke('server-mail-preview',draft)
  assert.equal(before.recipients,1)
  assert.equal(before.content.content,draft.content)
  assert.ok(!('config' in before || 'audience_sha256' in before))
  assert.equal((await invoke('server-mail-state')).pending[0].id,before.id)
  assert.equal((await invoke('server-mail-discard',{id:before.id})).delivered,false)
  const preview = await invoke('server-mail-preview',{...draft,recipient_uid:uid})
  const receipt = await invoke('server-mail-send',{id:preview.id})
  assert.equal(receipt.delivered,true)
  assert.deepEqual(await invoke('server-mail-send',{id:preview.id}),receipt)
  const after = await invoke('server-mail-state')
  assert.equal(after.history.length,1)
  assert.ok(!('content' in after.history[0]))
  assert.equal(after.pending_total,0)
  console.log('PASS long broadcast preview, discard, targeted mail, replay and delivery history')

  const event = (operation, fields) => invoke('server-host-events',{operation,...fields})
  const plan = await event('preview',{target:Math.floor(Date.now()/1000)+1800})
  const scheduled = await event('schedule',{target:plan.target,id:plan.id})
  const show = scheduled.shows.find(x => x.target===plan.target && x.status==='pending')
  assert.ok(show)
  const cancelled = await event('cancel',{id:show.id})
  assert.ok(cancelled.shows.some(x => x.id===show.id && x.status==='cancelled'))
  const announced = await event('announce',{text:'本机测试公告'})
  assert.equal(announced.online,0)
  assert.equal((await event('state')).last_text,'本机测试公告')
  await assert.rejects(event('announce',{text:'重复公告'}))
  await assert.rejects(event('invalid'))
  console.log('PASS firework preview, scheduling and cancellation, notice broadcast and cooldown')

  const code = {code:'OPERATIONS-LOCAL',quota:2,item_id:108,quantity:1,expires_at:Math.floor(Date.now()/1000)+3600}
  assert.equal((await invoke('server-redemption-create',code)).created,true)
  await assert.rejects(invoke('server-redemption-create',code))
  const stock = await invoke('server-wardrobe-status',{uid:String(uid)})
  assert.ok(stock.eligible>0 && !stock.pending)
  await assert.rejects(invoke('server-wardrobe-preview',{uid}),{status:409})
  await assert.rejects(invoke('server-wardrobe-apply',{uid,sha256:'0'.repeat(64)}),{status:409})
  assert.equal((await invoke('server-wardrobe-all')).accounts,1)
  assert.equal((await invoke('server-wardrobe-status',{uid})).pending,true)
  assert.ok(operationNames.every(action => visited.has(action)))
  await host.stop()
  console.log('PASS redemption creation and duplicate rejection, offline wardrobe guard and queued bulk grant')
} finally {
  await Promise.all(sockets.filter(s => s.listening).map(s => new Promise(ok => s.close(ok))))
  await host?.close()
  assert.equal(await realpath(root),root)
  assert.equal(dirname(root),tmp)
  assert.match(basename(root),/^journey-operations-[a-z0-9]+$/i)
  await rm(root,{recursive:true,maxRetries:4,retryDelay:200})
}
