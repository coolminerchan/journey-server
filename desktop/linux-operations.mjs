// Only the authenticated administrator may reach these actions. The host
// selects one local instance and serializes writes with other management jobs.
import { execFile } from 'node:child_process'
import { join } from 'node:path'
import { promisify } from 'node:util'
import { ActivityManager } from './activity-manager.mjs'
import { gameplayOptions, setGameplayOption } from './local-gameplay-options.mjs'
import { ServerMail } from './server-mail.mjs'

const run = promisify(execFile)
const reject = (status, message) => Object.assign(new Error(message), { status })
export const operationNames = Object.freeze([
  'activity-catalog', 'activity-apply',
  'server-gameplay-options', 'server-gameplay-option-set',
  'server-mail-state', 'server-mail-preview', 'server-mail-send', 'server-mail-discard',
  'server-host-events', 'server-redemption-create',
  'server-wardrobe-preview', 'server-wardrobe-apply', 'server-wardrobe-status', 'server-wardrobe-all'
])

// Keep OS errors, SQLite diagnostics, subprocess arguments and paths private.
function message(text, fallback) {
  if (text === '玩家不在线') return '玩家未在线。可使用全服补领，等待下次上线发放。'
  return typeof text === 'string' && /^[\p{Script=Han}][\p{Script=Han}A-Za-z0-9 ，。！？：、；（）「」～–·…-]{1,160}$/u.test(text)
    ? text : fallback
}

async function activityCommand(instance, args) {
  let reply
  try {
    reply = await run(instance.executable, args, {
      cwd: instance.workingDirectory, windowsHide: true, timeout: 60000, maxBuffer: 4 << 20
    })
  } catch (err) {
    const detail = /^Error: ([^\r\n]+)$/m.exec(err.stderr || '')?.[1]
    throw reject(409, message(detail, '活动操作未完成，请刷新档期并核对活动选择。'))
  }
  // catalog/apply also return the absolute policy and backup file names.
  const { policy, choices, scene_themes, sha256, warning, blessing_tree_count } = JSON.parse(reply.stdout)
  return { policy, choices, scene_themes, sha256, warning, blessing_tree_count }
}

function playerUID(value) {
  if ((typeof value !== 'number' && typeof value !== 'string') ||
      !/^[1-9]\d{0,9}$/.test(String(value)) || Number(value) > 0xffffffff)
    throw reject(400, '请输入有效的玩家 UID。')
  return Number(value)
}

export class LinuxOperations {
  constructor(host) {
    this.host = host
    this.mail = new ServerMail({ root: join(host.home, 'server-mail') })
    this.activities = new ActivityManager({ instance: () => host.instance, invoke: activityCommand })
  }

  async prepare() {
    return this.mail.prepare(this.host.config)
  }

  async invoke(name, args = {}) {
    if (!operationNames.includes(name)) throw reject(404, '没有此管理操作。')
    if (!args || typeof args !== 'object' || Array.isArray(args)) throw reject(400, '参数格式有误。')
    try {
      return await this.dispatch(name, args)
    } catch (err) {
      if (err.status) throw err
      throw reject(409, message(err.message, '操作未完成，请核对当前实例、服务状态和操作参数。'))
    }
  }

  async dispatch(name, args) {
    const { host, mail } = this
    const { instance } = host
    if (!instance || host.closing) throw reject(409, '当前实例不可用。')
    switch (name) {
      case 'activity-catalog': return this.activities.catalog()
      case 'activity-apply': {
        const { policy, sha256 } = args
        if (!policy || typeof policy !== 'object' || Array.isArray(policy) || typeof sha256 !== 'string' ||
            !/^[a-f0-9]{64}$/.test(sha256)) throw reject(400, '请先加载档期再选择活动。')
        if (Buffer.byteLength(JSON.stringify(policy)) > 128 * 1024) throw reject(413, '档期配置文件过大。')
        return this.activities.apply(undefined, policy, sha256)
      }
      case 'server-gameplay-options': return gameplayOptions(instance.dataDirectory)
      case 'server-gameplay-option-set':
        await host.offline()
        if (typeof args.key !== 'string') throw reject(400, '玩法选项无效。')
        await setGameplayOption(instance.dataDirectory, args.key, args.enabled)
        return gameplayOptions(instance.dataDirectory)
    }
    if (!await host.ready()) throw reject(409, '请先启动游戏服务，等待网关就绪。')
    const context = { running: true, config: host.config }
    switch (name) {
      case 'server-mail-state': {
        const { ready, resources, upgrade_materials, history, pending, pending_total, pending_page, pending_pages } =
          await mail.state(context, args.page)
        return {
          ready, resources, upgrade_materials, pending, pending_total, pending_page, pending_pages,
          target: host.settings.endpoints.name,
          history: (history || []).map(({ id, title, sent_at, recipients }) => ({ id, title, sent_at, recipients }))
        }
      }
      case 'server-mail-preview': {
        if (![args.sender, args.title, args.content].every(value => typeof value === 'string'))
          throw reject(400, '请填写发件人、标题和正文。')
        const { id, content, recipients, previewed_at_ms } = await mail.preview(args, context)
        return { id, content, recipients, previewed_at_ms, target: host.settings.endpoints.name }
      }
      case 'server-mail-send':
      case 'server-mail-discard':
        if (typeof args.id !== 'string') throw reject(400, '请先预览邮件。')
        return name === 'server-mail-send' ? mail.send(args.id, context) : mail.discard(args.id, context)
      case 'server-redemption-create':
        if (typeof args.code !== 'string') throw reject(400, '请填写兑换码。')
        return mail.createCode(args, context)
      case 'server-wardrobe-preview': return mail.wardrobe(playerUID(args.uid), null, context)
      case 'server-wardrobe-apply':
        if (typeof args.sha256 !== 'string') throw reject(400, '请先预览服饰补领。')
        return mail.wardrobe(playerUID(args.uid), args.sha256, context)
      case 'server-wardrobe-status':
        return mail.request(mail.active(context), 'wardrobe-status', { uid: playerUID(args.uid) })
      case 'server-wardrobe-all': return mail.wardrobeAll(context)
      case 'server-host-events': {
        const { operation, target, id, text } = args
        if (!['state', 'preview', 'schedule', 'cancel', 'announce'].includes(operation))
          throw reject(400, '请选择烟花或公告操作。')
        if (['preview', 'schedule'].includes(operation) && !Number.isSafeInteger(target))
          throw reject(400, '请填写燃放时间。')
        if (['schedule', 'cancel'].includes(operation) && (typeof id !== 'string' || !id || id.length > 256))
          throw reject(400, '请先选择烟花场次。')
        if (operation === 'announce' && (typeof text !== 'string' || [...text].length > 120))
          throw reject(400, '请填写 1 至 120 字的单行纯文字公告。')
        const event = operation === 'announce' ? { text } : operation === 'cancel' ? { id }
          : operation === 'schedule' ? { target, id } : operation === 'preview' ? { target } : {}
        return mail.request(mail.active(context), 'events-' + operation, { event })
      }
      default: throw reject(404, '没有此管理操作。')
    }
  }
}
