const byId = id => document.getElementById(id)
const form = byId('registration'), username = byId('username'), password = byId('password')
const confirm = byId('confirm'), submit = byId('submit'), tip = byId('status')
const origin = window.location.origin
const slot = 'journey.registration.account.v1'
let mode = 'signup', pending, busy = false, version = 0, doneTimer, copyTimer

function save(value) {
  pending = value
  try {
    if (value) sessionStorage.setItem(slot, JSON.stringify(value))
    else sessionStorage.removeItem(slot)
  } catch {}
}
function restore() {
  try { pending ||= JSON.parse(sessionStorage.getItem(slot)) } catch {}
  if (!(pending?.until > Date.now()) || !/^[A-Za-z0-9_-]{43}$/.test(pending.request)) save(null)
}
async function api(path, body) {
  const controller = new AbortController()
  const timeout = setTimeout(() => controller.abort(), 30000)
  try {
    const response = await fetch('/api/' + path, {
      signal: controller.signal, credentials:'omit', redirect:'error', cache:'no-store',
      ...(body ? {method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)} : {})
    })
    const data = await response.json()
    if (!response.ok) throw Object.assign(new Error(),{reason:data.error || '暂时无法办理，请稍后再试。'})
    return data
  } catch (error) {
    throw Error(error.reason || '连接中断，请稍后重试。注册时请沿用相同账号和密码。')
  } finally { clearTimeout(timeout) }
}

function mask(visible) {
  password.type = visible ? 'text' : 'password'
  byId('reveal').textContent = visible ? '隐藏' : '显示'
  byId('reveal').setAttribute('aria-pressed', String(visible))
  byId('reveal').setAttribute('aria-label', visible ? '隐藏密码' : '显示密码')
}
function clearPersonal() {
  clearTimeout(doneTimer)
  mask(false)
  username.value = password.value = confirm.value = ''
  byId('uid').textContent = byId('account').textContent = tip.textContent = ''
  byId('result').hidden = true
  form.hidden = true
}
function lock(value) {
  busy = value
  for (const elem of [username, password, confirm, submit, byId('signup'), byId('signin'),byId('reveal')])
    elem.disabled = value
  submit.textContent = value ? '正在提交…' : mode === 'signup' ? '注册账号' : '登录'
}
async function show(next) {
  const turn = ++version
  mode = next
  const signup = next === 'signup'
  clearPersonal()
  lock(false)
  restore()
  for (const name of ['signup','signin']) byId(name).setAttribute('aria-pressed',String(mode === name))
  byId('heading').textContent = signup ? '创建旅程账号' : '登录旅程账号'
  byId('intro').textContent = signup ? '正在检查注册状态…' : '查看账号与玩家 UID，进入游戏请使用客户端。'
  byId('reload').hidden = true
  byId('confirm-field').hidden = !signup
  confirm.required = signup
  password.autocomplete = signup ? 'new-password' : 'current-password'
  if (!window.isSecureContext || !window.crypto?.subtle) {
    byId('intro').textContent = '请使用服主提供的 HTTPS 网址访问。'
    return
  }
  if (signup) {
    try {
      const data = await api('registration')
      if (turn !== version) return
      if (!data.registrationEnabled || (!data.accepting && !pending)) {
        byId('intro').textContent = (data.registrationEnabled ? '注册名额已满。' : '暂未开放注册。') + '已有账号仍可登录。'
        byId('reload').hidden = false
        return
      }
      byId('intro').textContent = pending ? '如上次注册中断，请使用原账号和密码重试。' : '同一个账号可以在电脑和手机上使用。'
    } catch (e) {
      if (turn !== version) return
      byId('intro').textContent = e.message
      byId('reload').hidden = false
      return
    }
  }
  form.hidden = false
}
async function nonce(account) {
  restore()
  const data = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(account.toLowerCase()))
  const tag = btoa(String.fromCharCode(...new Uint8Array(data)))
  if (pending?.tag !== tag) {
    const request = btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(32))))
      .replaceAll('+','-').replaceAll('/','_').replaceAll('=','')
    save({tag,request,until:Date.now()+900000})
  }
  return pending.request
}
form.addEventListener('submit', async event => {
  event.preventDefault()
  if (busy || form.hidden) return
  const account = username.value.trim(), secret = password.value, signup = mode === 'signup'
  function fail(input,message) { tip.textContent = message; input.focus() }
  if (!/^[A-Za-z0-9_]{3,24}$/.test(account)) return fail(username,'账号只能使用 3 至 24 位英文字母、数字和下划线。')
  if ([...secret].length < 8 || [...secret].length > 72 || !secret.trim()) return fail(password,'请输入 8 至 72 个字符的密码，不能全为空格。')
  if (signup && confirm.value !== secret) return fail(confirm,'两次输入的密码不一致。')
  const turn = version
  tip.textContent = ''
  lock(true)
  mask(false)
  try {
    const result = signup
      ? await api('register',{username:account,password:secret,request:await nonce(account)})
      : await api('account/login',{username:account,password:secret,platform:'web'})
    if (turn !== version) return
    if (!Number.isSafeInteger(result.uid) || result.uid <= 0 || !result.username) throw Error('未收到完整账号信息，请重试。')
    save(null)
    clearPersonal()
    byId('heading').textContent = signup ? '注册成功' : '登录成功'
    byId('intro').textContent = '请妥善保管账号和密码。'
    byId('account').textContent = result.username
    byId('uid').textContent = String(result.uid)
    byId('result').hidden = false
    byId('heading').focus()
    doneTimer = setTimeout(() => show('signin'),120000)
  } catch (e) {
    if (turn === version) {
      tip.textContent = e.message
      password.value = confirm.value = ''
    }
  } finally { if (turn === version) lock(false) }
})
const code = byId('code'), copy = byId('copy')
code.append('JOURNEY-SERVER-1:',document.createElement('wbr'),origin)
copy.disabled = false
copy.addEventListener('click', async () => {
  clearTimeout(copyTimer)
  const info = byId('copy-status')
  try {
    await navigator.clipboard.writeText(code.textContent)
    copy.querySelector('span').textContent = '已复制'
    info.textContent = '已复制，请在客户端粘贴。'
  } catch {
    const range = document.createRange()
    range.selectNodeContents(code)
    const selection = window.getSelection()
    selection.removeAllRanges()
    selection.addRange(range)
    info.textContent = '已选中服务器配置，请手动复制。'
  }
  copyTimer = setTimeout(() => {
    copy.querySelector('span').textContent = '复制配置'
    info.textContent = '配置可分享，不含账号和密码。'
  },4000)
})
byId('reveal').onclick = () => mask(password.type === 'password')
byId('finish').onclick = () => show('signin')
byId('signup').onclick = () => show('signup')
byId('signin').onclick = () => show('signin')
byId('reload').onclick = () => show(mode)
window.addEventListener('pagehide',() => { version++; clearPersonal() })
window.addEventListener('pageshow',event => { if (event.persisted) void show('signin') })
void show('signup')
