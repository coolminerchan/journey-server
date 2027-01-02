import React,{useEffect,useRef,useState} from 'react'
import {Copy,Search,Eye,EyeOff,ChevronLeft,ChevronRight,FileSpreadsheet} from 'lucide-react'
import './nickname-lookup.css'

const blankLabels={missing:'未建角色',default:'默认昵称',unavailable:'昵称暂不可用'}
const label=p=>p.name && !['玩家'+p.uid,'UID '+p.uid,'UID'+p.uid,p.nickname].includes(p.name)?p.name:''
function Identity({player}) {
  const alias=label(player)
  return <div className="nl-identity">
    <strong dir="auto">{player.nickname || alias || blankLabels[player.nicknameState] || '昵称未设置'}</strong>
    {player.nickname && alias && <small dir="auto">登记名 · {alias}</small>}
    {!player.nickname && alias && <small>{blankLabels[player.nicknameState]} · 显示登记名</small>}
  </div>
}
export default function DirectPlayers({state,act,busy,uid,setUID,initialQuery=''}) {
  const [exportResult,setExportResult]=useState(null)
  const [list,setList]=useState(null), [query,setQuery]=useState(initialQuery)
  const lookup = useRef(initialQuery)
  const [issued,setIssued]=useState(null), [hint,setHint]=useState('')
  const [nickname,setNickname]=useState('')
  const field=useRef(null), panel=useRef(null), top=useRef(null), seq=useRef(0)
  const status=list||state.codeHealth
  const locked=Boolean(busy||!state.config||!state.publicKey||!state.connectionEndpoints)
  useEffect(()=>{
    if(lookup.current && !locked && lookup.current===query) {
      lookup.current=''
      void search()
    }
  },[locked,query])
  const noId=!/^[1-9][0-9]{0,9}$/.test(uid)||Number(uid)>4294967295
  function clear(){seq.current++;setIssued(null);setHint('')}
  useEffect(()=>()=>{seq.current++},[])
  useEffect(()=>{
    if(!issued)return
    const timer=setTimeout(clear,90000)
    const hide=()=>{if(document.hidden)clear()}
    const esc=e=>{if(e.key==='Escape')clear()}
    document.addEventListener('visibilitychange',hide)
    window.addEventListener('keydown',esc)
    panel.current?.scrollIntoView({block:'nearest'})
    return ()=>{clearTimeout(timer);document.removeEventListener('visibilitychange',hide);window.removeEventListener('keydown',esc)}
  },[issued])
  useEffect(()=>{if(issued && String(issued.uid)!==String(uid))clear()},[uid])
  async function exportRoster(){
    if(busy || !state.config)return
    clear()
    setExportResult(null)
    const result=await act('export-player-roster',{})
    if(result)setExportResult(result)
  }
  async function search(page=1) {
    if(locked)return
    clear()
    const ticket=seq.current
    const row=await act('connection-codes',{page,query:query.trim()})
    if(ticket!==seq.current)return
    setList(row||null)
    if(row)top.current?.scrollIntoView({block:'nearest'})
  }
  async function copy(text,message) {
    const ticket=seq.current
    let ok=false
    try{await navigator.clipboard.writeText(text);ok=true}catch{
      if(ticket!==seq.current)return
      const input=field.current
      if(input && text===input.value){
        input.focus();input.select()
        try{ok=document.execCommand('copy')}catch{}
      }
    }
    if(ticket===seq.current)setHint(ok?message:'请选中文本后按 Ctrl+C 复制。')
  }
  async function request(action,id,player=null) {
    if(locked)return
    clear()
    const ack=action==='rotate'||action==='disable'
    if(ack&&!window.confirm((action==='rotate'?'为 UID '+id+' 换发新连接码？':'撤销 UID '+id+' 的连接码？')+'\n旧码将无法再次登录。原 Key 文件仍可用，已登录的会话不受影响。'))return
    setUID(String(id))
    const ticket=seq.current
    const value=await act('connection-code-'+action,{uid:String(id),name:action==='create'?nickname.trim():'',ack})
    if(ticket!==seq.current || !value)return
    if(value.code && String(value.uid)===String(id)){
      setIssued({uid:value.uid,code:value.code,android:value.android,fromList:!!player,player:player||{name:value.name,uid:value.uid}})
    }
    if(action==='disable')setHint('已撤销该玩家的连接码。')
    if(action==='create'||ack){setList(null);setExportResult(null)}
  }
  const visible=issued&&String(issued.uid)===String(uid)
  function reveal(){
    if(!visible)return null
    return <div ref={panel} className="nl-reveal">
      <div className="nl-selected"><strong>{issued.player.nickname||label(issued.player)||'已选账号'}</strong><span>UID {issued.uid}</span>
        <span>{issued.android?'PC 和安卓通用':'仅 PC'}</span>
        <button className="nl-text" type="button" onClick={clear}><EyeOff size={14}/>隐藏</button>
      </div>
      <div className="nl-code"><input ref={field} aria-label="个人连接码" value={issued.code} readOnly autoComplete="off" spellCheck={false} onFocus={e=>e.currentTarget.select()}/>
        <button type="button" className="button primary" disabled={!!busy} onClick={()=>copy(issued.code,'已复制，请只发给该玩家本人。')}><Copy size={15}/>复制连接码</button></div>
      <small role="status">{hint || '仅私发给本人。90 秒后自动隐藏，按 Esc 可立即隐藏。'}</small>
    </div>
  }
  return <div className="nl-panel" ref={top}>
    {state.codeHealth?.warning && <p role="alert" className="nl-warn">{state.codeHealth.warning}</p>}
    {state.codeHealth?.reroute && <p className="nl-warn">资源与登录地址或签名公钥已变更，请重新分发连接码。</p>}
    {state.connectionEndpoints?.api?.startsWith('http://127.0.0.1') && <p className="nl-warn">本机地址仅限本机登录。请先在下方「服务器连接地址」保存公网地址，再向外发码。</p>}
    <div className="nl-search">
      <label><Search size={17}/><input aria-label="查找玩家" value={query} maxLength={80} disabled={!!busy} autoComplete="off" placeholder="输入游戏昵称、玩家 UID 或登记名"
        onChange={e=>{clear();setQuery(e.target.value);setList(null)}}
        onKeyDown={e=>{if(e.key==='Enter'&&!e.nativeEvent.isComposing&&!locked){e.preventDefault();void search()}}}/></label>
      <button type="button" className="button primary" data-action="connection-codes" disabled={locked} onClick={()=>search()}>{busy==='connection-codes'?'查询中…':query.trim()?'查询玩家':list?'刷新全部':'查看全部'}</button>
      {query && <button type="button" className="button secondary" disabled={!!busy} onClick={()=>{clear();setQuery('');setList(null)}}>清空</button>}
      <button type="button" className="button secondary nl-export" data-action="export-player-roster"
        title="导出当前实例全部登记玩家，包含连接码状态，不含登录码。"
        disabled={!!busy||!state.config} onClick={exportRoster}><FileSpreadsheet size={16}/>
        {busy==='export-player-roster'?'正在导出…':'导出全部 Excel'}</button>
    </div>
    {exportResult&&<div className="nl-export-note" role="status">
      <button className="nl-text" type="button" onClick={()=>setExportResult(null)}>关闭</button>
      <strong>已导出全部 {exportResult.total} 人</strong>　可用 {exportResult.active} 人，已撤销 {exportResult.disabled} 人。表中只记录连接码状态。
      <div>{exportResult.filePath}</div>
      {exportResult.warning&&<p>本次未能读取游戏昵称，表内已标注「暂不可用」。请核对实例后重新导出。</p>}
    </div>}
    <div className="nl-summary">
      {list?<span><b>{list.matched}</b> 人匹配　·　共 {list.total} 人</span>:<span>按回车查找，留空可查看全部。重名时请核对 UID。</span>}
      {Number.isInteger(status?.total)&&<span>{status.active} 个可用　·　{status.disabled} 个已撤销</span>}
    </div>
    {list?.nicknameWarning&&<p className="nl-warn" role="alert">{list.nicknameWarning}</p>}
    {list&&list.matched===0&&<div className="nl-empty">没有匹配的玩家。请核对 UID，或改用登记名搜索。</div>}
    {list&&list.matched>0&&<div className="nl-table">
      <div className="nl-cols nl-th"><span>游戏昵称</span><span>玩家 UID</span><span>状态</span><span>个人连接码</span></div>
      {list.players.map(p=>{
        const expanded=visible&&issued.fromList&&String(p.uid)===String(issued.uid)
        return <div className={'nl-row'+(expanded?' nl-focus':'')} key={p.uid}>
          <div className="nl-cols">
            <Identity player={p}/>
            <span className="nl-uid">{p.uid}</span>
            <span className={p.disabled?'nl-off':'nl-on'}>{p.disabled?'已撤销':'可用'}</span>
            {p.disabled?<span className="nl-muted">已停用</span>:<button type="button" className="button secondary" aria-expanded={!!expanded} disabled={locked}
              onClick={()=>{if(expanded){clear();return}setNickname('');void request('show',p.uid,p)}}>
              {expanded?<><EyeOff size={14}/>隐藏</>:<><Eye size={14}/>查看连接码</>}</button>}
          </div>
          {expanded&&reveal()}
        </div>
      })}
      {list.pages>1&&<div className="nl-pager">
        <button className="button secondary" type="button" disabled={locked||list.page<=1} onClick={()=>search(list.page-1)}><ChevronLeft size={15}/>上一页</button>
        <span>{list.page} / {list.pages}</span>
        <button className="button secondary" type="button" disabled={locked||list.page>=list.pages} onClick={()=>search(list.page+1)}>下一页<ChevronRight size={15}/></button>
      </div>}
    </div>}
    {!visible&&hint&&<p role="status" className="form-note">{hint}</p>}
    <details className="nl-admin">
      <summary>新建账号、换发或撤销连接码</summary>
      <div className="form-grid">
        <label className="field"><span>玩家 UID</span><input inputMode="numeric" disabled={!!busy} value={uid} placeholder="填写玩家 UID" onChange={e=>{clear();setUID(e.target.value);setNickname('')}} /></label>
        <label className="field"><span>新玩家昵称（选填）</span><input disabled={!!busy} maxLength={16} value={nickname} placeholder="已有角色保留原昵称" onChange={e=>setNickname(e.target.value)} /></label>
      </div>
      <div className="actions">
        <button type="button" className="button primary" data-action="connection-code-create" disabled={locked||noId} onClick={()=>request('create',uid)}>{state.running?'获取连接码':'获取连接码 · 可新建'}</button>
        <button type="button" className="button secondary" disabled={locked||noId} onClick={()=>request('rotate',uid)}>换发</button>
        <button type="button" className="button secondary" disabled={locked||noId} onClick={()=>request('disable',uid)}>撤销</button>
      </div>
      <p className="form-note">新建账号前请先停服。换发或撤销会使该玩家原有连接码失效。</p>
      {visible&&!issued.fromList&&reveal()}
    </details>
  </div>
}
