import React, { useCallback, useEffect, useId, useRef, useState } from 'react'
import {
  Activity, Archive, ArrowUpRight, ChevronRight, Clock3, Cpu, Database, HardDrive,
  Info, KeyRound, Layers, LogOut, Menu, Monitor, Play, RefreshCw, RotateCw, Server, ShieldCheck,
  Square, Terminal, TriangleAlert, Users, X
} from 'lucide-react'
import { artwork, portraits } from './artwork.jsx'

const navGroups = [
  ['服务器', ['overview', 'online']],
  ['玩家管理', ['remote', 'storage']],
  ['内容运营', ['mail', 'events', 'activities']],
  ['系统维护', ['releases', 'updates']]
]
const time = t => new Date(t).toLocaleTimeString('zh-CN', { hour12: false })
const gb = value => Number.isFinite(value) ? (value / 2 ** 30).toFixed(1) : '—'
function elapsed(seconds) {
  if (!Number.isFinite(seconds) || seconds < 0) return '—'
  const days = Math.floor(seconds / 86400)
  const clock = [seconds / 3600 % 24, seconds / 60 % 60, seconds % 60]
    .map(n => String(Math.floor(n)).padStart(2, '0')).join(':')
  return days ? days + ' 天 ' + clock : clock
}

export function useHostMetrics(instance, running) {
  const [history, setHistory] = useState([])
  const [error, setError] = useState('')
  const inFlight = useRef()
  const sample = useCallback(() => {
    if (inFlight.current) return inFlight.current
    const task = Promise.resolve().then(() => window.desktop.act('host-metrics'))
      .then(({ value, error }) => {
        if (task !== inFlight.current) return
        if (error || !value) throw Error(error || '无法读取主机状态')
        const now = Date.now()
        const sample = { ...value, time: now }
        // Keep only real samples, breaking the timeline after a suspended tab.
        setHistory(prev => [...prev.filter(x => now - x.time < 120000).slice(-40), sample])
        setError('')
      })
      .catch(e => { if (task === inFlight.current) setError(e.message) })
      .finally(() => { if (task === inFlight.current) inFlight.current = null })
    inFlight.current = task
    return task
  }, [])
  useEffect(() => {
    setHistory([])
    setError('')
    const tick = () => { if (!document.hidden) void sample() }
    tick()
    const timer = setInterval(tick, 3000)
    document.addEventListener('visibilitychange', tick)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', tick)
      inFlight.current = null
    }
  }, [instance, sample])
  useEffect(() => { void sample() }, [running, sample])
  return { history, sample, error, current: history.at(-1) }
}

function Status({ state }) {
  const ready = state.listening
  return <span className={'srv-status ' + (ready ? 'ready' : state.running ? 'pending' : '')}>
    <i />{ready ? '运行中' : state.running ? '启动中' : '已停止'}
  </span>
}

