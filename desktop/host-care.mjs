import {readFile,stat,access,mkdir,rmdir,open,rm,cp,readdir,lstat,rename} from 'node:fs/promises'
import {resolve,dirname,join,relative,isAbsolute} from 'node:path'
import {randomBytes,createHash,randomUUID} from 'node:crypto'
import {importInstance} from './account-import.mjs'
import {validateConnectionKey} from './connection-key.mjs'
import {storage,safeWrite} from './care.mjs'
const sha=v=>createHash('sha256').update(v).digest('hex')
const read=async p=>JSON.parse((await readFile(p,'utf8')).replace(/^\uFEFF/,''))
const exists=p=>access(p).then(()=>true,()=>false)
export const instanceId=async path=>{
 const id=(await read(join(dirname(path),'server-instance.json')).catch(()=>null))?.instance_id
 return /^[a-f0-9]{32}$/.test(id||'')?id:null
}
export async function registry(home,accounts,legacy){
 await mkdir(home,{recursive:true})
 const stable=await instanceId(accounts),old=join(home,'web-registration-'+sha(accounts)+'.json')
 if(!stable)return old
 const path=join(home,'web-registration-'+stable+'.json')
 if(!await exists(path)){
   let source=old
   if(!await exists(source)&&legacy?.instanceId===stable&&legacy.accountsPath)
    source=join(home,'web-registration-'+sha(legacy.accountsPath)+'.json')
   if(await exists(source))await safeWrite(path,await read(source))
 }
 return path
}
export async function describe(cfg,query){
 const server=await read(cfg), path=resolve(dirname(cfg),server.accounts)
 const {database}=await importInstance(cfg)
 const accounts=await read(path)
 const meta=await stat(database)
 return {path:cfg,db:database,instance:await instanceId(path),accounts:accounts.length,bytes:meta.size,modified:meta.mtimeMs,
   disk:await storage(dirname(path)),limit:server.session_limit||64,grace:server.resume_seconds||240,...await query(database)}
}
export async function rotate(plan,uid,name,output){
 const {accountsPath,candidate}=plan
 const lock=accountsPath+'.lock'
 await mkdir(lock)
 try{
   const rows=await read(accountsPath)
   const matches=rows.filter(a=>a.uid===uid)
   if(matches.length!==1)throw Error('当前实例无唯一匹配的已登记 UID')
   const secret=randomBytes(32),access_code=secret.toString('base64url')
   const key=validateConnectionKey({...candidate,player:{uid,name,access_code}})
   const file=await open(output,'wx',0o600)
   let changed=false
   try{
    try{await file.writeFile(JSON.stringify(key,null,2));await file.sync()}finally{await file.close()}
    if((await read(output)).player.access_code!==access_code)throw Error('新 Key 写入校验未通过')
    matches[0].invite_sha256=sha(secret)
    await safeWrite(accountsPath,rows)
    changed=true
    return {uid,path:output}
   }finally{if(!changed)await rm(output,{force:true}).catch(()=>{})}
 } finally {await rmdir(lock)}
}
export async function backupHost(config,root,user,parent){
 const cfg=await read(config),base=dirname(config)
 const accountFile=resolve(base,cfg.accounts)
 const id=await instanceId(accountFile)
 if(!id||dirname(accountFile)!==base||resolve(base,cfg.lolo.working_directory)!==join(base,'game'))throw Error('此实例使用外置数据，请按完整目录备份。')
 const inside=(p,q)=>{const rel=relative(p,q);return !rel||(!rel.startsWith('..')&&!isAbsolute(rel))}
 if(inside(root,parent)||inside(base,parent)||inside(user,parent))throw Error('请在程序与实例目录之外新建备份')
 const dest=join(parent,'喵喵迁移-'+new Date().toISOString().replaceAll(':','-')+'-'+randomUUID().slice(0,6))
 const temp=dest+'.partial'
 await mkdir(temp)
 const copy=async (src,target)=>{
  const st=await lstat(src)
  if(st.isSymbolicLink())throw Error('迁移目录存在链接，已中止')
  if(st.isDirectory()){await mkdir(target); for(const file of await readdir(src))await copy(join(src,file),join(target,file))}
  else if(st.isFile()){
   await cp(src,target,{errorOnExist:true,force:false})
   if((await stat(target)).size!==st.size)throw Error('备份文件长度不一致')
  }else throw Error('包含非普通文件')
 }
 await copy(base,join(temp,'world'))
 await copy(user,join(temp,'management'))
 await safeWrite(join(temp,'migration.json'),{instance:id,created:new Date().toISOString(),kind:'private-instance-backup'})
 await rename(temp,dest)
 return dest
}
