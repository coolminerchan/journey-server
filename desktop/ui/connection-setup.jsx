import DirectPlayers from './DirectPlayers.jsx'
import React, { useEffect, useState } from 'react'
import { KeyRound, Server, ArrowRight, Download, FolderOpen } from 'lucide-react'

const channels = { 'cn-pc': 'TapTap 国服', 'cn-bilibili-pc': 'B 服' }
export function ClientConnection({ state, busy, act }) {
  const [preview, setPreview] = useState(null)
  async function choose() { const value = await act('connection-key-preview'); if (value) setPreview(value) }
  async function use() { const value = await act('connection-key-use', {}, '联机 Key 已保存，可以进入游戏'); if (value) setPreview(null) }
  const current = state.connection
  return <section className="card connection-card">
    <div className="card-head"><div className="card-icon"><KeyRound size={19} /></div><div><h2>一份 Key，直接出发</h2><p>导入管理员提供的联机 Key，自动配置服务器与玩家账号。</p></div></div>
    {current && <div className="connection-identity"><span className="inline-dot ok" /><strong>{current.serverName}</strong><span>{current.name || '玩家'} · UID {current.uid}</span></div>}
    <div className="actions"><button className="button primary" data-action="connection-key-preview" disabled={Boolean(busy) || state.gameRunning || state.offline?.running} onClick={choose}><KeyRound size={17} />{current ? '更换联机 Key' : '导入联机 Key'}</button></div>
    {preview && <div className="connection-preview"><strong>{preview.serverName}</strong><p>{preview.name || '玩家'} · UID {preview.uid} · {preview.channels.map(value => channels[value] || value).join(' / ')}</p><dl className="connection-addresses"><dt>资源与登录</dt><dd>{preview.api}</dd><dt>游戏调度</dt><dd>{preview.dispatch}</dd><dt>游戏网关</dt><dd>{preview.gateway}</dd></dl><p>确认这是你要连接的服务器后使用。联机 Key 含登录凭据，请单独交给对应玩家。</p><button className="button primary" data-action="connection-key-use" disabled={Boolean(busy)} onClick={use}>使用此联机 Key<ArrowRight size={17} /></button></div>}
  </section>
}

export function ServerConnection({ state, busy, act, uid, setUID, initialQuery }) {
  const [values, setValues] = useState({ name: '', api: '', dispatch: '', gateway: '' })
  const [name, setName] = useState('')
  useEffect(() => { setValues({ name: '', api: '', dispatch: '', gateway: '', ...state.connectionEndpoints }) }, [state.config?.path, JSON.stringify(state.connectionEndpoints)])
  const fields = [['name', '服务器名称', '给朋友的开放空间'], ['api', '资源与登录地址', 'https://资源域名:端口'], ['dispatch', '调度地址', 'https://调度域名:端口'], ['gateway', '游戏网关', '游戏域名:端口']]
  return <section className="card">
    <div className="card-head"><div className="card-icon"><Server size={19} /></div><div><h2>玩家连接码</h2><p>同一连接码可在 PC 和安卓之间切换。两台设备同时游玩需使用不同账号。</p></div></div>
    <DirectPlayers key={state.config?.path+'|'+JSON.stringify(state.connectionEndpoints)} state={state} act={act} busy={busy} uid={uid} setUID={setUID} initialQuery={initialQuery} />
    {state.latestConnectionKey && <div className="key-ready"><div><strong>{state.latestConnectionKey.name || '玩家'} · UID {state.latestConnectionKey.uid}</strong><small title={state.latestConnectionKey.path}>{state.latestConnectionKey.path.split(/[\\/]/).at(-1)}</small></div><button className="button primary" data-action="open-player-keys" disabled={Boolean(busy)} onClick={() => act('open-player-keys')}><FolderOpen size={17} />{window.desktop.linux ? '查看 Key 保存位置' : '打开 Key 目录'}</button></div>}
    <details className="connection-details" open={!state.connectionEndpoints}><summary>服务器连接地址{state.connectionEndpoints ? state.connectionEndpointSource === 'saved' ? ' · 已保存' : ' · 跟随配置' : ' · 待设置'}</summary><div className="form-grid">{fields.map(([key, label, placeholder]) => <label className="field" key={key}><span>{label}</span><input value={values[key]} placeholder={placeholder} onChange={event => setValues({ ...values, [key]: event.target.value })} /></label>)}</div>
    <div className="actions"><button className="button secondary" data-action="connection-endpoints" disabled={Boolean(busy) || !state.config || (window.desktop.linux && state.running)} onClick={() => act('connection-endpoints', values, '服务器连接地址已保存')}>保存连接地址</button>{window.desktop.linux && state.running && <span className="form-note">请先在「运行概览」停服，再修改连接地址。</span>}</div></details>
    {state.connectionEndpointError && <p className="form-note">{state.connectionEndpointError}</p>}
    <div className="actions"><button className="button secondary" data-action="enable-android-channel" disabled={Boolean(busy) || state.running || !state.config?.lolo || !state.publicKey} onClick={() => act('enable-android-channel', {}, result => result.changed ? '已启用安卓渠道，请启动服务后连接' : '安卓签名包和版本映射已核对')}>{state.config?.android ? '核对安卓渠道' : '启用安卓渠道'}</button>
      <span className="form-note">{state.config?.android ? '安卓渠道已配置' : '首次启用前请先停服'}</span></div>
    <details className="connection-details manual-key"><summary>兼容旧客户端 · 导出 PC 或安卓 Key 文件</summary>
    <div className="form-grid"><label className="field"><span>玩家 UID</span><input inputMode="numeric" value={uid} placeholder="导入账号后沿用原 UID" onChange={event => setUID(event.target.value)} /></label><label className="field"><span>玩家名称</span><input value={name} placeholder="新账号的昵称（选填）" onChange={event => setName(event.target.value)} /></label></div>
    <div className="actions"><button className="button primary" data-action="export-connection-key" disabled={Boolean(busy) || !state.config || !uid || !state.publicKey || !state.connectionEndpoints} onClick={() => act('export-connection-key', { uid, name }, value => value && '联机 Key 已保存 · UID ' + value.uid)}><Download size={17} />导出 PC 联机 Key</button>
      <button className="button primary" data-action="export-android-key" disabled={Boolean(busy) || !state.config?.android || !uid || !state.publicKey || !state.connectionEndpoints} onClick={() => act('export-connection-key', { uid, name, platform: 'android' }, value => value && '安卓联机 Key 已保存 · UID ' + value.uid)}><Download size={17} />导出安卓联机 Key</button></div>
    <p className="form-note">已有账号沿用访问码。若提示验证，请选择该玩家原 Key。手机请使用手机可访问的 HTTPS 地址。</p></details>
  </section>
}
