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
  let retry = null, file
  $('registration').addEventListener('submit', async event => {
    event.preventDefault()
    const button = event.currentTarget.querySelector('button')
    const { invite, name } = Object.fromEntries(new FormData(event.currentTarget))
    if (retry?.invite !== invite || retry?.name !== name) retry = {invite,name,request:secret()}
    button.disabled = true
    status('正在注册…')
    try {
      const value = await api('register', retry)
      if (file) URL.revokeObjectURL(file)
      file = URL.createObjectURL(new Blob([JSON.stringify(value.key, null, 2)],{type:'application/octet-stream'}))
      $('download').href = file
      $('download').download = '联机-' + value.uid + '.key'
      text('registered','注册成功 · UID ' + value.uid)
      $('download-box').hidden = false
      status('')
    } catch (err) { status(err.message) } finally { button.disabled = false }
  })
} else {
  async function refresh() {
    if (refreshing || !key) return
    refreshing = true
    try {
      const state = await api('state')
      if (!key) return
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
          (operation === 'update/install' && update.phase !== 'ready')
      })
      const invitations = state.invites.map(row => {
        const entry = document.createElement('li'), info = document.createElement('span')
        info.textContent = row.finished ? '已注册 · UID ' + row.uid : '未完成 · ' + new Date(row.expires).toLocaleString('zh-CN')
        entry.append(info)
        if (!row.finished) {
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
      if (state.job?.status === 'failed') status(state.job.message)
      if (state.job?.status === 'done' && $('status').textContent === '正在处理…') status('操作完成')
      if (state.resume) status(state.resume)
    } finally { refreshing = false }
  }
  async function act(endpoint, data = {}) {
    try {status('正在处理…'); const result = await api(endpoint,data);await refresh();return result}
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
    const row = await act('invites/create',{hours:Number(new FormData(event.currentTarget).get('hours'))})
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
