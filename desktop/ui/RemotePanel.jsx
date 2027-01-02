import React, { useCallback, useEffect, useRef, useState } from 'react'
import { ArrowRight, ChevronLeft, ChevronRight, Copy, Globe, RefreshCw, Search, Users } from 'lucide-react'
import { ArtHeading, artwork } from './artwork.jsx'
import './registration.css'

async function invoke(action, args) {
  const result = await window.desktop.act(action, args)
  if (result.error) throw Error(result.error)
  return result.value
}

function Records({ version, onManage, onSummary }) {
  const [records, setRecords] = useState(null)
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState({ query: '', stage: '', page: 1 })
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    setLoading(true)
    setError('')
    invoke('remote-registrations', filter).then(value => {
      if (!active) return
      setRecords(value)
      onSummary({ used: value.registrationUsed, accepting: value.accepting })
    }).catch(e => {
      if (active) setError(e.message)
    }).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [filter, version, onSummary])

  const apply = (stage = filter.stage) => setFilter({ page: 1, stage, query: search.trim() })
  return <section className="card signup-history">
    <div className="card-head">
      <div className="card-icon"><Users size={19} /></div>
      <div><h2>登记记录</h2><p>查看注册进度，点击「管理账号」可在「账号与存档」查找对应 UID。</p></div>
      <button type="button" className="button secondary online-refresh" disabled={loading}
        onClick={() => setFilter({ ...filter })}><RefreshCw size={15} />{loading ? '刷新中…' : '刷新'}</button>
    </div>
    <form className="signup-filter" onSubmit={event => { event.preventDefault(); apply() }}>
      <label className="field">
        <input type="search" aria-label="账号或 UID" placeholder="账号或 UID" maxLength={32} autoComplete="off"
          value={search} onChange={e => setSearch(e.target.value)} />
      </label>
      <label className="field"><select aria-label="登记状态" value={filter.stage} onChange={e => apply(e.target.value)}>
        <option value="">全部状态</option><option>完成</option><option>可继续</option><option>需处理</option>
      </select></label>
      <button className="button secondary" disabled={loading}><Search size={15} />查询</button>
      {(filter.query || search || filter.stage) && <button type="button" className="button secondary" onClick={() => {
        setSearch(''); setFilter({ page: 1, query: '', stage: '' })
      }}>重置</button>}
    </form>
    {error ? <p role="alert">{error}</p> : records && <>
      {records.registrations.length ? <div className="online-table-wrap">
        <table className="online-table" aria-label="登记记录">
          <thead><tr><th>登记昵称</th><th>玩家 UID</th><th>登记时间</th><th>状态</th><th>操作</th></tr></thead>
          <tbody>{records.registrations.map(row => <tr key={row.id}>
            <td dir="auto">{row.name}</td><td>{row.uid}</td>
            <td>{row.created || row.finished ? new Date(row.created || row.finished).toLocaleString('zh-CN', { hour12: false }) : '—'}</td>
            <td data-stage={row.stage}>{row.stage}</td>
            <td>{row.finished ? <button type="button" className="button secondary" disabled={loading}
              onClick={() => onManage(row.uid)}>管理账号<ArrowRight size={14} /></button>
              : row.stage === '可继续' ? '原页面重试' : '请核实身份'}</td>
          </tr>)}</tbody>
        </table>
      </div> : <div className="empty">{filter.query || filter.stage ? '没有匹配的登记记录。' : '当前实例暂无登记记录。'}</div>}
      <div className="actions signup-pager">
        <span>共 {records.total} 条　·　第 {records.page} / {records.pages} 页</span>
        <button type="button" className="button secondary" disabled={loading || records.page <= 1}
          onClick={() => setFilter({ ...filter, page: records.page - 1 })}><ChevronLeft size={15} />上一页</button>
        <button type="button" className="button secondary" disabled={loading || records.page >= records.pages}
          onClick={() => setFilter({ ...filter, page: records.page + 1 })}>下一页<ChevronRight size={15} /></button>
      </div>
      {records.registrations.some(row => row.stage === '需处理') &&
        <p className="signup-help">未完成的注册需先核实 UID 和玩家身份。换发旧 Key 不会找回密码。</p>}
    </>}
  </section>
}

