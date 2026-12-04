import { constants } from 'node:fs'
import { copyFile, lstat, readFile, rename, writeFile } from 'node:fs/promises'
import { randomUUID } from 'node:crypto'
import { dirname, join, resolve } from 'node:path'

const program = '2026-10-21-14-06-13'
const oldValue = program + '_2026-11-07-22-39-39'
const newValue = program + '_2026-11-25-19-54-31'
async function json(path) {
  const info = await lstat(path)
  if (!info.isFile() || info.isSymbolicLink() || info.size > 512 * 1024) throw new Error('兼容配置文件无效')
  const bytes = await readFile(path)
  return { bytes, value: JSON.parse(bytes.toString('utf8').replace(/^\uFEFF/, '')) }
}

// Private GUI maintenance only. Update one confirmed legacy mapping while
// stopped. Accounts, credentials, saves and unrelated/custom mappings stay put.
export async function ensureBilibiliCompatibility(configPath, { allowWrite = false, probe } = {}) {
  const { value: config } = await json(configPath)
  if (!config.lolo?.working_directory) return { changed: false, reason: 'no-native-instance' }
  const working = resolve(dirname(configPath), config.lolo.working_directory)
  const { value: native } = await json(join(working, 'config.json'))
  if (typeof native.Resources?.DataPath !== 'string') return { changed: false, reason: 'no-version-table' }
  const target = join(resolve(working, native.Resources.DataPath), 'ClientVersion.json')
  const { bytes, value } = await json(target)
  const current = value.VersionMap?.[program]
  if (current === newValue) return { changed: false, program, resource_version: '2026-11-25-19-54-31', target }
  if (current !== oldValue) return { changed: false, reason: 'custom-mapping-preserved', target }
  if (!allowWrite || typeof probe !== 'function' || await probe(config.listen) || await probe(native.GateWay?.OuterAddr))
    throw new Error('请先在管理界面正常停止服务，再更新 B 服兼容配置并重新启动；账号和原访问码保留')
  if (!(await readFile(target)).equals(bytes)) throw new Error('兼容配置已变化，请重新操作')
  value.VersionMap[program] = newValue
  const id = randomUUID(), backup = target + '.before-bilibili-1125-' + id + '.json'
  const pending = target + '.' + id + '.tmp'
  await copyFile(target, backup, constants.COPYFILE_EXCL)
  await writeFile(pending, JSON.stringify(value, null, 2) + '\n', { flag: 'wx', mode: 0o600 })
  await rename(pending, target)
  return { changed: true, program, resource_version: '2026-11-25-19-54-31', target, backup }
}
