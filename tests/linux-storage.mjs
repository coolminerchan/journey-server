// Exercise real binaries and synthetic, offline fixtures only. Pass an
// extracted clean release directory and TEST_PYTHON with protobuf and cramjam.
import assert from 'node:assert/strict'
import { execFile } from 'node:child_process'
import { copyFile, cp, link, mkdir, mkdtemp, readFile, readdir, realpath, rm, symlink, unlink, writeFile } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { basename, dirname, join, resolve } from 'node:path'
import { Readable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'
import { initializeHost } from '../desktop/bootstrap.mjs'
import { credentialMatches } from '../desktop/connection-key.mjs'
import { LinuxHost } from '../desktop/linux-host.mjs'
import { LinuxStorage, storageNames } from '../desktop/linux-storage.mjs'

const run = promisify(execFile)
const source = resolve(process.argv[2], 'resources')
const repo = fileURLToPath(new URL('../', import.meta.url))
const python = process.env.TEST_PYTHON || 'python3'
const exe = process.platform === 'win32' ? '.exe' : ''
const tmp = await realpath(tmpdir())
const root = await mkdtemp(join(tmp,'journey-storage-'))
const resources = join(root,'resources')
const json = async file => JSON.parse(await readFile(file,'utf8'))
const write = (file, value) => writeFile(file, JSON.stringify(value))
const fixtures = String.raw`
from pathlib import Path
import json,sys,zipfile
sys.path.insert(0,str(Path('resources/dependencies/proto_gen').resolve()))
import net_pb2 as pb
def account(dest,uid):
    main=pb.PlayerMainDataRsp(status=1,player_label=uid,player_id=uid+1000,player_name='Offline',level=9)
    main.quest_detail.SetInParent()
    main.team.char1=101001
    char=main.characters.add(character_id=101001,level=5)
    char.outfit_presets.add(hair=4011012,clothes=4011013).outfit_hide_info.SetInParent()
    pack=pb.PackNotice(status=1)
    for item in (4011012,4011013):
        obj=pack.items.add().main_item
        obj.item_id=item
        obj.item_tag=21
        obj.outfit.outfit_id=item
        obj.outfit.dye_schemes.add(is_un_lock=True)
    with zipfile.ZipFile(dest,'x') as z:
        z.writestr('raw/001_s2c_1006_PlayerMainDataRsp.bin',main.SerializeToString())
        z.writestr('raw/002_s2c_1400_PackNotice.bin',pack.SerializeToString())
        z.writestr('raw/003_s2c_301_GetCollectItemIdsRsp.bin',pb.GetCollectItemIdsRsp(status=1,item_ids=[12]).SerializeToString())
account('state/inbox/archives/account.zip',70001)
account('state/inbox/batch/group/second.zip',70002)
with zipfile.ZipFile('state/inbox/archives/garden.zip','x') as z:
    z.writestr('garden_80001_1items.json',json.dumps({'_meta':dict(owner_uid=80001,owner_name='Owner',scene_id=9999,bin_file='layout.bin',furniture_count=0)}))
    z.writestr('layout.bin',pb.SceneGardenData(garden_name='Guest').SerializeToString())
`
try {
  for (const file of ['core/overfield-server'+exe, 'game-server/Lolo'+exe, 'game-server/template.json']) {
    await mkdir(dirname(join(resources,file)),{recursive:true})
    await copyFile(join(source,file),join(resources,file))
  }
  for (const name of ['data','Resource'])
    await cp(join(repo,'defaults',name),join(resources,'game-server',name),{recursive:true})
  await cp(join(repo,'archive-reader'),join(resources,'dependencies'),{recursive:true})
  await cp(join(repo,'desktop/capturelib'),join(resources,'app/capturelib'),{recursive:true})
  for (const name of ['product.json','batch_import_worker.py','equipment_audit.py','player_nicknames.py'])
    await copyFile(join(repo,'desktop',name),join(resources,'app',name))
  for (const name of ['initialize_player.py','save_snapshot.py'])
    await copyFile(join(repo,'scripts',name),join(resources,name))
  await initializeHost(root)

  // Use a fresh set of local, unoccupied ports for native offline checks.
  const ports = await Promise.all(Array.from({length: 3},() => new Promise((ok,fail) => {
    const s = createServer()
    s.once('error',fail)
    s.listen(0,'127.0.0.1',() => ok(s))
  })))
  const [api,gate,dispatch] = ports.map(s => s.address().port)
  const cfg = join(root,'world/server.json'), native = join(root,'world/game/config.json')
  const server = await json(cfg), game = await json(native)
  server.listen='127.0.0.1:'+api
  game.GateWay.OuterAddr='127.0.0.1:'+gate
  game.GateWay.OuterPort=gate
  game.HttpNet.InnerPort=String(dispatch)
  await write(cfg,server)
  await write(native,game)
  await Promise.all(ports.map(s=>new Promise(ok=>s.close(ok))))
  const host = new LinuxHost(root,python)
  await host.prepare('init')
  const storage = new LinuxStorage(host)
  const act = (name,args) => storage.invoke(name,args)
  assert.equal(new Set(storageNames).size,storageNames.length)
  await assert.rejects(act('unknown'),{status:404})
  for (const category of ['archives','resources','batch','snapshots'])
    assert.deepEqual((await act('storage-list',{category})).entries,[])
  const incoming = join(host.home,'inbox')
  const archives = join(incoming,'archives')
  const group = join(incoming,'batch/group')
  const publish = join(incoming,'resources/patch')
  await mkdir(group)
  await mkdir(publish)
  await run(python,['-I','-B','-X','utf8','-c',fixtures],{cwd:root,windowsHide:true})
  const account = join(archives,'account.zip')
  const bytes = await readFile(account)
  function upload(category, data = bytes, headers = {}) {
    const input = Readable.from([data.subarray(0,11),data.subarray(11)])
    input.headers = {'content-type':'application/zip','content-length':String(data.length),...headers}
    return storage.upload(category,input)
  }
  await assert.rejects(upload('resources'),{status:400})
  await assert.rejects(upload('archives',bytes,{'content-type':'text/plain'}),{status:415})
  await assert.rejects(upload('archives',bytes,{'content-length':''}),{status:411})
  await assert.rejects(upload('archives',bytes,{'content-length':String(257*1024*1024)}),{status:413})
  await assert.rejects(upload('archives',bytes,{'content-length':'3'}),{status:413})
  await assert.rejects(upload('archives',bytes,{'content-length':String(bytes.length+5)}),{status:400})
  await assert.rejects(upload('archives',Buffer.from('plain data')),{status:400})
  assert.equal((await readdir(archives)).length,2)
  const uploaded = await upload('archives',bytes,{'content-disposition':'attachment; filename="../../bad.zip"'})
  assert.match(uploaded.entry,/^[a-f0-9-]{36}\.zip$/)
  assert.deepEqual(await readFile(join(archives,uploaded.entry)),bytes)
  assert.equal((await act('import-preview',uploaded)).uid,70001)
  const uploadedBatch = await upload('batch')
  assert.equal((await act('batch-import-preview',uploadedBatch)).summary.ready,1)
  console.log('PASS streaming ZIP upload, size and type limits, cleanup, controlled server filenames, previews')
  for (const entry of ['../account.zip','..\\account.zip','/absolute.zip','D:\\account.zip','.x.zip',{},'a.zip\0'])
    await assert.rejects(act('import-preview',{entry}), {status:400})
  await assert.rejects(act('storage-list',{category:'constructor'}),{status:400})
  await link(account,join(archives,'linked.zip'))
  await assert.rejects(act('import-preview',{entry:'linked.zip'}),{status:400})
  await unlink(join(archives,'linked.zip'))
  await symlink(archives,join(publish,'linked'),process.platform==='win32'?'junction':'dir')
  const publication = {entry:'patch',version:'2',clientVersion:'2026-10-21-14-05-50'}
  await assert.rejects(act('publish',publication),{status:400})
  await unlink(join(publish,'linked'))
  await writeFile(join(publish,'welcome.txt'),'fixture\n')
  assert.equal((await act('publish',publication)).version,'2')
  assert.equal((await json(join(host.world,'published/manifest.json'))).manifest.version,2)
  await assert.rejects(act('publish',{...publication,version:'1'}))
  assert.equal((await act('host-summary')).current.players,0)
  console.log('PASS bounded selectors, link rejection, signed resource update and downgrade refusal')
  host.task={}
  for (const name of ['host-backup','import-apply','batch-import-apply','entrance-policy','import-world-history','initialize-player'])
    await assert.rejects(act(name),{status:409})
  host.task=null
  for (const mode of ['original','full']) {
    await act('entrance-policy',{mode})
    assert.equal((await act('host-summary')).current.entrance_mode,mode)
    assert.equal((await json(native)).Game.AllAccountOpen,mode==='full')
  }
  const preview = await act('import-preview',{entry:'account.zip'})
  assert.equal(preview.uid,70001)
  assert.equal(preview.blockers?.length || 0,0)
  const {previewToken} = await act('import-preview',{entry:'account.zip'})
  await assert.rejects(act('import-apply',{previewToken:preview.previewToken}),{status:409})
  const receipt = await act('import-apply',{previewToken})
  assert.equal(receipt.uid,70001)
  assert.ok(Buffer.from(receipt.download.data,'base64').equals(await readFile(receipt.connection_key.path)))
  assert.ok(await credentialMatches(host.accounts,70001,(await json(receipt.connection_key.path)).player.access_code))
  await assert.rejects(act('import-apply',{previewToken}))
  const audit = await act('audit-migration',{entry:'account.zip'})
  assert.equal(audit.migration.found,true)
  const history = await act('import-preview',{entry:'account.zip'})
  assert.ok(history.requires_replace)
  await assert.rejects(act('import-apply',{previewToken:history.previewToken,replaceExisting:false}))
  assert.equal((await act('import-world-history',{previewToken:history.previewToken})).uid,70001)
  const garden = await act('import-preview',{entry:'garden.zip'})
  assert.equal(garden.kind,'garden')
  const choice = {owner:80001,uid:70001,previewToken:garden.previewToken}
  await assert.rejects(act('import-apply',choice))
  assert.equal((await act('import-apply',{...choice,replaceExisting:true})).kind,'garden')
  console.log('PASS offline guard, entrance policies, account, Key, audit, history merge and garden')
  await copyFile(account,join(group,'first.zip'))
  const previewBatch = await act('batch-import-preview',{directory:true,entry:'group'})
  assert.equal(previewBatch.summary.ready,2)
  const token = previewBatch.plan_sha256
  assert.equal((await act('batch-import-state')).plan_sha256,token)
  await assert.rejects(act('batch-import-apply',{token:'f'.repeat(64)}))
  const batch = await act('batch-import-apply',{token})
  assert.equal(batch.summary.success,2)
  assert.equal(batch.complete,true)
  assert.equal((await new LinuxStorage(host).invoke('batch-import-state')).complete,true)
  const keyPath = batch.rows.find(row => row.uid===70002).key.path
  assert.equal(join(root,await act('batch-import-open-keys')),dirname(keyPath))
  assert.ok(await credentialMatches(host.accounts,70002,(await json(keyPath)).player.access_code))
  const snap = await act('snapshot',{mode:'backup'})
  const entry = basename(snap.path)
  assert.equal((await act('storage-list',{category:'snapshots'})).entries[0].name,entry)
  await act('snapshot',{mode:'verify',entry})
  const staged = await act('snapshot',{mode:'stage-restore',entry})
  assert.deepEqual(await json(join(staged.path,'accounts.json')),await json(host.accounts))
  await writeFile(join(snap.path,'accounts.json'),'[]')
  await assert.rejects(act('snapshot',{mode:'verify',entry}))
  await run(host.binary,['account-add','--accounts',host.accounts,'--uid','70003'],{windowsHide:true})
  assert.ok((await act('initialize-player',{uid:'70003'})).changed)
  assert.equal((await act('host-summary')).current.players,3)
  const backup = await act('host-backup')
  assert.equal((await json(join(backup,'migration.json'))).instance,host.id)
  assert.deepEqual(await json(join(backup,'world/accounts.json')),await json(host.accounts))
  assert.equal((await json(join(backup,'state/linux.json'))).instance,host.id)
  console.log('PASS batch import and supplement, verified key issuance, snapshot, stage, tamper rejection, initialization, migration backup')
} finally {
  assert.equal(await realpath(root),root)
  assert.equal(dirname(root),tmp)
  assert.match(basename(root),/^journey-storage-[a-zA-Z0-9]{6}$/)
  await rm(root,{force:true,recursive:true})
}
