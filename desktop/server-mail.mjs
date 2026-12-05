import { createHash, randomUUID } from 'node:crypto'
import { lstat, mkdir, open, readFile, readdir, realpath, rename, unlink } from 'node:fs/promises'
import { join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const configKey = value => resolve(value).toLowerCase()
const allowed = new Set([101,102,104,108,109,110,114,119,126,134,6044])
const mailItems = new Set([...allowed, ...[101, 170, 171, 172, 180, 181, 182, 190, 191, 192, 205, 206, 250, 251, 252, 260, 270, 271, 272, 280, 1000, 1001, 1002, 1003, 1010, 1011, 1012, 1013, 1020, 1021, 1022, 1023, 1030, 1031, 1032, 1033, 1101, 1102, 1103, 1104, 1201, 1202, 1203, 1204, 31101, 31102, 31103, 31104, 31201, 31202, 31302, 32101, 32102, 32103, 32201, 32202, 32204, 33102, 33103, 33104, 33202, 33203, 33204, 34101, 34102, 34103, 34104, 34105, 34202, 34203, 34301, 34302, 34304, 5000001, 5000002, 5000003, 5000004, 5000005, 5000006, 5000007, 5000008, 5000009, 5000010, 5000011, 5000012, 5000013, 5000014, 5000015]])
async function jsonFile(file, maximum = 1024 * 1024) {
  const s = await lstat(file)
  if (!s.isFile() || s.isSymbolicLink() || s.size > maximum) throw new Error('邮件记录文件无效')
  return JSON.parse(await readFile(file, 'utf8'))
}
async function save(file, value) {
  const pending = file + '.' + randomUUID() + '.tmp'
  const f = await open(pending, 'wx', 0o600)
  try { await f.writeFile(JSON.stringify(value)); await f.sync() } finally { await f.close() }
  await rename(pending, file)
}
export function mailContent(input) {
  if (!input || typeof input !== 'object' || Object.keys(input).some(k => !['sender','title','content','days','awards','recipient_uid'].includes(k))) throw new Error('邮件内容无效')
  const result = { sender: String(input.sender || '').trim(), title: String(input.title || '').trim(), content: String(input.content || ''), days: input.days, awards: input.awards }
  if ('recipient_uid' in input) {
    if (!Number.isInteger(input.recipient_uid) || input.recipient_uid < 1 || input.recipient_uid > 0xffffffff) throw new Error('玩家 UID 无效')
    result.recipient_uid=input.recipient_uid
  }
  if (!result.sender || [...result.sender].length > 40 || !result.title || [...result.title].length > 100 || !result.content.trim() || [...result.content].length > 8000 || Object.values(result).some(v => typeof v === 'string' && v.includes('\0')) || !Number.isInteger(result.days) || result.days < 1 || result.days > 90 || !Array.isArray(result.awards) || result.awards.length > mailItems.size) throw new Error('请填写发件人、标题、正文和1至90天有效期')
  const seen = new Set()
  result.awards = result.awards.map(row => {
    if (!row || Object.keys(row).some(k => !['item_id','num'].includes(k)) || !mailItems.has(row.item_id) || seen.has(row.item_id) || !Number.isSafeInteger(row.num) || row.num < 1 || row.num > 1000000) throw new Error('每种奖励限1至1000000，不能重复选择')
    seen.add(row.item_id); return { item_id: row.item_id, num: row.num }
  }).sort((a,b) => a.item_id - b.item_id)
  return result
}

// A private server GUI controller. Paths and the active instance never come
// from renderer arguments; pending sends retain their original idempotency ID.
export class ServerMail {
  constructor({ root, now = () => Date.now(), timeout = 30000 }) { this.root = resolve(root); this.now = now; this.timeout = timeout; this.current = null }
  async directory(path) {
    const s = await lstat(path)
    if (!s.isDirectory() || s.isSymbolicLink() || (await realpath(path)).toLowerCase() !== resolve(path).toLowerCase()) throw new Error('邮件工作目录不可用')
  }
  async prepare(config) {
    await mkdir(this.root, { recursive: true, mode: 0o700 })
    const info = await lstat(this.root)
    if (!info.isDirectory() || info.isSymbolicLink()) throw new Error('邮件工作目录不可用')
    this.root = await realpath(this.root)
    await this.directory(this.root)
    const session = randomUUID(), folder = join(this.root, session)
    await mkdir(folder, { mode: 0o700 }); await mkdir(join(folder,'requests'), { mode: 0o700 }); await mkdir(join(folder,'responses'), { mode: 0o700 })
    const drafts = join(this.root, 'drafts-' + createHash('sha256').update(configKey(config)).digest('hex').slice(0,16))
    await mkdir(drafts, { recursive: true, mode: 0o700 }); await this.directory(drafts)
    this.current = { session, folder, drafts, config: configKey(config), target: resolve(config) }
    return { MIAOMIAO_MAIL_ADMIN_DIR: folder, MIAOMIAO_MAIL_ADMIN_SESSION: session }
  }
  active({ running, config }) {
    const cur = this.current
    if (!running || !cur || !config || configKey(config) !== cur.config) throw new Error('请先启动当前实例，再使用全服邮件')
    return cur
  }
  async request(cur, operation, args = {}) {
    if (this.current !== cur) throw new Error('服务会话已改变，请重新预览')
    await this.directory(cur.folder); await this.directory(join(cur.folder,'requests')); await this.directory(join(cur.folder,'responses'))
    const id = randomUUID()
    await save(join(cur.folder,'requests',id+'.json'), { version:1, session:cur.session, id, operation, ...args })
    const end = this.now() + this.timeout
    do {
      if (this.current !== cur) throw new Error('服务会话已改变；发送结果可在原实例记录中核对')
      try {
        const response = await jsonFile(join(cur.folder,'responses',id+'.json'), 2*1024*1024)
        if (response.version !== 1 || response.session !== cur.session || response.id !== id) throw new Error('邮件响应校验失败')
        if (response.error) throw new Error(response.error)
        if (!response.value || typeof response.value !== 'object') throw new Error('邮件响应不完整')
        return response.value
      } catch (error) { if (error.code !== 'ENOENT') throw error }
      await delay(100)
    } while (this.now() < end)
    if (operation.startsWith('events-')) throw new Error('暂未收到操作回执，请刷新烟花与公告核对结果')
    if (operation === 'discard-preview') throw new Error('暂未收到删除回执，请刷新待处理预览或重试删除')
    throw new Error('暂未收到发送结果。请保留此批次并点「继续／重试」，不会重复发信。')
  }
  async createCode(input, context) {
    const cur = this.active(context)
    const def = { code:String(input.code || '').trim().toUpperCase(), expires_at:Number(input.expires_at), quota:Number(input.quota), item_id:Number(input.item_id), quantity:Number(input.quantity) }
    if (!/^[A-Z0-9-]{4,64}$/.test(def.code)) throw new Error('兑换码应为 4～64 位字母、数字或短横线')
    if (!Number.isSafeInteger(def.expires_at) || def.expires_at <= Math.floor(this.now()/1000)) throw new Error('请选择未来的截止时间')
    if (!allowed.has(def.item_id) || [def.quota,def.quantity].some(n => !Number.isSafeInteger(n) || n<1 || n>1000000)) throw new Error('请选择有效的奖励和领取名额')
    return this.request(cur, 'redemption-create', { redemption:def })
  }
  async wardrobe(uid, digest, context) {
    const cur = this.active(context)
    const id = Number(uid)
    if (!Number.isSafeInteger(id) || id <= 0 || id > 0xffffffff) throw new Error('请选择有效的玩家 UID')
    if (digest !== null && !/^[a-f0-9]{64}$/.test(digest)) throw new Error('请先预览本次补领')
    return this.request(cur, digest === null ? 'wardrobe-preview' : 'wardrobe-apply', { uid:id, wardrobe_sha256:digest || '' })
  }
  async wardrobeAll(context) {
    const result = await this.request(this.active(context), 'wardrobe-all')
    if (!Number.isSafeInteger(result.accounts) || result.accounts < 0) throw new Error('服饰补领回执无效')
    return result
  }
  async state(context, page = 0) {
    if (!Number.isSafeInteger(page) || page < 0) throw new Error('待办页码无效')
    const cur = this.active(context), value = await this.request(cur,'catalog')
    const delivered = new Set((value.history || []).map(row => row.id))
    const drafts = []
    const names = (await readdir(cur.drafts)).filter(n => n.endsWith('.json') && uuid.test(n.slice(0, -5)))
    for (const name of names) {
      if (delivered.has(name.slice(0, -5))) continue
      let row
      try { row = await jsonFile(join(cur.drafts, name)) }
      catch (error) { if (error.code === 'ENOENT') continue; throw error }
      if (row.config !== cur.config || row.receipt) continue
      if (row.id !== name.slice(0, -5)) throw new Error('邮件预览批次号与文件不符')
      drafts.push({ id: row.id, content: row.content, title: row.content.title,
        recipients: row.recipients, attempted: Boolean(row.attempted), discarding: Boolean(row.discarding), previewed_at_ms: row.previewed_at_ms })
    }
    const attempted = drafts.filter(row => row.attempted || row.discarding).map(row => row.id)
    const discarded = new Set()
    for (let i = 0; i < attempted.length; i += 100) {
      const batch = attempted.slice(i, i + 100)
      const { delivered_ids, discarded_ids = [] } = await this.request(cur, 'receipts', { batch_ids: batch })
      if (!Array.isArray(delivered_ids) || delivered_ids.some(id => !batch.includes(id))) throw new Error('邮件批次核对结果无效')
      if (!Array.isArray(discarded_ids) || discarded_ids.some(id => !batch.includes(id) || delivered_ids.includes(id))) throw new Error('邮件批次核对结果无效')
      for (const id of delivered_ids) delivered.add(id)
      for (const id of discarded_ids) discarded.add(id)
    }
    if (this.current !== cur) throw new Error('服务会话已改变，请刷新当前实例')
    for (const id of discarded) {
      try { await unlink(join(cur.drafts, id + '.json')) } catch (error) { if (error.code !== 'ENOENT') throw error }
    }
    const pending = drafts.filter(row => !delivered.has(row.id) && !discarded.has(row.id))
    pending.sort((a, b) => b.previewed_at_ms - a.previewed_at_ms || a.id.localeCompare(b.id))
    const pages = Math.ceil(pending.length / 100)
    const current = Math.min(page, Math.max(0, pages - 1))
    return { ...value, pending: pending.slice(current * 100, (current + 1) * 100),
      pending_total: pending.length, pending_page: current, pending_pages: pages, target: cur.target }
  }
  async preview(input, context) {
    const cur = this.active(context), content = mailContent(input)
    const result = await this.request(cur,'preview',{ content })
    if (!Number.isInteger(result.recipients) || result.recipients < 1 || !/^[0-9a-f]{64}$/.test(result.audience_sha256) || !Number.isSafeInteger(result.previewed_at_ms)) throw new Error('邮件预览校验失败')
    const row = { id:randomUUID(), config:cur.config, content, ...result }
    await save(join(cur.drafts,row.id+'.json'),row)
    return { ...row, target:cur.target }
  }
  async send(id, context) {
    if (!uuid.test(id || '')) throw new Error('请先预览邮件')
    const cur = this.active(context); await this.directory(cur.drafts)
    const file = join(cur.drafts,id+'.json'), row = await jsonFile(file)
    if (row.id !== id || row.config !== cur.config) throw new Error('此预览属于另一个实例')
    if (row.receipt) return row.receipt
    if (row.discarding) throw new Error('此预览已请求删除，请刷新或重试删除')
    const content = mailContent(row.content)
    row.attempted = true; await save(file,row)
    const receipt = await this.request(cur,'send',{ batch_id:row.id, audience_sha256:row.audience_sha256, previewed_at_ms:row.previewed_at_ms, content })
    if (receipt.id !== id || receipt.delivered !== true || receipt.recipients !== row.recipients) throw new Error('邮件回执不完整，请保留原批次重试核对')
    row.receipt = receipt; await save(file,row); return receipt
  }
  async discard(id, context) {
    if (typeof id !== 'string' || !uuid.test(id)) throw new Error('无效的邮件预览批次号')
    const cur = this.active(context)
    await this.directory(cur.drafts)
    const file = join(cur.drafts, id + '.json')
    let row
    try { row = await jsonFile(file) }
    catch (error) { if (error.code === 'ENOENT') return { id, absent:true }; throw error }
    if (row.id !== id || row.config !== cur.config) throw new Error('此预览属于另一个实例')
    await save(file, { ...row, discarding:true })
    const result = await this.request(cur, 'discard-preview', { batch_id:id })
    if (result.id !== id || typeof result.delivered !== 'boolean') throw new Error('未能核对删除结果，请刷新后重试')
    if (this.current !== cur) throw new Error('服务会话已改变，请在原实例刷新')
    try { await unlink(file) } catch (error) { if (error.code !== 'ENOENT') throw error }
    return result
  }
}
