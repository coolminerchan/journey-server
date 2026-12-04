import React, { useState } from 'react'
import { ArrowDownToLine } from 'lucide-react'

export default function GardenImport({ preview, running, busy, act }) {
  const [owner, setOwner] = useState(String(preview.layouts[0]?.owner || ''))
  const [uid, setUID] = useState(String(preview.targets[0]?.uid || ''))
  const [replace, setReplace] = useState(false)
  const source = preview.layouts.find(value => String(value.owner) === owner)
  return <div className="connection-preview">
    <strong>家园装修包 · {preview.layouts.length} 套布局</strong>
    <div className="form-grid"><label className="field"><span>选择源家园</span><select value={owner} onChange={event => { setOwner(event.target.value); setReplace(false) }}>{preview.layouts.map(layout => <option key={layout.owner} value={layout.owner}>{layout.name || '家园'} · UID {layout.owner} · {layout.furniture} 件家具</option>)}</select></label><label className="field"><span>导入到本服账号</span><select value={uid} onChange={event => { setUID(event.target.value); setReplace(false) }}>{preview.targets.map(target => <option key={target.uid} value={target.uid}>{target.name || '玩家'} · UID {target.uid}</option>)}</select></label></div>
    {preview.targets.length === 0 && <p>请先导入账号包或创建本服角色，再选择家园包。</p>}
    {source && <p>替换为这套 {source.furniture} 件家具的布局，缺少的家具自动补足。</p>}
    <details className="import-notes"><summary>导入说明</summary><p>角色、装备和生活进度保留；家园展示角色需重新摆放。</p>{preview.warnings?.map((warning, index) => <p key={index}>{warning}</p>)}</details>
    <label className="consent"><input type="checkbox" checked={replace} onChange={event => setReplace(event.target.checked)} />确认备份后替换所选账号的家园布局</label>
    <div className="actions"><button className="button primary" data-action="import-apply" disabled={Boolean(busy) || running || !owner || !uid || !replace} onClick={() => act('import-apply', { replaceExisting: true, owner: Number(owner), uid: Number(uid) }, '家园已导入，原存档已备份')}><ArrowDownToLine size={17} />备份并导入家园</button></div>
    {running && <p>停止服务后即可导入。</p>}
  </div>
}
