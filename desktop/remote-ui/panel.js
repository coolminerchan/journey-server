const $ = id => document.getElementById(id)
const text = (id, value) => { $(id).textContent = value }
let key = '', shown = {}, refreshing = false
const status = value => text('status', value)
const secret = () => btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(32)))).replaceAll('+','-').replaceAll('/','_').replaceAll('=','')
async function api(path, payload = {}) {
  const headers = {'Content-Type':'application/json'}
  if (key) headers.Authorization = 'Bearer ' + key
  const res = await fetch('/api/'+path, {method:'POST',headers,body:JSON.stringify(payload),cache:'no-store',credentials:'omit'})
  const value = await res.json()
  if (!res.ok) throw Error(value.error || '操作未完成')
  return value
}
if (document.body.dataset.role === 'player') {
  const form=$('registration'),slot='journey.pending.v2'
  let retry, file, generation=0,timer,downloaded=false
  $('download').addEventListener('click',()=>{downloaded=true;forget()})
  const clear=()=>{
    generation++;clearTimeout(timer)
    if(file)URL.revokeObjectURL(file)
    file=null;$('download-box').hidden=true
    $('download').removeAttribute('href');$('download').removeAttribute('download');text('registered','')
  }
  function forget(){retry=null;try{sessionStorage.removeItem(slot)}catch{}}
  form.addEventListener('input',()=>{const warn=!!file&&!downloaded;clear();status(warn?'前一份下载已移除，如未保存请用相同邀请和昵称继续。':'')})
  $('clear-download').onclick=()=>{clear();forget();form.reset();status('本页领取信息已清除。')}
  window.addEventListener('pagehide',clear)
  form.addEventListener('submit',async event=>{
    event.preventDefault()
    const button=form.querySelector('button')
    if(button.disabled)return
    clear();const turn=generation
    const invite=form.elements.invite.value.trim(),name=form.elements.name.value.trim().normalize('NFC')
    if(!name||[...name].length>16){status('请填写 1 至 16 个字符的昵称');return}
    button.disabled=true;status('正在登记…')
    try{
      const tag=Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',new TextEncoder().encode(invite+'\\n'+name)))).join('-')
      if(turn!==generation)return
      try{retry=JSON.parse(sessionStorage.getItem(slot))||retry}catch{}
      if(retry?.tag!==tag||retry.until<=Date.now())retry={tag,request:secret(),until:Date.now()+900000}
      try{sessionStorage.setItem(slot,JSON.stringify(retry))}catch{}
      const value=await api('register',{name,invite,request:retry.request})
      if(turn!==generation||form.elements.invite.value.trim()!==invite||form.elements.name.value.trim().normalize('NFC')!==name)return
      downloaded=false;file=URL.createObjectURL(new Blob([JSON.stringify(value.key,null,2)],{type:'application/octet-stream'}))
      $('download').href=file;$('download').download='联机-'+value.uid+'.key'
      text('registered',name+' · UID '+value.uid);text('download','下载 '+value.uid+' 的联机 Key')
      $('download-box').hidden=false
      timer=setTimeout(()=>{clear();forget();form.reset();status('领取页已到期。如未保存，请联系服主核实。')},Math.max(1000,retry.until-Date.now()))
      status('')
    }catch(err){if(turn===generation)status(err.message)}finally{button.disabled=false}
  })
} else {
  let page=1,ticket=0,queryTimer,lastJob='',lastResume=''
  const filter=()=>{page=1;clearTimeout(queryTimer);queryTimer=setTimeout(()=>refresh().catch(e=>status(e.message)),200)}
  $('query').oninput=filter;$('stage').onchange=filter
  for(const id of ['prev','next'])$(id).onclick=()=>{page+=id==='next'?1:-1;refresh().catch(e=>status(e.message))}
  async function refresh() {
    if (refreshing || !key) return
    refreshing = true
    try {
      const identity=key, state=await api('state',{page,query:$('query').value,stage:$('stage').value})
      if(!key||key!==identity)return
      page=state.page
      text('pages',page+' / '+state.pages+' · '+state.total+' 条')
      $('prev').disabled=page<=1;$('next').disabled=page>=state.pages
      const t=state.running&&state.transport, s=state.saveStats
      text('capacity',[t?'连接 '+t.active+' · 保留 '+t.waiting+' / 上限 '+t.capacity+' · 满员拒绝 '+t.rejected:'',s?'停服保存 '+s.saved+' / '+s.total+' · 失败 '+s.failed:'',state.stopFailed?'停服异常，更新已暂停，请在服务端核查。':''].filter(Boolean).join(' · '))
      shown = state
      $('dashboard').hidden = false
      $('login').hidden = true
      $('logout').hidden = false
      text('connection','已连接管理面板')
      text('service-state',state.listening?'运行中':state.running?'启动中':'已停止')
      text('version',state.version)
      text('online',state.players?.available?state.players.count:'—')
      $('registration-url').href = state.inviteUrl
      const update = state.update ?? {}
      text('update-state',update.hint || '使用已签名的正式发行版更新服务端。')
      const running = state.job?.status === 'running'
      document.querySelectorAll('[data-op]').forEach(button => {
        const operation = button.dataset.op
        button.disabled = running ||
          (operation === 'service/start' && state.running) ||
          (['service/stop','service/restart'].includes(operation) && !state.running) ||
          (operation === 'update/download' && update.phase !== 'available') ||
          (operation === 'update/install' && (state.stopFailed||update.phase !== 'ready'))
      })
      const invitations = state.invites.map(row => {
        const entry = document.createElement('li'), info = document.createElement('span')
        info.textContent=row.stage+' · '+(row.uid?row.name+' / '+row.uid:new Date(row.expires).toLocaleString('zh-CN'))
        entry.append(info)
        if (!row.finished && !row.uid) {
          const revoke = document.createElement('button')
          revoke.type = 'button'; revoke.className = 'subtle'; revoke.textContent = '撤销'
          revoke.onclick = () => act('invites/revoke',{id:row.id})
          entry.append(revoke)
        }
        return entry
      })
      $('invitations').replaceChildren(...invitations)
      $('players').replaceChildren(...(state.players?.players ?? []).map(player => {
        const p = document.createElement('p')
        p.textContent = player.name + ' · ' + player.uid + ' · 频道 ' + player.channel_id
        return p
      }))
      if (!state.players?.players?.length) text('players',state.players?.reason || '暂无在线玩家')
      if(state.job?.status==='failed'&&state.job.message!==lastJob)status(state.job.message)
      lastJob=state.job?.message||''
      if (state.job?.status === 'done' && $('status').textContent === '正在处理…') status('操作完成')
      if(state.resume && lastResume!==state.resume)status(state.resume);lastResume=state.resume
    } finally { refreshing = false }
  }
  async function act(endpoint, data = {}) {
    const turn=++ticket
    try {status('正在处理…'); const result = await api(endpoint,data)
      if(!key||turn!==ticket)return
      if(result.ok)status('已完成')
      refresh().catch(()=>status('已提交，状态刷新失败，请稍后查看结果'))
      return result}
    catch(err) {status(err.message)}
  }
  $('login').addEventListener('submit', async event => {
    event.preventDefault()
    key = new FormData(event.currentTarget).get('key').trim()
    try {await refresh();status('');event.target.reset()} catch (err) {key = '';status(err.message)}
  })
  $('logout').onclick = () => {key='';shown={};$('dashboard').hidden=true;$('logout').hidden=true;$('login').hidden=false;$('invite-value').value='';$('new-invite').hidden=true;text('connection','管理面板已断开');status('')}
  $('create-invite').onsubmit = async event => {
    event.preventDefault()
    const form=event.currentTarget,btn=form.querySelector('button')
    if(btn.disabled)return
    btn.disabled=true
    const row=await act('invites/create',{hours:Number(new FormData(form).get('hours'))})
    btn.disabled=false
    if (row) {$('invite-value').value=row.code;$('new-invite').hidden=false;status('邀请码已生成')}
  }
  $('copy-invite').onclick = async () => {
    const value = $('invite-value')
    try {await navigator.clipboard.writeText(shown.inviteUrl + '\n邀请码 ' + value.value);status('已复制')}
    catch {value.select();status('请复制选中的邀请码')}
  }
  for (const button of document.querySelectorAll('[data-op]')) button.onclick = async () => {
    const operation = button.dataset.op
    const version = shown.update?.availableVersion
    const confirmMessage = {'service/stop':'停止会断开所有在线玩家。继续停止？','service/restart':'重启会短暂断开玩家。继续重启？',
      'update/install':'安装 ' + version + ' 会短暂停服，然后恢复原实例。确定开始？'}
    if (confirmMessage[operation] && !window.confirm(confirmMessage[operation])) return
    await act(operation, operation === 'update/install' ? {version} : {})
  }
  setInterval(() => {if (!document.hidden && key) refresh().catch(() => status('管理连接暂时中断，正在重试…'))},3000)
}
