import { readFile, rename, writeFile, rm } from 'node:fs/promises'
import { randomUUID } from 'node:crypto'
import { join } from 'node:path'

const defaults = Object.freeze({
  wardrobe_unreleased_claim_enabled: false,
  redemption_codes_enabled: false,
  invite_recall_enabled: false,
  koi_activity_enabled: false,
  photo_share_enabled: true,
  gomoku_online_enabled: false,
  virtual_month_card_enabled: false
})
const queue = new Map()

async function readRules(path) {
  try {
    const value = JSON.parse((await readFile(path, 'utf8')).replace(/^\uFEFF/, ''))
    if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('玩法配置格式错误')
    return value
  } catch (error) {
    if (error.code === 'ENOENT') return {}
    throw error
  }
}

export async function gameplayOptions(dataDirectory) {
  const rules = await readRules(join(dataDirectory, 'GameplayRules.json'))
  return Object.fromEntries(Object.entries(defaults).map(([key, fallback]) => {
    const value = rules[key] ?? fallback
    if (typeof value !== 'boolean') throw new Error('玩法配置中的开关值无效')
    return [key, value]
  }))
}

export function setGameplayOption(dataDirectory, key, enabled) {
  if (!Object.hasOwn(defaults, key) || typeof enabled !== 'boolean') throw new Error('请选择有效的玩法选项')
  const path = join(dataDirectory, 'GameplayRules.json')
  const previous = queue.get(path) || Promise.resolve()
  const next = previous.catch(() => {}).then(async () => {
    const rules = await readRules(path)
    if (rules[key] === enabled) return
    const temporary = path + '.' + randomUUID() + '.tmp'
    try {
      await writeFile(temporary, JSON.stringify({ ...rules, [key]: enabled }, null, 2)+'\n', { flag:'wx', mode:0o600 })
      await rename(temporary, path)
    } finally {
      await rm(temporary, { force:true })
    }
  })
  queue.set(path, next)
  return next.finally(() => { if (queue.get(path) === next) queue.delete(path) })
}
