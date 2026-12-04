import React, { useEffect, useState } from 'react'
import { CalendarDays, Check, RefreshCw, Save } from 'lucide-react'
import { namedActivityChoices } from './activity-labels.mjs'
import { activityRestriction, toggleActivityChoice, visibleActivityChoices } from './activity-selection.mjs'

export default function Activities({ act, busy, uid, disabled = false }) {
  const [data, setData] = useState(null), [policy, setPolicy] = useState(null), [filter, setFilter] = useState(''), [saved, setSaved] = useState(false)
  const locked = disabled || Boolean(busy)
  useEffect(() => { setData(null); setPolicy(null); setSaved(false) }, [uid])
  async function load() { const next = await act('activity-catalog', { uid }); if (next) { setData(next); setPolicy(next.policy); setSaved(false) } }
  async function save() { const next = await act('activity-apply', { uid, policy, sha256: data.sha256 }, '档期已保存'); if (next) { setData(next); setPolicy(next.policy); setSaved(true) } }
  const update = (key, value) => { setPolicy(old => ({ ...old, [key]: value })); setSaved(false) }
  const choices = visibleActivityChoices(namedActivityChoices(data?.choices), policy)
  const label = row => `${row.name} · ${row.id}${row.supported ? '' : ' · 不可用'}`
  const selection = (key, name, rows, description) => <label className="field activity-select"><span>{name}</span><select disabled={locked} value={policy[key] || 0} onChange={event => update(key, Number(event.target.value))}><option value="0">关闭</option>{rows.map(row => <option disabled={!row.supported} key={row.id} value={row.id}>{label(row)}</option>)}</select><small>{description}</small>{rows.filter(row=>row.id===policy[key]&&!row.supported).map(row=><small key={row.id}>{activityRestriction(row)}</small>)}</label>
  function multi(key, rows) {
    const selected = policy[key] || []
    return <div className="activity-grid">{rows.filter(row => !filter || label(row).toLowerCase().includes(filter.toLowerCase())).map(row => <label key={row.id} className={'activity-option ' + (selected.includes(row.id) ? 'selected' : '')}><input type="checkbox" checked={selected.includes(row.id)} disabled={locked || (!row.supported && !selected.includes(row.id))} onChange={event => update(key, toggleActivityChoice(selected,row,event.target.checked))} /><span><strong>{row.name}</strong><small>{row.opening?.slice(0, 10)} · {row.id}</small>{!row.supported&&<small>{activityRestriction(row)} · 可取消</small>}</span>{selected.includes(row.id) && <Check size={16} />}</label>)}</div>
  }
  return <section className="card activity-manager"><div className="card-head"><div className="card-icon"><CalendarDays size={19} /></div><div><h2>活动与通行证</h2><p>选择当前档期，切换后保留每一期的进度与领奖记录。</p></div></div>
    <div className="actions"><button className="button secondary" disabled={locked} onClick={load}><RefreshCw size={17} />{data ? '刷新档期' : '加载档期'}</button>{saved && <span className="activity-saved"><Check size={16} />已保存</span>}</div>
    {data?.warning && <p className="notice">{data.warning}</p>}
    {policy && <><div className="activity-selects">{selection('scene_activity', '活动任务 · 当前一期', choices.filter(row => row.scene), '选择当前开放的活动任务与入口。')}{selection('battle_pass', '通行证 · 当前一期', choices.filter(row => row.kind === 3), '任务经验只计入当前选中的通行证。')}</div>
      <label className="field activity-select"><span>广场布置 · 全服统一</span><select disabled={locked} value={policy.scene_theme || 0} onChange={event => update('scene_theme',Number(event.target.value))}><option value="0">按游戏原有时间</option>{(data.scene_themes || []).map(row=><option key={row.id} value={row.id}>{row.name} · {row.opening?.slice(0,10) || '常驻'} · {row.id}</option>)}</select><small>更换后重新启动游戏，所有连接这台服务器的玩家使用同一套布置。</small></label>
      <label className="consent"><input type="checkbox" disabled={locked} checked={policy.all_blessing_trees ?? true} onChange={event=>update('all_blessing_trees',event.target.checked)} />开放全部历史祈愿树 · {data.blessing_tree_count || 0} 档，仍按节点消耗月亮</label>
      <label className="consent"><input type="checkbox" disabled={locked} checked={policy.premium_free} onChange={event => update('premium_free', event.target.checked)} />免费开放高级通行证奖励线，仍需升级并领取</label>
      <label className="field"><span>筛选档期</span><input placeholder="输入名称或档期编号" value={filter} onChange={event => setFilter(event.target.value)} /></label>
      <details className="activity-group" open><summary>扭蛋机 · 已选 {policy.turntables?.length || 0}</summary><div className="actions"><button className="button secondary" disabled={locked} onClick={()=>update('turntables',choices.filter(row=>row.kind===6&&row.supported).map(row=>row.id))}>全选扭蛋</button><button className="button" disabled={locked} onClick={()=>update('turntables',[])}>全部关闭</button></div>{multi('turntables', choices.filter(row => row.kind === 6))}</details>
      <details className="activity-group"><summary>签到与其他活动 · 已选 {policy.activities?.length || 0}</summary>{multi('activities', choices.filter(row => !row.scene && ![3, 6].includes(row.kind)))}</details>
      <div className="actions"><button className="button primary" disabled={locked} onClick={save}><Save size={17} />保存档期</button></div><p className="form-note">保存前自动备份配置。单机下次进入生效；广场布置与祈愿树需使用新版启动器重新启动游戏。切换档期不会清除旧期进度。</p>
    </>}
  </section>
}