export function ConsoleShell({ state, linux, metrics, refresh, tabs, tab, navigate, setToast, children }) {
  const [menu, setMenu] = useState(false)
  const [refreshing, setRefreshing] = useState(false)
  const toggle = useRef()
  const platform = linux ? 'Linux' : 'Windows'
  const title = tabs.find(row => row[0] === tab)?.[1]
  useEffect(() => {
    setMenu(false)
    window.scrollTo(0, 0)
  }, [tab])
  useEffect(() => {
    if (!menu) return
    const close = e => { if (e.key === 'Escape') { setMenu(false); toggle.current?.focus() } }
    window.addEventListener('keydown', close)
    return () => window.removeEventListener('keydown', close)
  }, [menu])
  async function reload() {
    setRefreshing(true)
    try { await Promise.all([refresh(), metrics.sample()]) }
    catch { setToast({ error: true, message: '暂时无法刷新服务器状态。' }) }
    finally { setRefreshing(false) }
  }
  return <div className={'desktop role-server srv-console' + (menu ? ' menu-visible' : '')}>
    {menu && <button aria-label="关闭导航" className="srv-backdrop" onClick={() => setMenu(false)} />}
    <aside id="console-nav">
      <div className="brand">
        <div className="brand-icon"><img src={portraits[4]} alt="" /></div>
        <div><b>喵喵旅程</b><span>JOURNEY SERVER</span></div>
        <button type="button" className="srv-icon srv-menu" aria-label="收起导航" onClick={() => setMenu(false)}><X size={18} /></button>
      </div>
      <nav aria-label="服务端管理">
        {navGroups.map(([group, keys]) => <div className="srv-group" key={group}>
          <div className="srv-label">{group}</div>
          {keys.map(key => {
            const [, label, Icon] = tabs.find(row => row[0] === key)
            return <button type="button" key={key} onClick={() => { setMenu(false); navigate(key) }}
              aria-current={tab === key ? 'page' : undefined}>
              <Icon size={17} /><span>{label}</span>
              {key === 'online' && Number.isFinite(metrics.current?.online) &&
                <small className="srv-count">{metrics.current.online}</small>}
            </button>
          })}
        </div>)}
      </nav>
      <div className="srv-version">
        <div><span>{platform} 服务端</span><b>{state.version || '—'}{state.releaseChannel === 'test' && ' · 测试版'}</b></div>
        <button className="srv-icon" type="button" aria-label="致谢" title="致谢" onClick={() =>
          setToast({ message: '感谢 YCLiuge（OF_SF、OF_Contracts）、Lolo、of-ps 和 miaomiao-launcher 的作者与测试者。许可见随包说明。' })}><Info size={16} /></button>
      </div>
    </aside>
    <main>
      <header className="srv-bar">
        <button ref={toggle} className="srv-icon srv-menu" aria-expanded={menu} aria-controls="console-nav"
          type="button" aria-label="展开导航" onClick={() => setMenu(true)}><Menu size={20} /></button>
        <div className="breadcrumb"><span>服务端管理</span><ChevronRight size={14} /><strong>{title}</strong></div>
        <div className="srv-platform"><Monitor size={15} />{platform}</div>
        <Status state={state} />
        <button type="button" className="srv-icon" disabled={refreshing} onClick={reload} aria-label="刷新服务器状态" title="刷新服务器状态">
          <RefreshCw size={16} className={refreshing ? 'srv-spin' : ''} />
        </button>
        {linux && window.desktop.changePassword && <button type="button" aria-label="修改密码" title="修改密码" className="srv-logout" onClick={() => window.desktop.changePassword()}>
          <KeyRound size={16} /><span>修改密码</span>
        </button>}
        {linux && <button type="button" aria-label="退出管理" title="退出管理" className="srv-logout" onClick={() => window.desktop.logout()}>
          <LogOut size={16} /><span>退出管理</span>
        </button>}
      </header>
      <div className="content">{children}</div>
    </main>
  </div>
}

function Sparkline({ history, read, format, label, focus }) {
  const id = useId().replace(/[^a-z0-9]/gi, '')
  const last = history.at(-1)?.time
  const start = Math.min(history[0]?.time, last - 1)
  const points = history.map(s => ({ time: s.time, value: read(s) })).filter(p => Number.isFinite(p.value))
  if (!points.length) return <div className="srv-plot no-data" aria-label={label + '暂时无数据'} />
  const segments = []
  for (const p of points) {
    let line = segments.at(-1)
    if (!line || p.time - line.at(-1).time > 8000) { line = []; segments.push(line) }
    line.push({ ...p, x: 3 + (p.time - start) / (last - start) * 234, y: 40 - Math.min(100, Math.max(0, p.value)) * .36 })
  }
  const tip = segments.flat().find(p => p.time === focus) || segments.at(-1).at(-1)
  return <svg className="srv-plot" viewBox="0 0 240 44" preserveAspectRatio="none" role="img" aria-label={label + '趋势'}>
    <defs><linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
      <stop offset="0%" stopColor="currentColor" stopOpacity=".27" /><stop offset="100%" stopColor="currentColor" stopOpacity=".02" />
    </linearGradient></defs>
    {Number.isFinite(focus) && <line x1={tip.x} x2={tip.x} y1="0" y2="44"
      stroke="currentColor" strokeWidth=".6" strokeDasharray="1 1" />}
    {segments.map(line => {
      const path = line.map(({ x, y }, i) => (i ? 'L' : 'M') + x + ' ' + y).join(' ')
      return <g key={line[0].time}>
        <path d={path + ' L' + line.at(-1).x + ' 44 L' + line[0].x + ' 44Z'} fill={'url(#' + id + ')'} />
        <path d={path} stroke="currentColor" strokeWidth="1.7" strokeLinejoin="round" vectorEffect="non-scaling-stroke" fill="none" />
        {line.map(p => <circle key={p.time} cx={p.x} cy={p.y} r={p === tip ? 2.7 : 1.25} fill="currentColor">
          <title>{time(p.time) + ' · ' + format(p.value)}</title></circle>)}
      </g>
    })}
  </svg>
}

const percent = value => Number.isFinite(value) ? value.toFixed(1) + '%' : '—'
const ratio = (a, b) => Number.isFinite(a) && Number.isFinite(b) && b > 0 ? a / b * 100 : null
const cpu = s => s.cpu
const memory = s => ratio(s.memoryUsed, s.memoryTotal)
const disk = s => Number.isFinite(s.diskFree) ? ratio(s.diskTotal - s.diskFree, s.diskTotal) : null
const sessions = s => Number.isFinite(s.active) && Number.isFinite(s.waiting) ? ratio(s.active + s.waiting, s.capacity) : null

