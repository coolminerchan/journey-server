// Administrator-only storage operations for one Linux host. The browser
// selects one local entry by name. It never supplies a destination or command.
import { execFile } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { lstat, mkdir, open, readFile, readdir, realpath, rename, unlink } from 'node:fs/promises'
import { dirname, join, relative, resolve, sep } from 'node:path'
import { promisify } from 'node:util'
import { AccountImport, importInstance } from './account-import.mjs'
import { BatchImport, credentialRescue } from './batch-import.mjs'
import { safeWrite, spacePlan, storage } from './care.mjs'
import { backupHost, describe, instanceId } from './host-care.mjs'
import { PlayerKeys } from './server-connection.mjs'

export const storageNames = Object.freeze([
  'storage-list', 'host-summary', 'host-backup', 'snapshot', 'publish',
  'initialize-player', 'audit-migration', 'entrance-policy',
  'import-preview', 'import-apply', 'import-world-history',
  'batch-import-preview', 'batch-import-state', 'batch-import-apply', 'batch-import-open-keys'
])
const categories = {
  archives: 'inbox/archives', batch: 'inbox/batch', resources: 'inbox/resources', snapshots: 'snapshots'
}
const exec = promisify(execFile)
const MiB = 1024 * 1024
const inspectZip = [
  'import stat,sys,zipfile',
  'with zipfile.ZipFile(sys.argv[1]) as z:',
  ' if not 0 < len(z.filelist) <= 65000 or sum(m.file_size for m in z.filelist) > 1024**3: sys.exit(1)',
  ' for m in z.filelist:',
  '  name=m.filename',
  '  if name!=m.orig_filename or ":" in name or chr(92) in name or any(part in ("",".","..") for part in name.rstrip("/").split("/")): sys.exit(1)',
  '  if m.flag_bits&1 or stat.S_IFMT(m.external_attr>>16) not in (0,stat.S_IFREG,stat.S_IFDIR): sys.exit(1)'
].join('\n')
const read = async file => JSON.parse(await readFile(file, 'utf8'))
const reject = (status, message) => Object.assign(Error(message), { status })
const invalid = () => reject(400, '只允许从指定目录选择普通文件或文件夹，不允许链接或外部路径。')
const validName = name => typeof name === 'string' && name.length && name === name.trim() &&
  !name.startsWith('.') && !name.endsWith('.') && !/[\\/:*?"<>|\p{Cc}\p{Cf}]/u.test(name) && Buffer.byteLength(name) <= 255
const number = value => (typeof value === 'string' || Number.isInteger(value)) &&
  /^[1-9]\d{0,9}$/.test(value) && Number(value) <= 0xffffffff
const dbStats = [
  'import sqlite3,json,sys,pathlib',
  'db=sqlite3.connect(pathlib.Path(sys.argv[1]).as_uri()+"?mode=ro",uri=True,timeout=3)',
  'print(json.dumps(dict(players=db.execute("SELECT COUNT(*) FROM of_user").fetchone()[0],last=db.execute("SELECT MAX(updated_at) FROM of_game").fetchone()[0])))',
  'db.close()'
].join(';')

async function plain(path) {
  const info = await lstat(path)
  if (info.isSymbolicLink() || !(info.isDirectory() || info.isFile() && info.nlink === 1)) throw invalid()
  return info
}

// Validate existing ancestors before creating anything, including on first use.
async function directory(root, path, create = false) {
  const rel = relative(root, path)
  if (resolve(root, rel) !== path || rel.startsWith('..') || (await realpath(root)) !== root) throw invalid()
  let current = root
  for (const part of rel.split(sep).filter(Boolean)) {
    current = join(current, part)
    if (create) await mkdir(current, {mode: 0o700}).catch(e => { if (e.code !== 'EEXIST') throw e })
    if (!(await plain(current)).isDirectory()) throw invalid()
  }
  if ((await realpath(current)) !== current) throw invalid()
  return current
}

async function file(root, path) {
  await directory(root, dirname(path))
  if (!(await plain(path)).isFile()) throw invalid()
  return path
}

async function tree(path, publishing = false) {
  const queue = [path]
  while (queue.length) {
    const folder = queue.pop()
    for (const name of await readdir(folder)) {
      if (publishing && (!validName(name) ||
          /(?:^accounts\.json|^server-instance\.json|[.](?:key|pem|pfx|secret|db|sqlite3?|pcapng?|log))$/i.test(name)))
        throw reject(400, '资源目录包含私有数据或隐藏文件，请另建仅含发布资源的目录。')
      const item = join(folder, name)
      if ((await plain(item)).isDirectory()) queue.push(item)
    }
  }
}

async function run(program, args, cwd, timeout = 120000) {
  try {
    const {stdout} = await exec(program, args, {cwd, windowsHide: true, timeout, maxBuffer: 8 * 1024 * 1024})
    return stdout.trim()
  } catch (e) {
    if (e.killed) throw reject(503, '操作超时。请先检查实例和已完成的步骤，再决定是否重试。')
    if (/ModuleNotFoundError|cannot import name|VersionError:/.test(e.stderr || ''))
      throw reject(503, '装备核对需要 Python 的 protobuf 7.34 或更新的 7.x 版本以及 cramjam。')
    // Never put command lines, raw stderr, credentials or arbitrary paths in API errors.
    const detail = String(e.stderr || '').trim().replace(/^Error: /, '')
    if (/^[\p{Script=Han}\w\s、，。：；（）／～-]{1,120}$/u.test(detail) && /\p{Script=Han}/u.test(detail))
      throw reject(409, detail)
    throw reject(409, '操作未完成，请检查文件内容、实例状态、资源版本及磁盘空间。')
  }
}

export class LinuxStorage {
  constructor(host) {
    this.host = host
    this.keys = join(host.home, 'player-keys')
    this.single = new AccountImport({
      instance: () => this.instance(),
      invoke: (instance, args) => this.engine(instance, args)
    })
    this.batch = new BatchImport({
      root: join(host.home, 'private-batch-import'),
      instance: () => this.instance(),
      isRunning: () => Boolean(host.task),
      invoke: args => this.python('app/batch_import_worker.py', args, 600000),
      issueKey: (row, rescue) => this.issue(row, rescue)
    })
  }

  async instance() {
    const h = this.host
    const engine = join(h.resources, 'game-server', process.platform === 'win32' ? 'Lolo.exe' : 'Lolo')
    const game = join(h.world, 'game')
    await file(h.root, h.config)
    await file(h.root, join(game, 'config.json'))
    await file(h.root, join(h.world, 'server-instance.json'))
    await file(h.root, h.accounts)
    await file(h.root, engine)
    const cfg = await read(h.config)
    if (resolve(h.world, cfg.lolo.working_directory) !== game || resolve(h.world, cfg.lolo.executable) !== engine ||
        resolve(h.world, cfg.accounts) !== h.accounts || await instanceId(h.accounts) !== h.id) throw invalid()
    const instance = await importInstance(h.config, engine)
    if (instance.database !== join(game, 'db/lolo.db') || instance.dataDirectory !== join(game, 'data')) throw invalid()
    await file(h.root, instance.database)
    return instance
  }

  async engine(instance, args) {
    return JSON.parse(await run(instance.executable, args, instance.workingDirectory))
  }

  async python(script, args, timeout) {
    const h = this.host
    const path = await file(h.root, join(h.resources, script))
    return run(h.python, ['-I', '-B', '-X', 'utf8', path, ...args], h.root, timeout)
  }

  async folder(category) {
    if (typeof category !== 'string' || !Object.hasOwn(categories, category)) throw invalid()
    return directory(this.host.root, join(this.host.home, categories[category]), true)
  }

  // Only the authenticated administration listener calls this method. A
  // completed upload still needs a separate preview and an explicit apply.
  async upload(category, req) {
    if (!['archives','batch'].includes(category)) throw invalid()
    const headers = req.headers
    if (headers['content-type'] !== 'application/zip' || headers['content-encoding'])
      throw reject(415, '请上传原始 ZIP 文件。')
    if (headers['transfer-encoding'] || !/^[1-9]\d*$/.test(headers['content-length'] || ''))
      throw reject(411, '请提交准确的 ZIP 文件长度。')
    const bytes = Number(headers['content-length'])
    if (bytes > 256*MiB) throw reject(413, '单次上传不能超过 256 MiB。')
    const folder = await this.folder(category)
    if ((await storage(folder)).free < bytes + 256*MiB)
      throw reject(507, '磁盘空间不足，上传后至少要保留 256 MiB 可用空间。')
    const temp = join(folder, '.upload-'+randomUUID()+'.partial')
    let writing = false
    try {
      const output = await open(temp, 'wx', 0o600)
      writing = true
      try {
        let received = 0
        for await (const part of req.iterator({destroyOnReturn:false})) {
          received += part.byteLength
          if (received > bytes) throw reject(413, '上传内容超过声明长度。')
          await output.writeFile(part)
        }
        if (received !== bytes || req.complete === false) throw reject(400, 'ZIP 文件未完整上传。')
        await output.sync()
      } finally { await output.close() }
      await file(this.host.root, temp)
      await run(this.host.python, ['-I','-B','-S','-c',inspectZip,temp], this.host.root, 15000)
        .catch(() => { throw reject(400,'请选择有效的未加密 ZIP 文件，压缩包不得包含链接或外部路径。') })
      const entry = randomUUID()+'.zip'
      await rename(temp, join(folder,entry))
      writing = false
      return {entry}
    } catch (error) {
      if (error.status) throw error
      if (error.code === 'ENOSPC') throw reject(507, '磁盘空间不足。')
      throw reject(400, '上传中断或无法保存，请重试。')
    } finally {
      if (writing) await unlink(temp).catch(() => {})
    }
  }

  accepts(category, name, isDir) {
    return validName(name) && (isDir ? category !== 'archives'
      : (category === 'archives' || category === 'batch') && /\.zip$/i.test(name))
  }

  async list(category) {
    const folder = await this.folder(category)
    const entries = []
    for (const dirent of await readdir(folder, {withFileTypes:true})) {
      const name = dirent.name, isDir = dirent.isDirectory()
      if ((!isDir && !dirent.isFile()) || !this.accepts(category, name, isDir)) continue
      const info = await lstat(join(folder, name))
      if (isDir ? info.isDirectory() : info.isFile() && info.nlink === 1)
        entries.push({name, directory:isDir, bytes:isDir ? 0 : info.size})
    }
    return {directory:relative(this.host.root, folder), entries:entries.sort((a,b) => a.name.localeCompare(b.name))}
  }

  async select(category, entry, isDir = false) {
    if (!this.accepts(category, entry, isDir)) throw invalid()
    const path = join(await this.folder(category), entry)
    if (!isDir) return file(this.host.root, path)
    await directory(this.host.root, path)
    await tree(path, category === 'resources')
    return path
  }

  async issue(row, rescue) {
    const h = this.host
    const prepared = await h.plan()
    if (prepared.accountsPath !== h.accounts) throw invalid()
    await directory(h.root, this.keys, true)
    await tree(this.keys)
    const gateway = await file(h.root, h.binary)
    const saved = rescue ? await credentialRescue(rescue) : null
    try {
      const issuer = new PlayerKeys({ root:this.keys, async createAccount(accounts, uid) {
        const credential = await run(gateway, ['account-add', '--accounts', accounts, '--uid', uid], h.root)
        if (saved) await saved.save(credential)
        return credential
      }})
      const info = await issuer.issue(prepared, {uid:row.uid, name:row.name || '', credential:saved?.credential || ''})
      await h.codes({nameUID:info.uid,name:info.name})
      if (h.console) h.console.latest = info
      return info
    } finally { await saved?.close() }
  }

  async summary() {
    const h = this.host
    const current = await describe(h.config, async db => JSON.parse(await run(h.python,
      ['-I','-B','-c',dbStats,db], h.root, 12000)))
    const game = (await read(h.gameFile)).Game
    current.entrance_mode = game.AllAccountOpen !== false ? 'full' : game.EntranceMode
    current.limit = h.settings.limit
    current.grace = h.settings.grace
    return {current, local:null, space:await spacePlan(h.root, [], 'server')}
  }

  async backup() {
    const h = this.host
    const parent = await directory(h.root, join(h.root, 'backups'), true)
    await directory(h.root, h.home)
    await tree(h.world)
    await tree(h.home)
    // The Linux program, world, manager data and backups are sibling directories.
    const path = await backupHost(h.config, h.resources, h.home, parent)
    await rename(join(path, 'management'), join(path, 'state'))
    h.healthBackup = {path, at:Date.now(), config:h.config}
    return path
  }

  async snapshot({mode,entry}, instance) {
    const h = this.host
    if (!['backup','verify','stage-restore'].includes(mode)) throw invalid()
    const args = [mode, '--config', h.config]
    const source = mode === 'backup' ? null : await this.select('snapshots',entry,true)
    if (mode === 'backup') args.push('--database',instance.database,'--accounts',h.accounts)
    else args.push(source)
    let path
    if (mode !== 'verify') {
      const name = mode === 'backup' ? 'snapshot' : 'restore'
      const parent = await directory(h.root, join(h.home, name+'s'), true)
      path = join(parent, name+'-'+new Date().toISOString().replaceAll(':','-')+'-'+randomUUID().slice(0,8))
      args.push('--output',path)
    }
    await this.python('save_snapshot.py', args, 180000)
    return {path}
  }

  async publish({entry,version,clientVersion}) {
    if (typeof version !== 'string' || !/^[1-9]\d{0,14}$/.test(version) ||
        typeof clientVersion !== 'string' || !/^\d{4}(-\d{2}){5}$/.test(clientVersion))
      throw reject(400, '检查版本编号和客户端版本格式。')
    const h = this.host
    const source = await this.select('resources', entry, true)
    const output = await directory(h.root, join(h.world, 'published'))
    if (resolve(h.world,(await read(h.config)).pack_dir) !== output) throw invalid()
    await tree(output)
    const key = await file(h.root, join(h.world, 'signing.key'))
    await run(await file(h.root, h.binary), ['publish','--input',source,'--output',output,'--private',key,
      '--client-version',clientVersion,'--version',version], h.root)
    return {version}
  }

  async importOne(name, args, instance) {
    if (name === 'import-preview') {
      this.previewToken = null
      const preview = await this.single.preview(await this.select('archives', args.entry))
      this.previewToken = randomUUID()
      return {...preview, previewToken:this.previewToken}
    }
    const pending = this.single.pending
    if (!pending || !this.previewToken || this.previewToken !== args.previewToken)
      throw reject(409, '当前预览已变化，请重新选择备份并预览。')
    await file(this.host.root, pending.archive)
    if (name === 'import-world-history') {
      if (pending.value.kind === 'garden' || !pending.value.requires_replace)
        throw reject(409, '请先预览本服已有 UID 的账号备份。')
      // The engine validates all supported progress-only categories, including
      // newer blessing tree, shop and task evidence, before applying a merge.
      const result = await this.engine(instance, ['save-import','world-apply','--archive',pending.archive,
        '--database',instance.database,'--instance',instance.workingDirectory,'--digest',pending.value.sha256])
      this.single.pending = null
      return result
    }
    const {owner,uid,replaceExisting = false} = args
    if (typeof replaceExisting !== 'boolean' || (pending.value.kind === 'garden' && (!number(owner) || !number(uid))))
      throw reject(400, '请确认导入目标和替换选项。')
    const receipt = await this.single.apply(replaceExisting, {owner,uid})
    if (receipt.kind !== 'garden') {
      try {
        const info = await this.issue({uid:receipt.uid, name:pending.value.name})
        const key = await readFile(await file(this.host.root, info.path))
        receipt.connection_key = info
        receipt.download = {name:'journey-pc-'+receipt.uid+'.key', data:key.toString('base64')}
      }
      catch { receipt.key_warning = '存档已导入。请保管已有 Key，或到账号管理核实后换发。' }
    }
    return receipt
  }

  async batchAction(name, args) {
    const h = this.host
    await directory(h.root, this.batch.root, true)
    await tree(this.batch.root)
    if (name === 'batch-import-state') return this.batch.state()
    if (name === 'batch-import-open-keys') {
      const keys = new PlayerKeys({root:this.keys})
      const dir = await directory(h.root, keys.exportDirectory(h.accounts), true)
      return relative(h.root,dir)
    }
    if (name === 'batch-import-preview') {
      const {directory:isDir=false, entry} = args
      if (typeof isDir !== 'boolean') throw invalid()
      return this.batch.preview(await this.select('batch',entry,isDir),isDir ? 'folder' : 'file')
    }
    if (typeof args.token !== 'string' || !/^[0-9a-f]{64}$/.test(args.token)) throw invalid()
    const pending = await this.batch.restore()
    if (!pending || pending.complete || pending.digest !== args.token)
      throw reject(409,'汇总预览已变化，请重新预览。')
    const plan = await read(await file(h.root, join(this.batch.root, pending.id, 'control.json')))
    const folder = await this.folder('batch')
    if (dirname(plan.input_path) !== folder) throw invalid()
    await this.select('batch', relative(folder, plan.input_path), plan.input_kind === 'folder')
    return this.batch.apply(args.token)
  }

  async invoke(name, args = {}) {
    if (!storageNames.includes(name)) throw reject(404,'没有此存储操作。')
    if (!args || typeof args !== 'object' || Array.isArray(args)) throw invalid()
    const h = this.host
    try {
      if (name === 'storage-list') return await this.list(args.category)
      const offline = ['host-backup','initialize-player','entrance-policy','batch-import-apply',
        'import-apply','import-world-history'].includes(name)
      if (offline) await h.offline()
      const instance = await this.instance()
      if (offline) await tree(dirname(instance.database))
      if (name === 'host-summary') return await this.summary()
      if (name === 'host-backup') return await this.backup()
      if (name === 'snapshot') return await this.snapshot(args,instance)
      if (name === 'publish') return await this.publish(args)
      if (name === 'audit-migration') {
        const archive = await this.select('archives',args.entry)
        const toolkit = await directory(h.root, join(h.resources,'dependencies'))
        if ((await plain(archive)).size > 96*1024*1024) throw reject(400, '装备核对只接受 96 MiB 以内的账号 ZIP。')
        const report = JSON.parse(await this.python('app/equipment_audit.py', [
          '--toolkit',toolkit,'--database',instance.database,'--input',archive]))
        return {...report,input:args.entry}
      }
      if (name === 'initialize-player') {
        if (!number(args.uid) || !(await read(h.accounts)).some(row => row.uid === Number(args.uid)))
          throw reject(400, '请先为该 UID 创建访问码，再初始化昵称。')
        return JSON.parse(await this.python('initialize_player.py', ['--database',instance.database,
          '--sdk-uid',String(args.uid),'--name','UID '+args.uid]))
      }
      if (name === 'entrance-policy') {
        if (!['original','full'].includes(args.mode)) throw reject(400,'请选择有效的入口模式。')
        const value = await this.single.policy(args.mode)
        const cfg = await read(h.gameFile)
        cfg.Game.AllAccountOpen = args.mode === 'full'
        await safeWrite(h.gameFile,cfg)
        h.instance = await this.instance()
        return value
      }
      if (name.startsWith('batch-import-')) return await this.batchAction(name,args)
      return await this.importOne(name,args,instance)
    } catch (error) {
      if (error.status) throw error
      if (error.code === 'ENOENT') throw reject(404,'文件、目录或服务组件不存在，请检查后重试。')
      if (error.code === 'ENOSPC') throw reject(507, '磁盘空间不足，请检查后重试。')
      throw reject(409, '操作未完成，请检查当前实例、预览记录和文件权限。')
    }
  }
}
