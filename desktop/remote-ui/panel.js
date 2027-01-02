// Credentials live only in the current document. The local bootstrap form
// is never mounted on a public origin.
const $ = id => document.getElementById(id)
const local = location.protocol === 'http:' && location.hostname === '127.0.0.1'
const sessionLength = 8 * 60 * 60 * 1000
const account = $('account-login')
const status = $('status')
const passwordBox = $('password-dialog')
const passwordForm = $('change-password')
let key='', preview='', signedIn=false, busy=false, leaving=false
let expires=0, timer, localForm

function revoke() {
  clearTimeout(timer)
  const bearer=key
  key=''
  preview=''
  expires=0
  signedIn=false
  if (!bearer) return
  // The browser may be leaving or restoring this page from its back/forward cache.
  void fetch('/api/admin/logout',{method:'POST',cache:'no-store',credentials:'omit',redirect:'error',
    keepalive:true,headers:{'Content-Type':'application/json',Authorization:'Bearer '+bearer},body:'{}'}).catch(()=>{})
}
function logout() {
  if (leaving) return
  leaving=true
  revoke()
  document.body.replaceChildren()
  location.replace('/')
}
async function request(path,payload) {
  const anonymous = path==='admin/login'
  if (!anonymous && (!key || (expires && Date.now()>=expires))) {
    if (signedIn) logout()
    throw Error('登录已过期，请重新登录。')
  }
  const upload = payload instanceof File
  const headers={'Content-Type':upload?'application/zip':'application/json'}
  if (!anonymous) headers.Authorization='Bearer '+key
  let res
  try {
    res=await fetch('/api/'+path,{method:'POST',cache:'no-store',credentials:'omit',redirect:'error',
      headers,body:upload?payload:JSON.stringify(payload)})
  } catch { throw Error('连接管理端失败，请检查网络后重试。') }
  if (res.status===401 && signedIn) logout()
  let data
  try { data=await res.json() } catch { throw Error('管理端未响应，请检查服务状态和代理配置。') }
  if (!res.ok) throw Error(typeof data?.error==='string' ? data.error : '操作失败')
  return data
}
const invoke=async (name,args={})=>(await request('desktop',{name,args})).value
function download({name,data}) {
  const bytes=Uint8Array.from(atob(data),c=>c.charCodeAt(0))
  const url=URL.createObjectURL(new Blob([bytes],{type:'application/octet-stream'}))
  const a=document.createElement('a')
  a.href=url
  a.download=name
  a.click()
  setTimeout(()=>URL.revokeObjectURL(url),30000)
}
function dialog(title,info,build) {
  return new Promise(resolve=>{
    const box=document.createElement('dialog')
    box.className='journey-pick'
    const h=document.createElement('h2'), p=document.createElement('p')
    h.textContent=title
    p.textContent=info
    box.append(h,p)
    const done=value=>{box.close();box.remove();resolve(value)}
    const button=(text,fn,css='secondary')=>{
      const el=document.createElement('button')
      el.type='button';el.className='button '+css;el.textContent=text
      el.onclick=fn;box.append(el)
    }
    build?.(box,button,done)
    button(build?'取消':'知道了',()=>done(null))
    box.oncancel=e=>{e.preventDefault();done(null)}
    document.body.append(box)
    box.showModal()
  })
}
async function pick(category,directory) {
  const {entries,directory:folder}=await invoke('storage-list',{category})
  const items=entries.filter(x=>x.directory===directory)
  const upload=!directory && ['archives','batch'].includes(category)
  const selected=await dialog('选择服务器文件','服务器目录 '+folder+'。'+(upload?'也可以上传一个 ZIP。':'请先将文件夹放入此目录。'),(box,button,done)=>{
    if(upload) {
      const input=document.createElement('input')
      input.type='file';input.accept='.zip';input.hidden=true
      input.onchange=()=>{if(input.files[0])done(input.files[0])}
      box.append(input)
      button('上传 ZIP 并预览',()=>input.click(),'primary')
    }
    for(const item of items) button(item.name,()=>done(item.name))
  })
  if(selected instanceof File) return (await request('upload/'+category,selected)).entry
  return selected
}
async function act(name, supplied) {
  const args={...supplied}
  try {
    const categories={'import-preview':'archives','audit-migration':'archives','batch-import-preview':'batch','publish':'resources'}
    if(name==='snapshot' && args.mode!=='backup') categories.snapshot='snapshots'
    if(Object.hasOwn(categories,name)) {
      args.entry=await pick(categories[name],name==='publish'||name==='snapshot'||!!args.directory)
      if(!args.entry) return {value:false}
    }
    if(name==='import-apply'||name==='import-world-history') args.previewToken=preview
    let value
    try {value=await invoke(name,args)}
    catch (e) {
      if(name!=='export-connection-key'||!e.message.includes('原有的访问码')) throw e
      const old=await dialog('核对原凭据','选择该玩家原有的 Key 文件。只用来核对该 UID。',(box,button,done)=>{
        const input=document.createElement('input')
        input.type='file';input.accept='.key,.txt'
        input.onchange=()=>done(input.files[0]);box.append(input)
      })
      if(!old) return {value:false}
      if(old.size>65536) throw Error('文件过大。')
      const raw=(await old.text()).trim()
      value=await invoke(name,{...args,credential:raw.startsWith('{')?JSON.parse(raw).player.access_code:raw})
    }
    if (name==='import-preview') preview=value?.previewToken
    if (value?.download) {download(value.download);delete value.download}
    if (value?.notice) await dialog('实例管理',value.notice)
    if (name==='batch-import-open-keys') await dialog('服务器上的 Key 目录',String(value))
    return {value}
  } catch (e) {return {error:e.message || '连接中断，请检查控制台状态。'}}
}
function message(node,text,info=false) {
  node.toggleAttribute('data-info',info)
  node.textContent=text
}
function disable(form,disabled) {
  for (const control of form.elements) control.disabled=disabled
  form.setAttribute('aria-busy',String(disabled))
}
const validPassword = value=>{
  const n=Array.from(value).length
  return n>=12 && n<=128
}
function changePassword() {
  if (!signedIn || passwordBox.open) return
  if (Date.now()>=expires) return logout()
  passwordForm.reset()
  message($('password-status'),'')
  passwordBox.showModal()
  passwordBox.scrollTop=0
}
$('password-cancel').onclick=()=>passwordBox.close()
passwordBox.oncancel=event=>{
  if (passwordForm.getAttribute('aria-busy')==='true') event.preventDefault()
}
passwordBox.onclose=()=>passwordForm.reset()
passwordForm.onsubmit=async event=>{
  event.preventDefault()
  if (!signedIn || !expires || !passwordBox.open || passwordForm.getAttribute('aria-busy')==='true') return
  const output=$('password-status')
  if (!validPassword($('new-password').value)) {
    message(output,'新密码长度应为 12 至 128 个字符。')
    return $('new-password').focus()
  }
  if ($('new-password').value!==$('repeat-password').value) {
    message(output,'两次输入的新密码不一致，请重新确认。')
    return $('repeat-password').select()
  }
  if ($('new-password').value===$('current-password').value) {
    message(output,'新密码不能与当前密码相同。')
    return $('new-password').focus()
  }
  disable(passwordForm,true)
  message(output,'正在修改密码…',true)
  try {
    await request('admin/password',{currentPassword:$('current-password').value,newPassword:$('new-password').value})
    passwordForm.reset()
    revoke()
    message(output,'密码已更新，请重新登录。',true)
    setTimeout(logout,1200)
  } catch(e) {
    if (leaving) return
    disable(passwordForm,false)
    $('current-password').value=''
    message(output,e.message)
    $('current-password').focus()
  }
}
const reveal=account.querySelector('.auth-reveal')
function showPassword(visible) {
  $('admin-password').type=visible?'text':'password'
  reveal.setAttribute('aria-pressed',String(visible))
  reveal.setAttribute('aria-label',visible?'隐藏密码':'显示密码')
}
reveal.onclick=()=>showPassword($('admin-password').type==='password')
function selectForm(byKey) {
  if (busy) return
  account.hidden=byKey
  account.reset()
  showPassword(false)
  message(status,'')
  if (localForm) {
    localForm.reset()
    localForm.hidden=!byKey
    $('switch-login').textContent=byKey?'使用账号密码登录':'使用管理密钥登录'
    $('auth-caption').textContent=byKey?'使用初始化时生成的管理密钥登录。':'使用管理账号和密码登录服务器。'
    $('session-note').textContent=byKey?'刷新页面或退出后需重新登录。':'登录仅在当前页面有效，最长 8 小时。'
  }
  if (matchMedia('(pointer:fine)').matches) $(byKey?'admin-key':'admin-username').focus()
}
async function signIn(event) {
  event.preventDefault()
  const form=event.currentTarget
  const byKey=form===localForm
  if (key || busy || form.hidden || leaving) return
  if (!local && location.protocol!=='https:') return message(status,'请通过 HTTPS 安全地址登录管理端。')
  const username=$('admin-username').value.trim()
  if (!byKey && !/^[A-Za-z0-9_]{3,32}$/.test(username)) {
    message(status,'账号需为 3 至 32 位英文字母、数字或下划线。')
    return $('admin-username').focus()
  }
  if (!byKey && !validPassword($('admin-password').value)) {
    message(status,'密码长度应为 12 至 128 个字符。')
    return $('admin-password').focus()
  }
  busy=true
  disable(form,true)
  $('switch-login').disabled=true
  message(status,'正在核对身份…',true)
  let style
  try {
    if (byKey) {
      key=form.elements.key.value.trim()
      form.reset()
    } else {
      const pending=request('admin/login',{username,password:$('admin-password').value})
      $('admin-password').value=''
      showPassword(false)
      const session=await pending
      if (leaving) return
      if (typeof session?.token!=='string' || !/^[A-Za-z0-9_-]{43}$/.test(session.token) || typeof session.username!=='string')
        throw Error('未能建立管理会话，请稍后重试。')
      key=session.token
      expires=Date.now()+sessionLength
      timer=setTimeout(logout,sessionLength)
      $('password-user').defaultValue=session.username
    }
    await invoke('state')
    style=document.createElement('link')
    style.rel='stylesheet'
    const ready=new Promise((resolve,reject)=>{style.onload=resolve;style.onerror=()=>reject(Error('未加载控制台样式'))})
    style.href='__CONSOLE_STYLE__'
    document.head.append(style)
    await ready
    if (leaving) return
    const desktop={act,linux:true,logout,onChange:()=>()=>{}}
    if (!byKey) desktop.changePassword=changePassword
    signedIn=true
    Object.defineProperty(window,'desktop',{value:Object.freeze(desktop)})
    form.reset()
    $('signin').remove()
    await import('__CONSOLE_MODULE__')
  } catch(e) {
    if (leaving) return
    const mounted=signedIn
    if (expires) revoke()
    else key=''
    if (mounted) {document.body.textContent='控制台加载失败，请重新打开管理页面。';return}
    style?.remove()
    busy=false
    disable(form,false)
    $('switch-login').disabled=false
    message(status,e.message)
    $(byKey?'admin-key':'admin-password').focus()
  }
}
account.onsubmit=signIn
if (local) {
  account.after($('local-login').content)
  localForm=$('login')
  localForm.onsubmit=signIn
  $('switch-login').hidden=false
  $('switch-login').onclick=()=>selectForm(localForm.hidden)
}
$('local-login').remove()
selectForm(local)
document.addEventListener('visibilitychange',()=>{
  if (!document.hidden && expires && Date.now()>=expires) logout()
})
window.addEventListener('pagehide',()=>{
  leaving=true
  passwordForm.reset()
  account.reset()
  localForm?.reset()
  revoke()
  document.body.replaceChildren()
})
window.addEventListener('pageshow',e=>{if(e.persisted)location.reload()})