function Metric({ icon: Icon, name, value, detail, history, read, color }) {
  const dialog = useRef()
  const [focus, setFocus] = useState(null)
  const [open, setOpen] = useState(false)
  const points = history.filter(s => Number.isFinite(read(s)))
  const selected = points.find(s => s.time === focus) || points.at(-1)
  const values = points.map(read)
  function inspect(event) {
    if (!selected) return
    const box = event.currentTarget.getBoundingClientRect()
    const target = history[0].time + (history.at(-1).time - history[0].time) * (event.clientX - box.left) / box.width
    const nearest = points.reduce((a, b) => Math.abs(b.time - target) < Math.abs(a.time - target) ? b : a)
    setFocus(nearest.time)
  }
  return <div className={color}>
    <button type="button" className="srv-metric" aria-haspopup="dialog" aria-label={'查看' + name + '趋势'}
      onClick={() => { setOpen(true); dialog.current.showModal() }}>
      <span className="srv-metric-name"><Icon size={16} />{name}<ArrowUpRight size={14} /></span>
      <strong>{value}</strong>
      <small>{detail}</small>
      <Sparkline history={history} label={name} read={read} format={percent} />
    </button>
    <dialog ref={dialog} className="srv-history" aria-label={name + '趋势'} onClose={() => { setFocus(null); setOpen(false) }}>
      <div className="srv-subhead"><Icon size={18} /><h2>{name}</h2>
        <button type="button" className="srv-icon" aria-label="关闭趋势" onClick={() => dialog.current.close()}><X size={18} /></button>
      </div>
      {open && (selected ? <>
        <div className="srv-summary">
          <div><span>{time(selected.time)}</span><b>{percent(read(selected))}</b></div>
          <div><span>平均值</span><b>{percent(values.reduce((a, b) => a + b, 0) / values.length)}</b></div>
          <div><span>峰值</span><b>{percent(Math.max(...values))}</b></div>
        </div>
        <div className="srv-inspect" onPointerMove={inspect} onPointerDown={inspect}>
          <span>100%</span><span>50%</span><span>0%</span>
          <Sparkline history={history} label={name} read={read} format={percent} focus={selected.time} />
        </div>
        <div className="srv-axis"><time>{time(history[0].time)}</time><time>{time(history.at(-1).time)}</time></div>
        <input aria-label="选择采样时间" type="range" min="0" max={points.length - 1}
          value={points.indexOf(selected)} onChange={e => setFocus(points[e.target.value].time)} />
        <div className="srv-axis"><span>最近 2 分钟 · {points.length} 个采样点</span>
          <button className="srv-text" type="button" onClick={() => setFocus(null)}>回到最新</button>
        </div>
      </> : <p>等待主机采样…</p>)}
    </dialog>
  </div>
}

function Events({ rows }) {
  const [alerts, setAlerts] = useState(false)
  const [expanded, setExpanded] = useState(false)
  const events = [...(rows || [])].filter(row => !alerts || ['warn', 'error'].includes(row.level))
    .sort((a, b) => b.time - a.time)
  return <section className="srv-events" aria-label="运行事件">
    <div className="srv-subhead"><Terminal size={17} /><h2>运行事件</h2>
      <div className="srv-filter">{['全部', '异常'].map((name, i) => <button type="button" key={name}
        aria-pressed={alerts === Boolean(i)} onClick={() => { setAlerts(Boolean(i)); setExpanded(false) }}>{name}</button>)}</div>
    </div>
    <div className={'srv-entries' + (expanded ? ' expanded' : '')}>
      {!events.length && <p>{alerts ? '当前没有异常事件' : '暂无运行事件'}</p>}
      {(expanded ? events : events.slice(0, 5)).map(({ time: t, level, message }, i) =>
        <div className="srv-entry" key={t + '-' + i}>
          <time title={new Date(t).toLocaleString('zh-CN')}>{time(t)}</time>
          <b data-level={level}>{level === 'error' ? '错误' : level === 'warn' ? '警告' : '信息'}</b>
          <span>{message}</span>
        </div>)}
    </div>
    {events.length > 5 && <button type="button" className="srv-text" onClick={() => setExpanded(!expanded)}>
      {expanded ? '收起' : '查看全部 ' + events.length + ' 条事件'}</button>}
  </section>
}

