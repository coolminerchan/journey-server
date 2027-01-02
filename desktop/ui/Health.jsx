import React,{useState,useEffect} from 'react'
import './care.css'
const size=n=>(n/1073741824).toFixed(2)+' GB'
export default function Health({act,state,busy}){
 const h=state.health||{}, t=h.transport, s=h.saveStats
 const [d,set]=useState(null), [limit,L]=useState(64), [grace,G]=useState(240)
 const [uid,U]=useState(''),[repeat,R]=useState(''),[ack,A]=useState(false),[safe,B]=useState(false)
 const [autoStart,auto]=useState(false)
 useEffect(()=>auto(!!h.autoStart),[h.autoStart])
 const locked=!!busy||state.running
 const refresh=async()=>{
   const r=await window.desktop.act('host-summary',{})
   if(r.value){set(r.value);L(r.value.current.limit||64);G(r.value.current.grace||240)}
 }
 useEffect(()=>{refresh().catch(()=>{})},[state.config?.path,state.running])
 const apply=async(action,args,message)=>{const v=await act(action,args,message);if(v)await refresh();return v}
 const card=(o,choice)=>o&&<div className="mrow"><div><b>{choice==='local'?'程序同目录':'当前配置'} · {o.error?'待检查':o.players+' 个账号 / '+o.accounts+' 份访问登记'}</b>
 <small>{o.path}</small><small>{o.error||o.db}</small>{o.instance&&<small>实例 {o.instance} · 库文件 {(o.bytes/1048576).toFixed(1)} MB · 最近写入 {new Date(o.modified).toLocaleString()}</small>}</div>
 {d?.local&&<button disabled={locked||!!o.error} onClick={()=>apply('host-bind',{choice},'实例已确认。请核对入口并按需重新开放注册。')}>使用这份实例</button>}</div>
 return <section className="mmcare">
 {h.choice&&<p className="alert">配置与程序旁的实例路径不同，请先对照账号数和数据库选择使用哪份。不会自动合并。确认后需重新开放注册。</p>}
 {h.stopFailed&&<div className="alert">上次异常退出，保存尚未确认，更新已暂停。请先备份并核实存档。<div className="mrow"><label><input type="checkbox" checked={safe} onChange={e=>B(e.target.checked)}/>已检查原实例并完成备份</label><button disabled={!safe||locked} onClick={()=>apply('host-confirm',{ack:safe},'已记录核实结果')}>恢复更新</button></div></div>}
 {h.recovered&&<small>配置已从上次有效副本恢复，请核对实例。</small>}
 {(h.bootError||h.resumed)&&<small>{h.bootError||h.resumed}</small>}
 <div className="mrow"><b>实例健康</b>{d?.current&&!d.current.error&&<span className="ok">{d.current.players} 个账号</span>}
 <span>{t?'连接 '+t.active+' · 重连保留 '+t.waiting+' · 容量 '+t.capacity+' · 满员拒绝 '+t.rejected:'会话上限 '+(d?.current.limit||'—')}</span>
 {d?.space&&<span>可用 {size(d.space.disk.free)}</span>}<button onClick={refresh} disabled={!!busy}>刷新</button></div>
 {d?.current.instance&&<small>实例 {d.current.instance.slice(0,10)} · 访问登记 {d.current.accounts} · {d.current.db}</small>}
 {s&&<small>停服保存成功 {s.saved} / {s.total} · 失败 {s.failed}</small>}
 {d?.current.error&&<small className="warn">{d.current.error}</small>}
 {h.backup&&<small>最近迁移备份 · {new Date(h.backup.at).toLocaleString()} · {h.backup.path}</small>}
 <details open={h.choice||undefined}><summary>实例路径、备份和连接设置</summary>{card(d?.current,'current')}{card(d?.local,'local')}
 <div className="mrow"><label>会话上限<input type="number" min="1" max="256" value={limit} onChange={e=>L(e.target.value)}/></label><label>重连保留秒数<input type="number" min="1" max="240" value={grace} onChange={e=>G(e.target.value)}/></label>
 {window.desktop.linux&&<label><input type="checkbox" checked={autoStart} onChange={e=>auto(e.target.checked)}/>管理进程启动时自动开服</label>}
 <button disabled={locked||h.choice} onClick={()=>apply('host-capacity',{limit:+limit,grace:+grace,autoStart},'下次启动时生效')}>保存设置</button>
 <button disabled={locked||h.choice} onClick={()=>apply('host-backup',{},p=>p&&'迁移备份已保存到 '+p)}>完整备份实例</button></div>
 <small>请停服后操作。备份包含账号、密钥、存档和管理记录，请私下保管。程序回退副本 {d?.space.programs.length||0} 份，保留最近版本。</small></details>
 <details><summary>玩家丢失 Key 或注册未完成</summary><small>请先核实玩家身份并停服。保存新 Key 后旧 Key 即失效，角色和存档不变。请单独交给对应玩家。</small>
 <div className="mrow"><input aria-label="账号 UID" placeholder="账号 UID" value={uid} onChange={e=>{U(e.target.value.trim());A(false)}}/><input aria-label="再次填写 UID" placeholder="再次填写 UID" value={repeat} onChange={e=>R(e.target.value.trim())}/><label><input type="checkbox" checked={ack} onChange={e=>A(e.target.checked)}/>确认旧 Key 失效</label>
 <button disabled={locked||!ack||!uid||repeat!==uid||h.choice} onClick={async()=>{if(await apply('host-key',{uid,repeat,ack},v=>v&&'已换发 UID '+v.uid+' 的 Key')){A(false);U('');R('')}}}>换发并另存</button></div></details>
 </section>
}
