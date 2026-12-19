import { execFile } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'
import { importInstance } from './account-import.mjs'

const run = promisify(execFile)
const reader = fileURLToPath(new URL('./player_nicknames.py', import.meta.url))

// Local manager only. Never cache a name across instance switches or renames.
// Missing UID = no saved character. Empty name = character with a default name.
export async function loadPlayerNicknames(config, python) {
  try {
    const { database } = await importInstance(config)
    const { stdout } = await run(python, ['-I', '-B', '-X', 'utf8', reader, database], {
      windowsHide: true, timeout: 4500, maxBuffer: 4 * 1024 * 1024, encoding: 'utf8'
    })
    const rows = JSON.parse(stdout)
    if (!Array.isArray(rows) || rows.length > 10000) throw Error()
    const names = new Map()
    for (const row of rows) {
      if (!Array.isArray(row) || row.length !== 2) throw Error()
      const [uid, value] = row
      if (!Number.isInteger(uid) || uid < 1 || uid > 0xffffffff || names.has(uid) ||
          typeof value !== 'string' || value.length > 160) throw Error()
      const name = value.replace(/[\p{Cc}\u061C\u200E\u200F\u202A-\u202E\u2066-\u2069]/gu, '').trim()
      const placeholder = name === '玩家' + uid || name === 'UID ' + uid || name === 'UID' + uid
      names.set(uid, placeholder ? '' : name)
    }
    return { names, warning: '' }
  } catch {
    // Do not pass a database path, a config error or subprocess output to the UI.
    return { names: new Map(), warning: '暂时无法读取游戏昵称，仍可按 UID 或登记名查找。请核对实例后重试。' }
  }
}
