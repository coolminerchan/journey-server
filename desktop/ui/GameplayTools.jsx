import React, { useEffect, useState } from 'react'

const flags = [
  ['redemption_codes_enabled','游戏内兑换码'],
  ['invite_recall_enabled','玩家邀请与回归活动'],
  ['koi_activity_enabled','锦鲤活动'],
  ['photo_share_enabled','照片墙'],
  ['gomoku_online_enabled','联机五子棋'],
  ['virtual_month_card_enabled','虚拟月卡']
]
async function act(action, args = {}) {
  const response = await window.desktop.act(action,args)
  if (response.error) throw new Error(response.error)
  return response.value
}

export default function GameplayTools({ running, instance, resources }) {
  return <InstanceTools key={String(instance) + '/' + running} running={running} instance={instance} resources={resources}/>
}
export function WardrobeBulkGrant({ running }) {
  const [busy,setBusy] = useState(false)
  const [uid,setUid] = useState(''), [stock,setStock] = useState('')
  const [result,setResult] = useState(''), [error,setError] = useState('')
  async function submit() {
    setBusy(true); setResult(''); setError(''); setStock('')
    try {
      const receipt = await act('server-wardrobe-all')
      setResult('已登记 '+receipt.accounts+' 个账号。已有服饰会自动跳过。')
    } catch (e) { setError(e.message) } finally { setBusy(false) }
  }
  async function check(event) {
    event.preventDefault()
    setBusy(true); setStock(''); setError('')
    try {
      const info = await act('server-wardrobe-status', { uid })
      setStock(`UID ${info.uid} · 衣柜已保存 ${info.owned}/${info.eligible} 款 · ${info.pending ? '等待上线发放或同步' : '当前无待发记录'}`)
    } catch (e) { setError(e.message) } finally { setBusy(false) }
  }
  return <section className="card" aria-label="服饰补领">
    <div className="card-head"><div><h2>服饰补领</h2><p>仅补本版本原版无获取途径的款式。在线玩家依次到账，离线玩家下次上线到账。</p></div>
      <button type="button" className="button primary online-refresh" disabled={!running || busy} onClick={submit}>全服一键补领服饰</button></div>
    {result && <p role="status">{result}</p>}
    <form onSubmit={check}>
      <label>玩家 UID <input inputMode="numeric" pattern="[0-9]+" required value={uid} onChange={e => {setUid(e.target.value);setStock('')}} /></label>
      <button type="submit" className="button" disabled={!running || busy || !uid}>核对到账</button>
    </form>
    {stock && <p role="status">{stock}</p>}
    {error && <p role="alert">{error}</p>}
  </section>
}
function InstanceTools({ running, instance, resources }) {
  const [options,setOptions] = useState(null)
  const [amount,setAmount] = useState('1'), [quota,setQuota] = useState('1'), [code,setCode] = useState('')
  const [item,setItem] = useState(108), [expires,setExpires] = useState('')
  const [busy,setBusy] = useState(false), [error,setError] = useState(''), [message,setMessage] = useState('')
  useEffect(() => {
    let mounted = true
    if (instance) act('server-gameplay-options').then(v => { if(mounted) setOptions(v) }, e => { if(mounted) setError(e.message) })
    return () => { mounted = false }
  },[instance])
  async function run(fn) {
    if (busy) return
    setBusy(true); setMessage(''); setError('')
    try { await fn() } catch(e) { setError(e.message) } finally { setBusy(false) }
  }
  return <>
    <section className="card"><h2>实例玩法</h2><p>停服时可修改，启动后生效。</p>
      <div className="actions">{flags.map(([key,label]) => <label key={key}>
        <input type="checkbox" disabled={running || busy || !options} checked={options?.[key] || false}
          onChange={e => { const enabled=e.target.checked; void run(async () => setOptions(await act('server-gameplay-option-set',{key,enabled}))) }}/>
        {label}</label>)}</div>
    </section>
    <section className="card"><h2>创建兑换码</h2><div className="form-grid">
      <label>兑换码<input value={code} maxLength={64} onChange={e=>setCode(e.target.value)} placeholder="4～64 位字母、数字或短横线"/></label>
      <label>每人奖励<select value={item} onChange={e=>setItem(Number(e.target.value))}>{resources.map(r=><option key={r.id} value={r.id}>{r.name}</option>)}</select></label>
      <label>每人数量<input type="number" min="1" max="1000000" value={amount} onChange={e=>setAmount(e.target.value)}/></label>
      <label>最多领取人数<input type="number" min="1" max="1000000" value={quota} onChange={e=>setQuota(e.target.value)}/></label>
      <label>截止时间<input type="datetime-local" value={expires} onChange={e=>setExpires(e.target.value)}/></label></div>
      <button className="button primary" disabled={!running || !options?.redemption_codes_enabled || busy || !code || !expires} onClick={() => run(async () => {
        await act('server-redemption-create',{code,quota,quantity:amount,item_id:item,expires_at:Math.floor(new Date(expires).getTime()/1000)})
        setMessage('兑换码 '+code.trim().toUpperCase()+' 已生效，每个账号限领一次。')
      })}>创建兑换码</button>
    </section>
    {error && <p className="mail-message error" role="alert">{error}</p>}
    {message && <p className="mail-message success" role="status">{message}</p>}
  </>
}