function Controls({ state, busy, act }) {
  const dialog = useRef()
  const [request, setRequest] = useState(null)
  const command = { start: '启动服务', stop: '停止服务', restart: '重启服务', doctor: '检查配置' }
  const progress = { start: '正在启动', stop: '正在停服', restart: '正在重启', doctor: '正在检查' }
  const done = { start: '已启动服务', stop: '已停止服务', restart: '已重启服务', doctor: '部署检查通过' }
  const control = (op, Icon, disabled) => <button type="button" data-action={op}
    className={'button srv-' + op} disabled={Boolean(busy) || disabled} onClick={() => {
      if (op === 'stop' || op === 'restart') {
        setRequest(op)
        dialog.current.showModal()
      } else void act(op, {}, done[op])
    }}><Icon size={15} />{busy === op ? progress[op] : command[op]}</button>
  return <div className="srv-controls">
    {!state.running && control('start', Play, !state.config)}
    {state.running && control('restart', RotateCw, !state.listening)}
    {state.running && control('stop', Square, false)}
    {control('doctor', ShieldCheck, !state.config || !state.publicKey)}
    <dialog ref={dialog} aria-labelledby="confirm-heading" onClose={() => setRequest(null)}>
      <h2 id="confirm-heading">{command[request]}？</h2>
      <p>{request === 'restart' ? '所有玩家将暂时断开，服务恢复后可以重新连接。' : '所有玩家将断开，服务会保存当前存档并停止运行。'}</p>
      <div className="actions"><button type="button" className="button" onClick={() => dialog.current.close()}>取消</button>
        <button type="button" className="button primary" disabled={Boolean(busy) || !state.running}
          onClick={() => { dialog.current.close(); void act(request, {}, done[request]) }}>确认{command[request]}</button>
      </div>
    </dialog>
  </div>
}

export function ServerOverview({ state, metrics, busy, act, navigate }) {
  const { current: m = {}, history, error } = metrics
  const name = state.connectionEndpoints?.name || state.config?.name || '喵喵旅程'
  const available = state.running && Number.isFinite(m.online)
  const capacity = m.capacity ?? state.health?.transport?.capacity
  return <div className="srv-overview">
    <div className="srv-instance">
      <img src={artwork.morning.image} alt="" />
      <div className="srv-identity">
        <h1>{name}</h1>
        <div className="srv-elapsed"><Clock3 size={15} />本次运行 <strong>{state.running ? elapsed(m.uptime) : '—'}</strong>
          <span>{state.config ? state.config.tls ? 'HTTPS' : 'HTTP' : '待配置'}</span></div>
      </div>
      <Controls state={state} act={act} busy={busy} />
    </div>
    <div className="srv-subhead"><Activity size={17} /><h2>主机监控</h2>
      <span className="srv-sample">{error ? '采样暂时中断' : m.time ? time(m.time) + ' · 每 3 秒采样' : '正在采集…'}</span>
    </div>
    {error && <div className="notice error" role="alert"><TriangleAlert size={17} />{error}</div>}
    <div className="srv-metrics">
      <Metric icon={Cpu} name="CPU 使用率" value={percent(m.cpu)} color="srv-lilac"
        detail="主机全部核心" history={history} read={cpu} />
      <Metric icon={Database} name="内存使用率" value={percent(memory(m))} color="srv-mint"
        detail={gb(m.memoryUsed) + ' / ' + gb(m.memoryTotal) + ' GiB'} history={history} read={memory} />
      <Metric icon={HardDrive} name="磁盘使用率" value={percent(disk(m))} color="srv-sky"
        detail={'可用 ' + gb(m.diskFree) + ' GiB'} history={history} read={disk} />
      <Metric icon={Server} name="会话占用" value={percent(sessions(m))} color="srv-amber"
        detail={'连接 ' + (m.active ?? '—') + ' · 重连保留 ' + (m.waiting ?? '—')} history={history} read={sessions} />
    </div>
    <div className="srv-mid">
      <Events rows={m.events} />
      <section className="srv-players">
        <div className="srv-subhead"><Users size={17} /><h2>在线玩家</h2>
          <button type="button" className="srv-text" onClick={() => navigate('online')}>查看名单<ArrowUpRight size={14} /></button></div>
        <div className="srv-player-count"><strong>{available ? m.online : state.running ? '—' : 0}</strong>
          <span>会话上限 {capacity || '—'}</span></div>
        <div className="srv-links">
          {[['remote', ShieldCheck, '注册管理'], ['storage', Archive, '账号与存档'], ['releases', Layers, '资源发布']]
            .map(([page, Icon, label]) => <button type="button" key={page} onClick={() => navigate(page)}>
              <Icon size={15} />{label}<ChevronRight size={14} />
            </button>)}
        </div>
      </section>
    </div>
  </div>
}
