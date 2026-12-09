import React, { useEffect, useState } from 'react'

export default function RemotePanel({ instance }) {
  const [state, setState] = useState({})
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [status, setStatus] = useState('')
  async function invoke(action, args) {
    const result = await window.desktop.act(action, args)
    if (result.error) throw Error(result.error)
    return result.value
  }
  useEffect(() => {
    let active = true
    invoke('remote-state').then(value => { if (active) setState(value) })
      .catch(err => { if (active) setStatus(err.message) })
    return () => { active = false }
  }, [instance])
  async function act(action, args) {
    setBusy(true)
    setStatus('')
    try {
      const result = await invoke(action, args)
      if (action === 'remote-rotate-key') {
        setKey(result.key)
        setState(await invoke('remote-state'))
        setStatus('已生成管理密钥。请现在保存，重新生成会使此前的密钥失效。')
      } else {
        setKey('')
        setState(await invoke('remote-state'))
      }
    } catch (err) { setStatus(err.message) }
    finally { setBusy(false) }
  }
  return <section className="card">
    <div className="card-head"><div><h2>远程管理与在线注册</h2>
      <p>两个入口独立映射。玩家只能打开注册页，管理入口用于邀请码、在线玩家、启停和签名更新。</p></div></div>
    {!state.enabled ? <form key={instance} onSubmit={event => {
      event.preventDefault()
      const values = Object.fromEntries(new FormData(event.currentTarget))
      void act('remote-enable', { ...values, registerPort: Number(values.registerPort), adminPort: Number(values.adminPort) })
    }}>
      <div className="fields">
        <label className="field"><span>注册监听端口</span><input name="registerPort" type="number" min="1024" max="65535" required defaultValue={state.registerPort || 18490} /></label>
        <label className="field"><span>注册 HTTPS 地址</span><input name="registerOrigin" type="url" placeholder="未填则仅本机测试" defaultValue={state.registerOrigin?.startsWith('https://') ? state.registerOrigin : ''} /></label>
        <label className="field"><span>管理监听端口</span><input name="adminPort" type="number" min="1024" max="65535" required defaultValue={state.adminPort || 18491} /></label>
        <label className="field"><span>管理 HTTPS 地址</span><input name="adminOrigin" type="url" placeholder="未填则从本机浏览器访问" defaultValue={state.adminOrigin?.startsWith('https://') ? state.adminOrigin : ''} /></label>
      </div>
      <p>两个监听默认绑定 127.0.0.1。公网可为注册端口配置 HTTPS 隧道。管理端口建议只经私有网络或带身份验证的隧道访问。</p>
      <button className="button primary" disabled={busy || !instance}>启用远程入口</button>
    </form> : <>
      <div className="fields">
        <label className="field"><span>玩家注册地址</span><input readOnly value={state.registerUrl} onFocus={e => e.target.select()} /></label>
        <label className="field"><span>管理访问地址</span><input readOnly value={state.adminUrl} onFocus={e => e.target.select()} /></label>
      </div>
      <p>本机监听 {state.localRegisterUrl}（注册） · {state.localAdminUrl}（管理）</p>
      <div className="actions">
        <button className="button primary" disabled={busy} onClick={() => { if (!state.hasAdminKey || window.confirm('旧管理密钥会立即失效。继续生成？')) void act('remote-rotate-key') }}>{state.hasAdminKey ? '重新生成管理密钥' : '生成管理密钥'}</button>
        <button className="button secondary" disabled={busy} onClick={() => void act('remote-disable')}>关闭远程入口</button>
      </div>
      {key && <label className="field"><span>本次生成的管理密钥</span><input readOnly value={key} onFocus={e => e.target.select()} /></label>}
    </>}
    {status && <p role="status">{status}</p>}
  </section>
}
