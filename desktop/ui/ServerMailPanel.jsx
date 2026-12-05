import GameplayTools, { WardrobeBulkGrant } from './GameplayTools.jsx'
import React, { useCallback, useEffect, useState } from 'react'
import { Mail, RefreshCw, Send, Eye, Plus, X } from 'lucide-react'

const defaults = [{ id:108,name:'菱石' },{ id:102,name:'星石' },{ id:126,name:'扭蛋币' },{ id:109,name:'喵币' },{ id:119,name:'ROTA点数（积分商店用）' },{ id:104,name:'招募券（104）' },{ id:110,name:'招募券（110）' },{ id:114,name:'玩偶服兑换券' },{ id:134,name:'周年币' },{ id:6044,name:'抽奖券' },{ id:101,name:'金币' }]
const time = value => new Date(value).toLocaleString('zh-CN',{ hour12:false })
export default function ServerMailPanel({ running, instance }) {
  const [sender,setSender] = useState('服主'), [title,setTitle] = useState(''), [content,setContent] = useState('')
  const [days,setDays] = useState(30), [awards,setAwards] = useState([{ item_id:108,num:10000 }])
  const [state,setState] = useState(null), [preview,setPreview] = useState(null), [receipt,setReceipt] = useState(null)
  const [busy,setBusy] = useState(false), [error,setError] = useState('')
  const [discardMessage,setDiscardMessage] = useState('')
  const invoke = async (name,args) => { const response = await window.desktop.act(name,args); if (response.error) throw new Error(response.error); return response.value }
  const refresh = useCallback(async (page = 0) => {
    if (!running) return
    setBusy(true); setError('')
    try { setState(await invoke('server-mail-state', { page })) } catch(e) { setState(null); setError(e.message) } finally { setBusy(false) }
  },[running,instance])
  useEffect(() => { setPreview(null);setReceipt(null);setState(null);void refresh() },[refresh])
  const change = (fn,value) => { fn(value);setPreview(null);setReceipt(null) }
  const [scope,setScope] = useState('all'), [uid,setUID] = useState('')
  const [preset,setPreset] = useState(false), [amount,setAmount] = useState(9999)
  const currencies = state?.resources || defaults
  const materials = state?.upgrade_materials || []
  const resources = [...currencies, ...materials.filter(m => !currencies.some(c => c.id === m.id))]
  const attachments = preset ? materials.map(m => ({item_id:m.id,num:amount})) : awards
  const attachmentsFull = awards.length >= Math.min(7, resources.length)
  const resourceName = id => resources.find(row => row.id === id)?.name || `资源 ${id}`
  const summary = rows => rows?.length ? rows.map(row => `${resourceName(row.item_id)} × ${row.num.toLocaleString('zh-CN')}`).join('、') : '无附件'
  const doPreview = async () => {
    setBusy(true);setError('');setReceipt(null);setPreview(null);setDiscardMessage('')
    try {
      if (scope === 'one' && (!/^\d+$/.test(uid) || Number(uid) < 1 || Number(uid) > 0xffffffff)) throw new Error('请填写有效的玩家 UID')
      setPreview(await invoke('server-mail-preview',{sender,title,content,days,awards:attachments,...(scope === 'one' ? {recipient_uid:Number(uid)} : {})}))
      setState(await invoke('server-mail-state', { page:0 }))
    } catch(e) { setError(e.message) } finally { setBusy(false) }
  }
  const send = async () => {
    if (!preview || busy) return
    setBusy(true);setError('');setDiscardMessage('')
    try { const result = await invoke('server-mail-send',{ id:preview.id });setReceipt(result);setPreview(null);setState(await invoke('server-mail-state', { page: state?.pending_page || 0 })) }
    catch(e) { setError(e.message) } finally { setBusy(false) }
  }
  const discard = async id => {
    if (busy) return
    setBusy(true);setError('');setDiscardMessage('')
    setPreview(current => current?.id === id ? null : current)
    try {
      const result = await invoke('server-mail-discard', { id })
      setState(current => current && {...current, pending:current.pending.filter(row => row.id !== id)})
      setDiscardMessage(result.delivered ? '该批次已投递，发送记录已保留。' : '预览已删除。')
      setState(await invoke('server-mail-state', { page:state?.pending_page || 0 }))
    } catch(e) { setError(e.message) } finally { setBusy(false) }
  }
  return <div className="server-mail-page">
    <WardrobeBulkGrant key={String(instance)+'/'+running} running={running} />
    <section className="card" aria-label="全服邮件">
      <div className="card-head"><div className="card-icon"><Mail size={19}/></div><div><h2>全服邮件</h2><p>给当前已建立角色的账号发信，包含在线和离线玩家。</p></div>
        <button className="button secondary online-refresh" type="button" onClick={() => refresh(state?.pending_page || 0)} disabled={!running || busy}><RefreshCw size={16}/>刷新</button></div>
      {!running && <div className="empty">启动服务后可预览收件账号并发送邮件。</div>}
      {state?.target && <p className="mail-target">当前实例：{state.target}</p>}
      <div className="mail-fields"><label>收件人<select aria-label="收件人" value={scope} disabled={busy} onChange={e => change(setScope,e.target.value)}><option value="all">全服玩家</option><option value="one">指定玩家 UID</option></select></label>
        {scope === 'one' && <label>玩家 UID<input value={uid} inputMode="numeric" disabled={busy} onChange={e => change(setUID,e.target.value.trim())}/></label>}</div>
      <div className="mail-fields"><label>发件人<input aria-label="发件人" maxLength={40} value={sender} disabled={busy} onChange={e => change(setSender,e.target.value)}/></label>
        <label>邮件有效期（天）<input aria-label="有效天数" type="number" min="1" max="90" value={days} disabled={busy} onChange={e => change(setDays,Number(e.target.value))}/></label></div>
      <label className="mail-field">标题<input aria-label="邮件标题" maxLength={100} value={title} disabled={busy} onChange={e => change(setTitle,e.target.value)} placeholder="例如：测试奖励与更新公告"/></label>
      <label className="mail-field">正文<textarea aria-label="邮件正文" maxLength={8000} rows={7} value={content} disabled={busy} onChange={e => change(setContent,e.target.value)} placeholder="填写玩家在邮箱看到的内容"/></label>
      <div className="mail-rewards"><h3>附件奖励</h3><p>可组合以下资源，每种最多 1,000,000；不添加附件可发送纯文字公告。</p>
        <div className="actions"><button className="button secondary" type="button" disabled={busy || !materials.length} aria-pressed={preset} onClick={() => {
          change(setPreset,!preset)
          if (!preset) {if (!title.trim()) setTitle('关键升级道具补给'); if (!content.trim()) setContent('升级道具、体力药剂和精力药水已备好，请在邮箱中领取。')}
        }}>{preset ? '返回自选附件' : '发放全部关键升级道具与药水'}</button></div>
        {preset && <label className="mail-field">每种数量（共 {materials.length} 种，每人 {Math.ceil(materials.length/7)} 封）
          <input aria-label="每种升级道具数量" type="number" min="1" max="1000000" disabled={busy} value={amount} onChange={e => change(setAmount,Number(e.target.value))}/></label>}
        {!preset && awards.map((row,index) => <div className="mail-reward-row" key={index}>
          <select aria-label={`奖励${index+1}`} value={row.item_id} disabled={busy} onChange={e => change(setAwards,awards.map((r,i) => i === index ? {...r,item_id:Number(e.target.value)} : r))}>{resources.map(r => <option key={r.id} value={r.id}>{r.name} · {r.id}</option>)}</select>
          <input aria-label={`奖励数量${index+1}`} type="number" min="1" max="1000000" value={row.num} disabled={busy} onChange={e => change(setAwards,awards.map((r,i) => i === index ? {...r,num:Number(e.target.value)} : r))}/>
          <button className="button secondary" type="button" aria-label={`移除奖励${index+1}`} disabled={busy} onClick={() => change(setAwards,awards.filter((_,i) => i !== index))}><X size={15}/></button>
        </div>)}
        <div className="actions">
          {resources.filter(r => r.id === 109 || r.id === 119).map(r => <button key={r.id} className="button secondary" type="button"
            disabled={busy || preset || attachmentsFull || awards.some(a => a.item_id === r.id)}
            onClick={() => change(setAwards, [...awards, {item_id:r.id, num:10000}])}><Plus size={15}/>添加{r.name}</button>)}
          <button className="button secondary" type="button" disabled={busy || preset || attachmentsFull} onClick={() => { const next = resources.find(r => !awards.some(a => a.item_id === r.id));if(next)change(setAwards,[...awards,{item_id:next.id,num:1}]) }}><Plus size={15}/>添加奖励</button>
        </div>
      </div>
      <div className="actions"><button className="button primary" type="button" onClick={doPreview} disabled={!running || busy || !state?.ready}><Eye size={16}/>{busy ? '处理中…' : '汇总预览'}</button></div>
      {error && <div className="mail-message error" role="alert">{error}</div>}
      {preview && <section className="mail-preview" aria-label="发送预览"><h3>确认发送内容</h3><dl><dt>收件范围</dt><dd>{preview.content.recipient_uid ? 'UID ' + preview.content.recipient_uid : '全服'} · {preview.recipients} 个账号</dd><dt>标题</dt><dd>{preview.content.title}</dd><dt>发件人</dt><dd>{preview.content.sender}</dd><dt>附件</dt><dd>{summary(preview.content.awards)}</dd><dt>有效期</dt><dd>{preview.content.days} 天</dd></dl><pre>{preview.content.content}</pre><p>每个账号收到 {Math.max(1,Math.ceil(preview.content.awards.length/7))} 封；附件领取后入库。本次批次重试不会重复投递。</p>
        <div className="actions"><button className="button primary" type="button" onClick={send} disabled={!running || busy}><Send size={16}/>发送给 {preview.recipients} 个账号</button>
          <button className="button secondary" type="button" disabled={!running || busy} onClick={() => discard(preview.id)}>删除预览</button></div></section>}
      {discardMessage && <div className="mail-message success" role="status">{discardMessage}</div>}
      {receipt && <div className="mail-message success" role="status">{receipt.repeated ? '已核对原发送记录，没有重复发信。' : '邮件已投递。'}共 {receipt.recipients} 个账号，发送时间 {time(receipt.sent_at * 1000)}。在线玩家会收到邮箱通知。</div>}
    </section>
    {!!state?.pending?.length && <section className="card"><h2>待处理预览</h2><p>中断后的批次可继续核对，仍使用原批次号。</p>{state.pending.map(row => <div className="mail-pending" key={row.id}><span>{row.title} · {row.recipients} 个账号 · {row.discarding ? '删除待确认' : row.attempted ? '结果待确认' : '已预览未发送'}</span>
      <div className="actions">{!row.discarding && <button className="button secondary" type="button" disabled={!running || busy} onClick={() => {setPreview(row);setReceipt(null);setError('');setDiscardMessage('')}}>查看／继续</button>}
        <button className="button secondary" type="button" aria-label={`删除预览：${row.title}`} disabled={!running || busy} onClick={() => discard(row.id)}>{row.discarding ? '重试删除' : '删除预览'}</button></div></div>)}
      {state.pending_pages > 1 && <nav className="actions" aria-label="邮件待办翻页">
        <button className="button secondary" type="button" disabled={busy || state.pending_page === 0} onClick={() => refresh(state.pending_page - 1)}>上一页</button>
        <span>第 {state.pending_page + 1} / {state.pending_pages} 页，共 {state.pending_total} 个待办</span>
        <button className="button secondary" type="button" disabled={busy || state.pending_page + 1 === state.pending_pages} onClick={() => refresh(state.pending_page + 1)}>下一页</button>
      </nav>}
    </section>}
    <section className="card"><h2>最近发送记录</h2>{state?.history?.length ? <div className="online-table-wrap"><table className="online-table"><thead><tr><th>发送时间</th><th>标题</th><th>账号数</th><th>批次号</th></tr></thead><tbody>{state.history.map(row => <tr key={row.id}><td>{time(row.sent_at*1000)}</td><td>{row.title}</td><td>{row.recipients}</td><td className="mail-batch-id">{row.id}</td></tr>)}</tbody></table></div> : <div className="empty">暂无全服邮件记录。</div>}</section>
    <GameplayTools running={running} instance={instance} resources={currencies} />
  </div>
}
