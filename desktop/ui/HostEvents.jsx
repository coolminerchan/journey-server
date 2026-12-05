import React, {useEffect, useState} from 'react'
import {CalendarDays, Radio} from 'lucide-react'

const beijing = new Intl.DateTimeFormat('zh-CN', {timeZone:'Asia/Shanghai',year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit',hourCycle:'h23'})
const stamp = sec => beijing.format(new Date(sec*1000))
const nextTime = () => new Date(Date.now()+8*3600000+30*60000).toISOString().slice(0,16)
const labels = {pending:'待燃放',cancelled:'已取消',missed:'已错过',fired:'已触发'}

export default function HostEvents({running,instance}) {
  const [date,setDate]=useState(nextTime), [plan,setPlan]=useState(null)
  const [state,setState]=useState(null), [text,setText]=useState('')
  const [busy,setBusy]=useState(false), [error,setError]=useState(''), [message,setMessage]=useState('')
  async function invoke(operation, fields={}) {
    const response=await window.desktop.act('server-host-events',{operation,...fields})
    if(response.error) throw new Error(response.error)
    return response.value
  }
  useEffect(()=>{
    let live=true
    if(running)invoke('state').then(value=>{if(live)setState(value)}).catch(e=>{if(live)setError(e.message)})
    return ()=>{live=false}
  },[running,instance])
  async function act(operation,fields={}) {
    setBusy(true);setError('');setMessage('')
    try {
      const reply=await invoke(operation,fields)
      if(operation==='preview'){setPlan(reply);return}
      if(operation==='announce'){
        setState(reply.state);setText('');setMessage('已向 '+reply.online+' 位在线玩家推送公告。')
      }else{
        setState(reply);setPlan(null)
        if(operation==='schedule')setMessage('烟花计划已保存。')
        if(operation==='cancel')setMessage('已取消该场烟花。')
      }
    }catch(e){setError(e.message);if(operation==='schedule')setPlan(null)}
    finally{setBusy(false)}
  }
  const target=Date.parse(date+'+08:00')/1000
  const disabled=!running||busy
  const shows=[...(state?.shows||[])].sort((a,b)=>(b.status==='pending')-(a.status==='pending')||(a.status==='pending'?a.due-b.due:b.due-a.due))
  return <div className="server-mail-page">
    <section className="card">
      <div className="card-head"><div className="card-icon"><CalendarDays size={19}/></div><div><h2>安排烟花</h2><p>主广场公共频道在游戏时间 19:00 燃放。选择北京时间，预览最近一次可用场次。</p></div></div>
      {!running&&<p className="empty">启动当前实例后即可安排烟花和发布公告。</p>}
      <p className="mail-target">当前实例：{instance||'未选择'}</p>
      <label className="mail-field">目标北京时间<input type="datetime-local" value={date} disabled={disabled} onChange={e=>{setDate(e.target.value);setPlan(null)}}/></label>
      <div className="actions"><button className="button secondary" disabled={disabled||!Number.isFinite(target)} onClick={()=>act('preview',{target})}>预览场次</button></div>
      {plan&&<div className="mail-preview"><strong>预计北京时间 {stamp(plan.due)}</strong><p>游戏时间 19:00 · 开场约 5 分钟前提醒一次。服务重启后按新场景时钟重新对齐。</p>
        <button className="button primary" disabled={disabled} onClick={()=>act('schedule',{target:plan.target,id:plan.id})}>确认安排</button></div>}
    </section>
    <section className="card"><div className="card-head"><h2>烟花计划</h2>
      <button className="button secondary online-refresh" disabled={disabled} onClick={()=>act('state')}>刷新</button></div>
      {shows.length===0?<p>暂无手动安排的场次。</p>:shows.map(s=><div className="mail-reward-row" key={s.id}>
        <span>预计／实际 {stamp(s.due)}<br/><small>目标 {stamp(s.target)}</small></span><span>{labels[s.status]||s.status}</span>
        {s.status==='pending'&&<button className="button secondary" disabled={disabled} onClick={()=>act('cancel',{id:s.id})}>取消场次</button>}</div>)}
    </section>
    <section className="card"><div className="card-head"><div className="card-icon"><Radio size={19}/></div>
      <div><h2>全服滚动公告</h2><p>每条向当前在线玩家展示一次，两条自定义公告至少间隔 5 分钟。</p></div></div>
      <label className="mail-field">公告内容<input value={text} maxLength={120} disabled={disabled} onChange={e=>setText(e.target.value)}/></label>
      <div className="actions"><button className="button primary" disabled={disabled||!text.trim()} onClick={()=>act('announce',{text})}>发布滚动公告</button></div>
      {state?.last_notice>0&&<p>上次发布于 {stamp(state.last_notice)} · {state.last_text}</p>}
    </section>
    {message&&<p role="status">{message}</p>}{error&&<p className="mail-message error" role="alert">{error}</p>}
  </div>
}
