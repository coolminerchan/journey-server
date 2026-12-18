import React,{useEffect,useRef,useState} from 'react'
import {Copy,RefreshCw} from 'lucide-react'

export default function DirectPlayers({state,act,busy,uid,setUID}) {
  const [list,setList]=useState(null), [query,setQuery]=useState('')
  const [issued,setIssued]=useState(null), [hint,setHint]=useState('')
  const [nickname,setNickname]=useState('')
  const field=useRef(null)
  const status=state.codeHealth
  const locked=Boolean(busy||!state.config||!state.publicKey||!state.connectionEndpoints)
  const noId=!/^[1-9][0-9]{0,9}$/.test(uid)||Number(uid)>4294967295
  function clear(){setIssued(null);setHint('')}
  useEffect(()=>{
    if(!issued)return
    const timer=setTimeout(clear,90000)
    return ()=>clearTimeout(timer)
  },[issued])
  async function sync(page=1) {
    clear()
    const row=await act('connection-codes',{page,query})
    if(row)setList(row)
  }
  async function copy() {
    if(!issued)return
    try {
      await navigator.clipboard.writeText(issued.code)
      setHint('已复制，请私下发给该玩家。')
    } catch {
      field.current?.focus();field.current?.select()
      let ok=false
      try {ok=document.execCommand('copy')}catch{}
      setHint(ok?'已复制，请私下发给该玩家。':'已选中连接码，请按 Ctrl+C 复制。')
    }
  }
  async function request(action,id) {
    clear()
    const ack=action==='rotate'||action==='disable'
    if(ack&&!window.confirm((action==='rotate'?'为 UID '+id+' 换发新连接码？':'撤销 UID '+id+' 的连接码？')+'\n旧码将无法再次登录。原 Key 文件仍可用，已登录的会话不受影响。'))return
    setUID(String(id))
    const value=await act('connection-code-'+action,{uid:String(id),name:nickname.trim(),ack})
    if(!value)return
    if(value.code)setIssued(value)
    if(action==='disable')setHint('已撤销该玩家的连接码。')
    if(action==='create'||ack)setList(null)
  }
  return <div className="direct-players">
    <div className="card-head"><div><h3>玩家连接码</h3>
      <p>开服时自动补齐老账号。重复同步保留已发的码和撤销记录。为新玩家创建账号前请先停服。</p></div></div>
    {status?.warning && <p role="alert" className="form-note">{status.warning}</p>}
    {status?.reroute && <p className="form-note">资源与登录地址或签名公钥已变更，请重新分发连接码。</p>}
    {state.connectionEndpoints?.api?.startsWith('http://127.0.0.1') && <p className="form-note">当前地址仅用于本机。发给其他设备前请保存玩家可访问的 HTTPS 地址。</p>}
    <div className="form-grid">
      <label className="field"><span>玩家 UID</span><input inputMode="numeric" disabled={!!busy} value={uid} placeholder="选择老玩家或填写新 UID" onChange={e=>{clear();setUID(e.target.value);setNickname('')}} /></label>
      <label className="field"><span>新玩家昵称（选填）</span><input disabled={!!busy} value={nickname} placeholder="已有角色保留原昵称" onChange={e=>setNickname(e.target.value)} /></label>
    </div>
    <div className="actions">
      <button className="button primary" data-action="connection-code-create" disabled={locked||noId} onClick={()=>request('create',uid)}>{state.running?'获取连接码':'获取连接码 · 可新建'}</button>
      <button className="button secondary" disabled={locked||noId} onClick={()=>request('rotate',uid)}>换发</button>
      <button className="button secondary" disabled={locked||noId} onClick={()=>request('disable',uid)}>撤销</button>
    </div>
    {issued&&String(issued.uid)===String(uid)&&<>
      <label className="field"><span>UID {issued.uid} · {issued.android?'PC 和安卓通用':'仅 PC，未启用安卓渠道'} · 请勿公开</span>
        <input ref={field} value={issued.code} readOnly autoComplete="off" spellCheck={false} onFocus={e=>e.currentTarget.select()}/></label>
      <div className="actions">
        <button className="button primary" onClick={copy} disabled={!!busy}><Copy size={16}/>复制连接码</button>
        <button className="button secondary" onClick={clear}>隐藏</button>
        <span className="form-note">玩家粘贴后选择「保存并进入」，无需注册或下载文件。</span>
      </div>
    </>}
    {hint && <p role="status">{hint}</p>}
    <div className="actions">
      <label className="field"><input aria-label="查找老玩家" value={query} placeholder="查找 UID 或登记名称" disabled={!!busy} onChange={e=>setQuery(e.target.value)}
        onKeyDown={e=>{if(e.key==='Enter'&&!locked){e.preventDefault();void sync()}}}/></label>
      <button data-action="connection-codes" className="button secondary" disabled={locked} onClick={()=>sync()}><RefreshCw size={15}/>同步并查找老玩家</button>
      {Number.isInteger(status?.total)&&<span className="form-note">{status.active} 个可用 · {status.disabled} 个已撤销</span>}
    </div>
    {list&&<>
      <p className="form-note">本次补齐 {list.created} 个账号 · 匹配 {list.matched} 个</p>
      {list.players.map(player=><div key={player.uid} className="key-ready">
        <div><strong>{player.name}</strong><small>UID {player.uid}{player.disabled?' · 已撤销':''}</small></div>
        <button className="button secondary" disabled={locked} onClick={()=>{setNickname('');void request(player.disabled?'rotate':'show',player.uid)}}>{player.disabled?'换发新码':'查看连接码'}</button>
      </div>)}
      {list.pages>1&&<div className="actions">
        <button className="button secondary" disabled={locked||list.page<=1} onClick={()=>sync(list.page-1)}>上一页</button>
        <span>{list.page} / {list.pages}</span>
        <button className="button secondary" disabled={locked||list.page>=list.pages} onClick={()=>sync(list.page+1)}>下一页</button>
      </div>}
    </>}
  </div>
}
