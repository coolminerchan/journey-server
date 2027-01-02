import React, {useEffect,useState} from 'react'
import {Archive,FolderOpen,FileJson} from 'lucide-react'

const statuses={ready:'待执行',blocked:'预览阻塞',duplicate:'相同包已去重',success:'成功',failed:'失败，可重试',not_executed:'未执行',key_pending:'导入成功，Key待导出'}
const achievementLabel=value=>value?.available?`${value.groups}组 / ${value.nonzero}条非零`:`未知／诊断不可用${Number.isInteger(value?.groups)?`（快照${value.groups}组）`:''}`
export default function BatchImportPanel({act,busy,running,configured}) {
 const [batch,setBatch]=useState(null)
 useEffect(()=>{let live=true;if(configured)act('batch-import-state').then(value=>{if(live&&value)setBatch(value)});return()=>{live=false}},[configured])
 const preview=async directory=>{const value=await act('batch-import-preview',{directory});if(value)setBatch(value)}
 const apply=async()=>{const value=await act('batch-import-apply',{token:batch.plan_sha256});if(value)setBatch(value)}
 const actionable=batch&&!batch.complete&&['ready','failed','key_pending'].some(s=>batch.summary?.[s]>0)
 return <section className="card">
  <div className="card-head"><div className="card-icon"><Archive size={19}/></div><div><h2>智能批量导入／补充</h2><p>按UID匹配：已有账号仅补安全历史与进度并沿用Key；新账号导入成功后生成Key。</p></div></div>
  <div className="actions"><button className="button primary" disabled={busy||!configured} onClick={()=>preview(false)}><FileJson size={17}/>选择账号包／合集</button><button className="button secondary" disabled={busy||!configured} onClick={()=>preview(true)}><FolderOpen size={17}/>选择ZIP文件夹</button></div>
  <p>支持完整采集包、树／玩法／商店历史专用补充和同级ZIP合集；文件夹只读取同级ZIP。已有账号不替换装备、货币、等级或家园；有冲突会列出，不猜选快照。</p>
  {batch&&<>
   <p>本批目标数据库：{batch.instance_database||'见当前实例配置'}</p>
   {batch.instance_directory&&<p>目标服务实例：{batch.instance_directory}</p>}
   <div className="import-counts">{['ready','success','failed','key_pending','not_executed','blocked','duplicate'].map(s=><div className="value" key={s}><span>{statuses[s]}</span><strong>{batch.summary?.[s]||0}</strong></div>)}</div>
   <div className="capture-table"><table><thead><tr><th>UID／来源</th><th>操作与模块</th><th>Key</th><th>状态</th></tr></thead><tbody>{batch.rows.map((r,i)=><tr key={r.source_sha256+'-'+i}>
    <td><strong>{r.uid||'未识别'}</strong><p>{r.name}</p>{r.player_id&&<small>原角色 {r.player_id}</small>}</td>
    <td>{r.mode==='new'?'新建账号':r.mode==='supplement'?'安全补充':'不执行'}<p>{r.modules?.join('、')||'—'}</p>{r.achievement_before&&<p>成就快照：预览时 {achievementLabel(r.achievement_before)}<br/>来源 {achievementLabel(r.achievement_source)}{r.achievement_after&&<><br/>回执时库内 {achievementLabel(r.achievement_after)}</>}<br/><small>记录本批目标库与来源的摘要，不等同游戏页面已验证。</small></p>}{r.counts?.blessing_tree_nodes>0&&<small>祈愿树 {r.counts.blessing_tree_pages} 期 / {r.counts.blessing_tree_nodes} 节点</small>}{r.warnings?.map((w,n)=><p key={n}>{w}</p>)}</td>
    <td>{r.key_action==='generate'?'新建成功后生成':'沿用现有Key，不轮换'}{r.key?.path&&<p>{r.key.path}</p>}{r.key_error&&<p>{r.key_error}</p>}</td>
    <td><strong>{statuses[r.status]||r.status}</strong><p>{r.error||r.reason}</p>{r.receipts?.map((x,n)=><small key={n}>备份：{x.backup}<br/>{x.target_database&&<>实际写入：{x.target_database}<br/></>}{x.target_user_id&&<>目标账号：{x.target_user_id}<br/></>}</small>)}</td>
   </tr>)}</tbody></table></div>
   <div className="actions"><button className="button primary" disabled={busy||running||!actionable} onClick={apply}>{busy?'处理中…':batch.summary?.failed||batch.summary?.key_pending?'重试未完成项':'全部执行'}</button><button className="button secondary" disabled={busy} onClick={()=>act('batch-import-open-keys')}>{window.desktop.linux ? '查看 Key 目录位置' : '打开 Key 目录'}</button></div>
   <p>{batch.complete?'全部可执行项已完成。':running?'请先正常退出游戏并停止服务，再执行；不会自动强停服务。':'一次执行全部可用项，存档变更前自动备份SQLite；阻塞项不执行。失败可重试，已成功步骤不会重领或重建凭据。'}</p>
   {batch.staging_cleanup_warning&&<p>{batch.staging_cleanup_warning}</p>}
  </>}
 </section>
}