export default function RemotePanel({ instance, listening, onManage }) {
  const [state, setState] = useState(null)
  const [busy, setBusy] = useState(false)
  const [version, refresh] = useState(0)
  const [summary, setSummary] = useState({})
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const address = useRef(null)
  const update = useCallback(value => {
    setState(value)
    setSummary({})
    refresh(n => n + 1)
  }, [])
  useEffect(() => {
    let active = true
    invoke('remote-state').then(value => { if (active) update(value) })
      .catch(e => { if (active) setError(e.message) })
    return () => { active = false }
  }, [instance, update])

  async function toggle(values, close = false) {
    if (busy) return
    setBusy(true)
    setError('')
    setMessage('')
    try {
      if (values) {
        update(await invoke('remote-enable', { ...values, registrationEnabled: true,
          registerPort: Number(values.registerPort), registrationLimit: Number(values.registrationLimit) }))
      } else {
        if (close) {
          await invoke('remote-disable')
          update({...state,enabled:false,registrationEnabled:false})
          setMessage('已关闭注册和登录，账号与存档已保留。')
        } else {
          update(await invoke(window.desktop.linux ? 'remote-disable' : 'remote-pause'))
          setMessage('已暂停注册，已有账号仍可登录。')
        }
      }
    } catch (e) { setError(e.message) }
    finally { setBusy(false) }
  }

  async function copy() {
    try { await navigator.clipboard.writeText(state.registerUrl); setMessage('已复制玩家注册链接。') }
    catch { address.current?.select(); setMessage('请复制选中的玩家注册链接。') }
  }

  const opened = state?.enabled && state.registrationEnabled
  const full = opened && summary.accepting === false && state.registrationEnabled
  const ready = opened && state.registrationEnabled && listening && !full
  const phase = !opened ? (window.desktop.linux || state?.enabled ? '已暂停' : '已关闭') : !state.registrationEnabled ? '已暂停' : full ? '名额已满' : !listening ? '等待开服' : '开放中'
  return <>
    <ArtHeading title="注册管理" description="玩家创建账号和密码，复制服务器配置后在 PC 或安卓登录。" art={artwork.travel} />
    <section className="card signup-entry">
      <div className="card-head">
        <div className="card-icon"><Globe size={19} /></div>
        <div><h2>玩家注册页</h2>
          <p>{opened ? '更改地址或名额前，请先停止注册。' : '暂停注册不影响现有账号登录。'}</p>
        </div>
        {state && <div className="signup-phase"><span className={'inline-dot' + (ready ? ' ok' : '')} />{phase}</div>}
      </div>
      {!instance ? <div className="empty">请先在「运行概览」选择服务端实例。</div> : state && <>
        {!opened ? <form onSubmit={event => {
          event.preventDefault()
          const values = Object.fromEntries(new FormData(event.currentTarget))
          void toggle(values)
        }}>
          <div className="signup-settings">
            <label className="field"><span>注册 HTTPS 根地址</span>
              <input name="registerOrigin" type="url" placeholder="留空仅本机访问" autoComplete="off"
                defaultValue={state.registerOrigin?.startsWith('https://') ? state.registerOrigin : ''} /></label>
            <label className="field"><span>本机监听端口</span>
              <input name="registerPort" type="number" min="1024" max="65535" readOnly={!!window.desktop.linux || !!state.enabled} required defaultValue={state.registerPort ?? 18490} /></label>
            <label className="field"><span>自助注册总名额</span>
              <input name="registrationLimit" type="number" min="1" max="10000" required defaultValue={state.registrationLimit ?? 100} /></label>
          </div>
          <p className="signup-help">仅监听 127.0.0.1，外网访问需将 HTTPS 根地址反向代理到本机端口。名额按此实例累计，包含已预留的 UID。</p>
          <div className="actions">
            <button className="button primary" disabled={busy}>{busy ? '正在开启…' : '开放自助注册'}</button>
            {!window.desktop.linux && state.enabled && <button className="button secondary" type="button" disabled={busy}
              onClick={() => toggle(null,true)}>关闭注册和登录入口</button>}
            <span>已使用 {summary.used ?? '—'} 个名额</span>
          </div>
        </form> : <>
          <div className="signup-link">
            <label className="field"><span>玩家注册链接</span>
              <input ref={address} readOnly value={state.registerUrl} onFocus={e => e.currentTarget.select()} /></label>
            <button className="button primary" type="button" onClick={copy} disabled={busy}><Copy size={15} />复制链接</button>
          </div>
          <p className="signup-help">本机监听 {state.localRegisterUrl}　·　已使用 {summary.used ?? '—'} / {state.registrationLimit} 个名额</p>
          {!state.registerOrigin?.startsWith('https://') && <p className="signup-help">当前链接仅可在本机访问。</p>}
          {!listening && <p className="signup-help">请在「运行概览」启动服务，等待游戏网关就绪后再请玩家注册。</p>}
          {full && <p className="signup-help">名额已满，已有账号仍可登录。</p>}
          <div className="actions"><button className="button secondary" type="button" disabled={busy}
            onClick={() => toggle(null)}>{busy ? '正在处理…' : '暂停注册'}</button></div>
        </>}
      </>}
      {error && <p role="alert">{error}</p>}
      {message && <p role="status">{message}</p>}
    </section>
    {instance && state && <Records version={version} onManage={onManage} onSummary={setSummary} />}
  </>
}
