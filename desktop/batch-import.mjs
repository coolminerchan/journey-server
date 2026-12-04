// Private server-only UI orchestration; never shipped in player artifacts.
import { mkdir, open, readFile, rename, lstat, realpath, unlink } from 'node:fs/promises'
import { dirname, join, resolve } from 'node:path'
import { randomUUID } from 'node:crypto'

const contextOf = value => Object.fromEntries(['configPath','executable','workingDirectory','database'].map(k=>[k,resolve(value[k])]))
const equal = (a,b) => JSON.stringify(a)===JSON.stringify(b)
const safeJSON = body => JSON.parse(String(body).replace(/^\uFEFF/,''))

export class BatchImport {
  constructor({root,instance,invoke,issueKey,isRunning=()=>false}) { Object.assign(this,{root,instance,invoke,issueKey,isRunning});this.pending=null }
  async ensureRoot() {
    let path=resolve(this.root),parts=[]
    for(;;){parts.push(path);const next=dirname(path);if(next===path)break;path=next}
    for(const p of parts.reverse()){try{if((await lstat(p)).isSymbolicLink())throw Error('批次目录不能经过链接')}catch(e){if(e.code!=='ENOENT')throw e}}
    await mkdir(this.root,{recursive:true})
    const canonical=await realpath(this.root)
    if(this.canonicalRoot && canonical.toLowerCase()!==this.canonicalRoot.toLowerCase())throw Error('批次目录被重定向')
    this.root=this.canonicalRoot=canonical
  }
  async call(action,args=[],context) {
    return safeJSON(await this.invoke([action,'--root',this.root,...(context?['--context',JSON.stringify(context)]:[]),...args]))
  }
  async save() {
    await mkdir(this.root,{recursive:true})
    const target=join(this.root,'last-batch.json'),temp=join(this.root,'.last-'+randomUUID()+'.json')
    const parent=await realpath(this.root),info=await lstat(this.root)
    if(info.isSymbolicLink() || parent.toLowerCase()!==resolve(this.root).toLowerCase())throw Error('批次状态目录不能是链接')
    const h=await open(temp,'wx',0o600)
    try { await h.writeFile(JSON.stringify(this.pending));await h.sync() } finally { await h.close() }
    await rename(temp,target)
  }
  async restore() {
    await this.ensureRoot()
    if(!this.pending) {
      try {
        const file=join(this.root,'last-batch.json'),info=await lstat(file)
        if(info.isSymbolicLink() || !info.isFile() || info.size>1024*1024)throw Error('批次状态不可用')
        const p=safeJSON(await readFile(file,'utf8'))
        if(!/^[a-f0-9]{32}$/.test(p.id)||!/^[a-f0-9]{64}$/.test(p.digest))throw Error('批次状态无效')
        this.pending=p
      } catch(e) { if(e.code==='ENOENT')return false;throw e }
    }
    return this.pending
  }
  async state() {
    if(!await this.restore())return false
    const context=contextOf(await this.instance())
    if(!equal(context,this.pending.context))throw Error('已切换服务实例，请重新选择采集包预览')
    if(this.pending.complete)return this.pending.result
    const value=await this.call('status',['--id',this.pending.id,'--digest',this.pending.digest],context)
    this.pending.result=value;return value
  }
  async preview(path,kind='file') {
    // A fresh read-only preview must not depend on the old instance binding.
    // The worker, not this potentially stale UI cache, decides whether a stage
    // can be discarded. An unfinished import/rescue always refuses cleanup.
    await this.restore()
    if(this.pending) {
      const stage=join(this.root,this.pending.id)
      const present=await lstat(stage).then(()=>true,e=>{if(e.code==='ENOENT')return false;throw e})
      if(present)await this.call('cleanup',['--id',this.pending.id])
      else if(!this.pending.complete)throw Error('旧批次暂存不可用，请保留记录核对；未执行新预览')
      await unlink(join(this.root,'last-batch.json')).catch(e=>{if(e.code!=='ENOENT')throw e})
    }
    this.pending=null
    const context=contextOf(await this.instance())
    const value=await this.call('preview',['--input',path,'--kind',kind],context)
    this.pending={id:value.batch_id,digest:value.plan_sha256,context,result:value,complete:false}
    await this.save();return value
  }
  async apply(token) {
    if(this.isRunning())throw Error('请先正常退出游戏并在GUI停止服务，再全部执行；不会自动停服')
    const old=await this.state()
    if(!old || !this.pending || this.pending.complete)throw Error('请先汇总预览账号/补充合集')
    if(token!==this.pending.digest)throw Error('汇总预览已变化，请重新预览')
    const {id,digest,context}=this.pending
    let value=await this.call('apply',['--id',id,'--digest',digest],context)
    this.pending.result=value;await this.save()
    for(const row of value.rows.filter(r=>['verified_key_pending','key_pending'].includes(r.status)&&r.imported&&r.verified)) {
      let result
      try {
        const rescue=await this.call('reserve-key',['--id',id,'--digest',digest,'--uid',String(row.uid)],context)
        result=await this.issueKey(row,rescue)
      } catch(e) { result={uid:row.uid,error:String(e.message||e)} }
      value=await this.call('record-key',['--id',id,'--digest',digest,'--uid',String(row.uid),'--result',JSON.stringify(result)],context)
      this.pending.result=value;await this.save()
    }
    if(value.complete) {
      this.pending.complete=true;await this.save()
      try {await this.call('cleanup',['--id',id])} catch(e) {value.staging_cleanup_warning='操作结果已保存，暂存清理未完成：'+e.message;this.pending.result=value;await this.save()}
    }
    return value
  }
}

// Persist a newly issued code before the normal exporter can fail. Only the
// worker-owned preallocated file is written; it is never included in UI output.
export async function credentialRescue(rescue) {
  const path=resolve(rescue.path),before=await lstat(path,{bigint:true})
  if(before.isSymbolicLink()||!before.isFile()||before.size!==4096n||!/^[a-f0-9]{64}$/.test(rescue.nonce))throw Error('凭据救援文件身份已变化')
  if((await realpath(dirname(path))).toLowerCase()!==dirname(path).toLowerCase())throw Error('凭据救援目录不可重定向')
  const file=await open(path,'r+'),actual=await file.stat({bigint:true})
  if(actual.ino!==before.ino||actual.dev!==before.dev){await file.close();throw Error('凭据救援文件已被替换')}
  const raw=Buffer.alloc(4096);await file.read(raw,0,raw.length,0)
  if(raw.subarray(0,256).toString('ascii').replace(/\0+$/,'').trim()!=='journey-private-credential-v1:'+rescue.nonce){await file.close();throw Error('凭据救援标识不匹配')}
  const cached=raw.subarray(256).toString('ascii').replace(/\0+$/,'').trim()
  return {credential:/^[A-Za-z0-9_-]{43}$/.test(cached)?cached:'',async save(code){if(!/^[A-Za-z0-9_-]{43}$/.test(code))throw Error('新访问码格式无效');const bytes=Buffer.alloc(4096-256);bytes.write(code+'\n','ascii');await file.write(bytes,0,bytes.length,256);await file.sync()},close:()=>file.close()}
}
