import React from 'react'
import { ArrowDownToLine, RefreshCw, RotateCw } from 'lucide-react'

export default function ClientUpdate({ state, busy, act }) {
  const update = state.clientUpdate || {}, playing = state.gameRunning || state.offline?.running || state.offline?.phase
  const locked = Boolean(busy || playing)
  const labels = { idle: '尚未检查', checking: '正在检查', unavailable: '暂无公开更新', current: '已是最新版本', available: '有新版本', downloading: `正在下载 ${update.progress || 0}%`, verifying: '正在验证', ready: '更新已就绪', restarting: '正在重启', failed: '更新未完成' }
  const size = bytes => bytes >= 1048576 ? (bytes / 1048576).toFixed(1) + ' MB' : Math.ceil(bytes / 1024) + ' KB'
  return <section className="card server-update-card">
    <div className="card-head"><div className="card-icon"><RefreshCw size={19} /></div><div><h2>版本更新</h2><p>当前 {state.version} · {labels[update.phase] || '尚未检查'}{update.availableVersion && update.availableVersion !== state.version ? ' · ' + update.availableVersion : ''}</p></div></div>
    {(update.error || ['available', 'downloading', 'verifying', 'ready'].includes(update.phase)) && <p className="form-note">{update.error || update.hint}</p>}
    {update.downloadBytes > 0 && ['available', 'downloading', 'verifying', 'ready'].includes(update.phase) && <p className="form-note">{update.updateKind === 'delta' ? `仅下载变化文件 · 约 ${size(update.downloadBytes)}（完整包 ${size(update.fullBytes)}）` : `完整更新 · 约 ${size(update.downloadBytes)}`}{update.fallback ? ' · 增量未完成，已切换完整更新' : ''}</p>}
    <div className="actions"><button className="button secondary" data-action="server-update-check" disabled={locked} onClick={() => act('server-update-check')}><RefreshCw size={17} />检查更新</button>
      {update.phase === 'available' && <button className="button primary" data-action="server-update-download" disabled={locked} onClick={() => act('server-update-download')}><ArrowDownToLine size={17} />下载更新</button>}
      {update.phase === 'ready' && <button className="button primary" data-action="server-update-start" disabled={locked} onClick={() => act('server-update-start')}><RotateCw size={17} />更新并重启</button>}</div>
    <label className="consent"><input type="checkbox" checked={state.clientUpdateCheckOnStart !== false} disabled={Boolean(busy)} onChange={event => act('server-update-auto', { enabled: event.target.checked })} />启动时检查新版本</label>
  </section>
}
