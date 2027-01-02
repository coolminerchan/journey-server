// node --test tests/linux-update.mjs
// The publisher is copied into a temporary checkout with a disposable key pair.
// No update request is sent, and no installed game, signing key or world is used.
import assert from 'node:assert/strict'
import { execFile } from 'node:child_process'
import { createHash, generateKeyPairSync, sign } from 'node:crypto'
import { copyFile, mkdir, mkdtemp, readFile, realpath, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { basename, dirname, join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'
import { LinuxUpdater, validateLinuxUpdate } from '../desktop/linux-updater.mjs'

const run = promisify(execFile)
const python = process.env.TEST_PYTHON || process.env.JOURNEY_PYTHON || (process.platform === 'win32' ? 'python' : 'python3')
const validator = fileURLToPath(new URL('../desktop/linux_update.py',import.meta.url))
const repo = 'example/journey-test'
const current = '1.2.4', next = '1.2.5'
const { publicKey, privateKey } = generateKeyPairSync('ed25519')
const trust = { repository:repo, public_key:publicKey.export({type:'spki',format:'pem'}) }
const digest = data => createHash('sha256').update(data).digest('hex')

function envelope(overrides = {}, key = privateKey) {
  const data = Buffer.from(JSON.stringify({
    schema:1, role:'server', platform:'linux-amd64', repository:repo,
    version:next, bytes:500, sha256:digest('test'), ...overrides
  }))
  return JSON.stringify({
    payload:data.toString('base64'), signature:sign(null,data,key).toString('base64')
  })
}

test('Linux metadata is signed for this repository and platform, and cannot offer a downgrade', () => {
  const validate = bytes => validateLinuxUpdate(bytes, trust, current)
  assert.deepEqual(validate(envelope()), {version:next,bytes:500,sha256:digest('test'),available:true})
  assert.equal(validate(envelope({version:current})).available,false)
  assert.equal(validate(envelope({version:'1.1.99'})).available,false)
  assert.equal(validate(envelope({version:'1.10.0'})).available,true)
  const foreign = generateKeyPairSync('ed25519')
  assert.throws(() => validate(envelope({},foreign.privateKey)))
  const altered = JSON.parse(envelope())
  altered.payload = JSON.parse(envelope({bytes:501})).payload
  assert.throws(() => validate(JSON.stringify(altered)))
  for (const invalid of [
    {platform:'windows-amd64'}, {platform:'linux-arm64'}, {repository:'other/project'}, {role:'client'},
    {schema:2}, {bytes:0}, {bytes:256 * 1024 * 1024 + 1}, {sha256:'invalid'}, {version:'version-1'}
  ]) assert.throws(() => validate(envelope(invalid)))
})

// Synthetic app files are inert and never executed. The layout, file modes,
// digest inventory and tar prefix follow scripts/package-linux.py.
const generate = String.raw`
import hashlib,io,json,sys,tarfile
from pathlib import Path
base, version, variant = Path(sys.argv[1]), sys.argv[2], sys.argv[3]
prefix = 'Journey-Server-' + version + '-Linux-x64'
def encode(data):
    return (json.dumps(data,indent=2)+'\n').encode()
def checksum(data):
    return hashlib.sha256(data).hexdigest()
executables = {'start.sh','resources/game-server/Lolo','resources/core/overfield-server'}
data = {
    'docs/linux.md': version.encode(), 'sources/source.txt': b'fixture',
    'licenses/notice.txt': b'fixture', 'start.sh':b'#!/bin/sh\nexit 1\n',
    'journey-server.service':b'[Unit]\nDescription=fixture\n',
    'resources/game-server/Lolo':b'fixture', 'resources/core/overfield-server':b'fixture',
    'resources/app/linux-server.mjs':b'// fixture\n',
    'resources/app/product.json':encode({'role':'server','version':version,'releaseChannel':'stable'}),
}
if variant=='world':
    data['world/extra.txt']=b'not an application component'
if variant=='old':
    data['docs/obsolete.md']=b'old app file'
manifest={'schema':1,'version':version,'kind':'server_linux_package','files':[
    {'path':name,'bytes':len(value),'sha256':checksum(value)} for name,value in sorted(data.items())
]}
if variant=='wrong-platform':
    manifest['kind']='server_package'
if variant=='mismatch':
    data['docs/linux.md']=b'wrong file'
data['app-files.json']=encode(manifest)
if variant=='old':
    for name,value in data.items():
        p=base/'install'/name
        p.parent.mkdir(exist_ok=True,parents=True)
        p.write_bytes(value)
        p.chmod(0o755 if name in executables else 0o644)
else:
    with tarfile.open(base/(prefix+'.tar.gz'),'x:gz') as out:
        for name,value in data.items():
            header=tarfile.TarInfo(prefix+'/'+name)
            header.mode=0o755 if name in executables else 0o644
            header.size=len(value)
            out.addfile(header,io.BytesIO(value))
`

async function fixture(t) {
  const temp = await realpath(tmpdir())
  const base = await mkdtemp(join(temp,'journey-linux-update-'))
  t.after(async () => {
    assert.equal(await realpath(base),base)
    assert.equal(dirname(base),temp)
    assert.match(basename(base),/^journey-linux-update-[a-z0-9]+$/i)
    await rm(base,{recursive:true,maxRetries:4,retryDelay:200})
  })
  const root = join(base,'install')
  const cache = join(root,'state','linux-update')
  const options = { cwd:base, windowsHide:true, timeout:30000 }
  const py = (...args) => run(python,['-I','-B',...args],options)
  const check = (...args) => py(validator,root,...args)
  async function pack(variant = 'valid', version = next) {
    const folder = join(base,variant)
    await mkdir(folder)
    await py('-c',generate,folder,version,variant)
    const archive = join(folder,'Journey-Server-'+version+'-Linux-x64.tar.gz')
    const bytes = await readFile(archive)
    return {archive, sha256:digest(bytes),bytes:bytes.length,feed:join(folder,'linux-update.json')}
  }
  await py('-c',generate,base,current,'old')
  await mkdir(cache,{recursive:true})
  await mkdir(join(root,'world'))
  await writeFile(join(root,'world','sentinel.txt'),'retain world')
  await writeFile(join(root,'state','sentinel.txt'),'retain state')
  return {base,root,cache,check,pack,options}
}

test('standalone publisher signs the checked tarball, rejects a different key and refuses overwrite', async t => {
  const {base,pack,options} = await fixture(t)
  const scripts = join(base,'publisher','scripts'), desktop = join(base,'publisher','desktop')
  await mkdir(scripts,{recursive:true})
  await mkdir(desktop)
  const cli = join(scripts,'sign-linux.mjs')
  const issuer = join(base,'test-issuer.pem')
  await copyFile(new URL('../scripts/sign-linux.mjs',import.meta.url),cli)
  await copyFile(validator,join(desktop,'linux_update.py'))
  await writeFile(join(desktop,'server-update.json'),JSON.stringify(trust))
  await writeFile(join(desktop,'product.json'),JSON.stringify({role:'server',version:next,releaseChannel:'stable'}))
  const publish = file => run(process.execPath,[cli,file,issuer],{
    ...options, env:{...process.env,TEST_PYTHON:python}
  })
  const saveKey = key => writeFile(issuer,key.export({type:'pkcs8',format:'pem'}),{mode:0o600})
  const good = await pack()
  await saveKey(generateKeyPairSync('ed25519').privateKey)
  await assert.rejects(publish(good.archive))
  await assert.rejects(readFile(good.feed),{code:'ENOENT'})
  await saveKey(privateKey)
  const wrong = await pack('wrong-platform')
  await assert.rejects(publish(wrong.archive))
  await assert.rejects(readFile(wrong.feed),{code:'ENOENT'})
  await publish(good.archive)
  const bytes = await readFile(good.feed)
  assert.deepEqual(validateLinuxUpdate(bytes,trust,current),{
    version:next,bytes:good.bytes,sha256:good.sha256,available:true
  })
  await assert.rejects(publish(good.archive))
  assert.deepEqual(await readFile(good.feed),bytes)
})

test('local inspection and install protect private state and replace only inventoried application files', async t => {
  const {root,cache,check,pack} = await fixture(t)
  const stage = async data => {
    const dest = join(cache,data.sha256+'.tar.gz')
    await copyFile(data.archive,dest)
    return dest
  }
  const version = async () => JSON.parse(await readFile(join(root,'app-files.json'))).version
  const preserved = async () => {
    assert.equal(await readFile(join(root,'world','sentinel.txt'),'utf8'),'retain world')
    assert.equal(await readFile(join(root,'state','sentinel.txt'),'utf8'),'retain state')
  }
  await check('verify')
  for (const variant of ['world','wrong-platform','mismatch']) {
    const bad = await pack(variant)
    await stage(bad)
    await assert.rejects(check('inspect',next,bad.sha256))
    await assert.rejects(check('install',next,bad.sha256))
    assert.equal(await version(),current)
    await preserved()
  }
  const good = await pack()
  const path = await stage(good)
  await check('inspect',next,good.sha256)
  assert.equal(await version(),current)
  const note = join(root,'docs','operator-note.txt')
  await writeFile(note,'local record',{flag:'wx'})
  await assert.rejects(check('install',next,good.sha256))
  assert.equal(await readFile(note,'utf8'),'local record')
  assert.equal(await version(),current)
  await rm(note)
  const updater = new LinuxUpdater({root,home:join(root,'state'),python,offline:async()=>{}})
  await updater.invoke('verify',{})
  updater.offer = {available:false,ready:true,version:next,sha256:good.sha256}
  await assert.rejects(updater.invoke('install',{version:next}),{status:409})
  updater.offer.available = true
  // A new offer still needs a current backup and a cleanly stopped service.
  await assert.rejects(updater.invoke('install',{version:next}),{status:409})
  await writeFile(path,'invalid package')
  await assert.rejects(check('install',next,good.sha256))
  assert.equal(await version(),current)
  await stage(good)
  await check('install',next,good.sha256)
  await check('verify')
  assert.equal(await version(),next)
  await preserved()
  await assert.rejects(readFile(join(root,'docs','obsolete.md')),{code:'ENOENT'})
  await writeFile(join(root,'docs','linux.md'),'changed')
  await assert.rejects(check('verify'))
})
