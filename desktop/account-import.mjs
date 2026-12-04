import { access, readFile, rename, rm, writeFile } from 'node:fs/promises'
import { dirname, join, resolve } from 'node:path'
import { randomUUID } from 'node:crypto'

export async function importInstance(configPath, engineOverride = '') {
  const cfg = JSON.parse((await readFile(configPath, 'utf8')).replace(/^\uFEFF/, ''))
  if (!cfg.lolo?.executable || !cfg.lolo?.working_directory) throw new Error('请选择已配置游戏服务的实例')
  const base = dirname(configPath), workingDirectory = resolve(base, cfg.lolo.working_directory)
  const native = JSON.parse((await readFile(join(workingDirectory, 'config.json'), 'utf8')).replace(/^\uFEFF/, ''))
  if (native.DB?.dbType !== 'sqlite' || typeof native.DB.dsn !== 'string' || native.DB.dsn.startsWith('file:'))
    throw new Error('当前图形恢复支持使用文件路径的 SQLite 实例')
  const database = native.DB.dsn.split('?')[0]
  if (!database) throw new Error('服务实例缺少数据库路径')
  return { configPath: resolve(configPath), executable: engineOverride || resolve(base, cfg.lolo.executable), workingDirectory,
    dataDirectory: resolve(workingDirectory, native.Resources?.DataPath || 'data'), database: resolve(workingDirectory, database), mode: native.Game?.EntranceMode || 'full', allAccountOpen: native.Game?.AllAccountOpen !== false }
}

export async function prepareManagedServer(configPath, output, engine) {
  const cfg = JSON.parse((await readFile(configPath, 'utf8')).replace(/^\uFEFF/, ''))
  if (!cfg.lolo || resolve(dirname(configPath), cfg.lolo.executable) === resolve(engine)) return configPath
  const base = dirname(configPath)
  for (const key of ['accounts', 'pack_dir', 'tls_cert', 'tls_key']) if (cfg[key]) cfg[key] = resolve(base, cfg[key])
  if (cfg.pack_channels) for (const key of Object.keys(cfg.pack_channels)) cfg.pack_channels[key] = resolve(base, cfg.pack_channels[key])
  cfg.lolo.working_directory = resolve(base, cfg.lolo.working_directory)
  cfg.lolo.executable = engine
  const pending = output + '.' + randomUUID() + '.tmp'
  try {
    await writeFile(pending, JSON.stringify(cfg, null, 2), { flag: 'wx', mode: 0o600 })
    await rename(pending, output)
  } finally { await rm(pending, { force: true }) }
  return output
}

export class AccountImport {
  constructor({ invoke, instance }) { this.invoke = invoke; this.instance = instance; this.pending = null }
  async preview(archive) {
    this.pending = null
    const instance = await this.instance()
    const hasDatabase = await access(instance.database).then(() => true, () => false)
    const value = await this.invoke(instance, ['save-import', 'inspect', '--archive', archive, ...(hasDatabase ? ['--database', instance.database] : [])])
    const garden = value.kind === 'garden'
    if (!/^[a-f0-9]{64}$/.test(value.sha256) || (garden ? !Array.isArray(value.layouts) || !value.layouts.length || !Array.isArray(value.targets)
      : !Number.isInteger(value.uid) || value.uid < 1 || value.uid > 0xffffffff || !value.counts))
      throw new Error('服务组件返回了无效预览，请先更新游戏服务组件')
    this.pending = { instance, archive, value }
    return value
  }
  async apply(replaceExisting, { owner, uid } = {}) {
    const pending = this.pending
    if (!pending) throw new Error('请先选择账号备份并预览')
    const current = await this.instance()
    if (['configPath', 'executable', 'workingDirectory', 'database'].some(key => current[key] !== pending.instance[key])) {
      this.pending = null; throw new Error('所选服务实例已变化，请重新预览')
    }
    if (pending.value.requires_replace && !replaceExisting) throw new Error('请先明确选择更新已有账号')
    if (pending.value.kind === 'garden') {
      if (!replaceExisting) throw new Error('请确认替换所选账号家园布局')
      if (!pending.value.layouts.some(layout => layout.owner === Number(owner)) || !pending.value.targets.some(target => target.uid === Number(uid))) throw new Error('请选择本次预览中的源家园和本服账号')
      const value = await this.invoke(current, ['save-import', 'garden-apply', '--archive', pending.archive, '--database', current.database,
        '--instance', current.workingDirectory, '--digest', pending.value.sha256, '--owner', String(owner), '--uid', String(uid), '--replace'])
      this.pending = null; return value
    }
    if (!await access(current.database).then(() => true, () => false)) await this.invoke(current, ['save-import', 'init', '--database', current.database])
    const value = await this.invoke(current, ['save-import', 'apply', '--archive', pending.archive, '--database', current.database,
      '--instance', current.workingDirectory, '--digest', pending.value.sha256, ...(replaceExisting ? ['--replace'] : [])])
    this.pending = null
    return value
  }
  async policy(mode) {
    if (!['original', 'full'].includes(mode)) throw new Error('请选择有效的入口模式')
    const instance = await this.instance()
    return this.invoke(instance, ['save-import', 'policy', '--instance', instance.workingDirectory, '--mode', mode])
  }
  async worldHistory() {
    const pending = this.pending
    if (!pending || pending.value.kind === 'garden' || !pending.value.requires_replace || !['nebula_pages', 'global_collected_ids', 'scenic_and_battle_flags', 'timed_challenges', 'world_riddles'].some(key => pending.value.counts?.[key] > 0)) throw new Error('请先预览包含星云树或探索历史的同 UID 账号备份')
    const current = await this.instance()
    if (['configPath', 'executable', 'workingDirectory', 'database'].some(key => current[key] !== pending.instance[key])) { this.pending = null; throw new Error('所选服务实例已变化，请重新预览') }
    const result = await this.invoke(current, ['save-import', 'world-apply', '--archive', pending.archive, '--database', current.database,
      '--instance', current.workingDirectory, '--digest', pending.value.sha256])
    this.pending = null; return result
  }
}
