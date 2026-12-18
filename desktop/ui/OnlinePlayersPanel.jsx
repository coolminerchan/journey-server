import React, { useCallback, useEffect, useRef, useState } from 'react'
import { CircleHelp, RefreshCw, Users } from 'lucide-react'
import { sceneNames } from './online-scene-names.mjs'

export default function OnlinePlayersPanel({ running, instance }) {
  const [result, setResult] = useState(null)
  const [loading, setLoading] = useState(false)
  const generation = useRef(0)
  const inFlight = useRef(false)
  const refresh = useCallback(async () => {
    if (inFlight.current || !running) return
    const token = generation.current
    inFlight.current = true
    setLoading(true)
    try {
      const response = await window.desktop.act('server-online-players')
      if (generation.current !== token) return
      setResult(response.error ? { available: false, reason: response.error } : response.value)
    } catch {
      if (generation.current === token) setResult({ available: false, reason: '暂时无法读取在线玩家，请稍后刷新。' })
    } finally {
      if (generation.current === token) { inFlight.current = false; setLoading(false) }
    }
  }, [running, instance])

  useEffect(() => {
    generation.current++
    inFlight.current = false
    setResult(null)
    setLoading(false)
    if (running) void refresh()
    const timer = setInterval(() => { if (!document.hidden) void refresh() }, 3000)
    return () => { generation.current++; inFlight.current = false; clearInterval(timer) }
  }, [refresh, running])

  const current = running ? result : { available: false, status: 'stopped', reason: '服务已停止，启动服务后可查看在线玩家。' }
  return <section className="card online-players" aria-label="在线玩家">
    <div className="card-head"><div className="card-icon"><Users size={19} /></div><div>
      <h2>在线玩家</h2><p>查看当前游戏会话，每 3 秒自动刷新。</p>
    </div><button className="button secondary online-refresh" disabled={!running || loading} onClick={refresh} type="button">
      <RefreshCw size={16} />{loading ? '刷新中…' : '刷新'}</button></div>
    <div className="online-summary"><div><span>在线人数</span><strong data-testid="online-count">{current?.available ? current.count : '—'}</strong></div>
      <div><span>最近更新</span><strong>{current?.available ? new Date(current.sampled_at_ms).toLocaleTimeString('zh-CN', { hour12: false }) : '等待会话'}</strong></div></div>
    {current?.available ? current.count === 0 ? <div className="empty">服务运行中，当前没有在线玩家。</div> : <div className="online-table-wrap"><table className="online-table">
      <thead><tr><th>玩家 UID</th><th>昵称</th><th>平台</th><th>当前地图</th><th>频道</th></tr></thead>
      <tbody>{current.players.map(player => <tr key={player.local_user_id}>
        <td>{player.uid || '未映射'}</td><td>{player.name || '未设置昵称'}</td><td>{player.platform || '—'}</td>
        <td>{player.scene_id ? `${sceneNames[player.scene_id] || '地图'} · ${player.scene_id}` : '正在进入场景'}</td>
        <td>{player.channel_id || '—'}</td></tr>)}</tbody></table></div>
      : <div className="empty" role="status"><CircleHelp size={17} /><span>{current?.reason || '正在读取在线会话…'}</span></div>}
    <p className="online-help">平台来自本次登录时游戏报告的系统信息，仅供参考。重连期间在线人数可能稍有延迟。</p>
  </section>
}
