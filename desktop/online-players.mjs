import { randomUUID } from 'node:crypto'
import { lstat, mkdir, readFile, realpath } from 'node:fs/promises'
import { join, resolve } from 'node:path'

const uint32 = value => Number.isInteger(value) && value >= 0 && value <= 0xffffffff
const configKey = value => { const path = resolve(value); return process.platform === 'win32' ? path.toLowerCase() : path }
const unavailable = (status, reason) => ({ available: false, status, reason })

// Private server bridge: the renderer cannot select another file or instance.
export class OnlinePlayers {
  constructor({ root, now = () => Date.now() }) {
    this.root = resolve(root)
    this.now = now
    this.current = null
  }

  async prepare(config) {
    await mkdir(this.root, { recursive: true })
    const root = await realpath(this.root)
    const session = randomUUID()
    const directory = join(root, session)
    await mkdir(directory, { mode: 0o700 })
    const file = join(directory, 'players.json')
    this.current = { session, directory, file, config: configKey(config), startedAt: this.now() }
    return { MIAOMIAO_ONLINE_STATUS_FILE: file, MIAOMIAO_ONLINE_STATUS_SESSION: session }
  }

  async read({ running, config }) {
    if (!running) return unavailable('stopped', '服务已停止，启动服务后可查看在线玩家。')
    const current = this.current
    if (!current || !config || current.config !== configKey(config))
      return unavailable('waiting', '等待当前实例的游戏服务上报在线会话。')
    try {
      const directory = await lstat(current.directory)
      if (!directory.isDirectory() || directory.isSymbolicLink() || await realpath(current.directory) !== current.directory)
        return unavailable('unavailable', '在线玩家目录不可用。')
      const info = await lstat(current.file)
      if (!info.isFile() || info.isSymbolicLink() || info.size > 2 * 1024 * 1024)
        return unavailable('unavailable', '在线玩家快照无效。')
      const value = JSON.parse(await readFile(current.file, 'utf8'))
      if (this.current !== current) return unavailable('waiting', '等待当前启动会话。')
      if (!validSnapshot(value, current)) return unavailable('unavailable', '在线玩家快照校验未通过。')
      const age = this.now() - value.sampled_at_ms
      if (age < -2000 || age > 10000) return unavailable('stale', '在线会话暂未更新，请稍后刷新并检查游戏服务状态。')
      return { available: true, status: 'running', count: value.count, sampled_at_ms: value.sampled_at_ms,
        players: value.players.map(row => ({ uid: row.uid, local_user_id: row.local_user_id,
          name: row.name, scene_id: row.scene_id, channel_id: row.channel_id, platform: ['Android', 'Windows'].includes(row.platform) ? row.platform : '' })) }
    } catch (error) {
      if (error.code === 'ENOENT') return unavailable('waiting', '游戏服务正在启动，等待首次在线会话。')
      return unavailable('unavailable', '暂时无法读取在线会话，请稍后刷新。')
    }
  }
}

function validSnapshot(value, current) {
  if (!value || value.version !== 1 || value.session !== current.session || value.state !== 'running' ||
      !Number.isSafeInteger(value.pid) || value.pid <= 0 || !Number.isSafeInteger(value.sampled_at_ms) ||
      value.sampled_at_ms < current.startedAt - 1000 || !Array.isArray(value.players) ||
      value.players.length > 10000 || value.count !== value.players.length) return false
  const seen = new Set()
  return value.players.every(row => {
    if (!row || !uint32(row.uid) || !uint32(row.local_user_id) || row.local_user_id === 0 ||
        !uint32(row.scene_id) || !uint32(row.channel_id) || typeof row.name !== 'string' ||
        row.name.length > 512 || seen.has(row.local_user_id)) return false
    seen.add(row.local_user_id)
    return true
  })
}
