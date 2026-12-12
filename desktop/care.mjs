import { access, readFile, stat, statfs, readdir, mkdir, lstat, rm, rename, open, copyFile } from 'node:fs/promises'
import {join,dirname,resolve,basename} from 'node:path'
import {randomUUID} from 'node:crypto'
const read=async p=>JSON.parse((await readFile(p,'utf8')).replace(/^\uFEFF/,''))
export async function loadSettings(file){
 for(const path of [file,file+'.previous']){
  try{
    const data=await read(path)
    if(!data || typeof data!=='object'||Array.isArray(data))throw Error('bad settings')
    return {data,recovered:path!==file}
  }catch(e){if(path!==file&&e.code!=='ENOENT')throw Error('配置备份损坏，请恢复最近的有效设置。')}
 }
 try{await access(file)}catch(e){if(e.code==='ENOENT')return {data:{},recovered:false};throw e}
 throw Error('配置损坏，已保留原数据，请恢复最近的有效设置。')
}
export async function safeWrite(file,data){
 await mkdir(dirname(file),{recursive:true})
 const tmp=file+'.'+randomUUID()+'.tmp'
 try{
  const h=await open(tmp,'wx',0o600)
  try{await h.writeFile(JSON.stringify(data,null,2));await h.sync()}finally{await h.close()}
  await rename(tmp,file)
 }finally{await rm(tmp,{force:true}).catch(()=>{})}
}
let chain=Promise.resolve()
export function updateSettings(file,get,set,fields){
 const action=chain.then(async()=>{
  const next={...get(),...fields}
  const prev=await loadSettings(file)
  if(!prev.recovered&&Object.keys(prev.data).length)await safeWrite(file+'.previous',prev.data)
  await safeWrite(file,next);set(next)
 })
 chain=action.catch(()=>{})
 return action
}
export async function storage(root){
 const f=await statfs(root)
 return {free:Number(f.bavail)*Number(f.bsize),total:Number(f.blocks)*Number(f.bsize)}
}
async function size(root){
 let total=0
 for(const e of await readdir(root,{withFileTypes:true})){
  const p=join(root,e.name)
  if(e.isSymbolicLink())throw Error('目录包含链接，已跳过')
  if(e.isDirectory())total+=await size(p)
  else if(e.isFile())total+=(await stat(p)).size
 }
 return total
}
export async function spacePlan(root,logRoots,role,cleanIds=[]){
 const targets=[],programs=[]
 async function safe(p){const q=await lstat(p);return q.isDirectory()&&!q.isSymbolicLink()}
 if(await safe(root)){
  for(const e of await readdir(root,{withFileTypes:true})){
   const name=e.name,p=join(root,name)
   if(!new RegExp('^\\.'+role+'-backup-[a-f0-9-]{16,64}$','i').test(name)||!e.isDirectory()||!await safe(p))continue
   try{
    const f=join(p,'backup.json'), meta=await read(f)
    if(meta.kind!==role+'_previous_program')continue
    const listing=await readdir(p)
    if(listing.some(k=>/^(world|state|saves|game|userdata|accounts|keys)|\.(db|key|pem)$/i.test(k))) continue
    programs.push({id:name,path:p,name:'程序回退副本 '+meta.version,bytes:await size(p),time:(await stat(f)).mtimeMs})
   }catch{}
  }
 }
 programs.sort((a,b)=>b.time-a.time)
 // Never remove program trees automatically. Folders may contain operator-added private files.
 for(const d of logRoots){
  try{
   if(!await safe(d))continue
   const logs=[]
   for(const e of await readdir(d,{withFileTypes:true})){
    if(!e.isFile()||!/^adapter-\d{13}\.jsonl$/.test(e.name))continue
    const path=join(d,e.name),s=await lstat(path)
    if(s.isSymbolicLink())continue
    logs.push({path,name:e.name,id:randomId(path,s),bytes:s.size,time:s.mtimeMs})
   }
   logs.sort((a,b)=>b.time-a.time)
   targets.push(...logs.slice(2).filter(e=>Date.now()-e.time>7*86400000))
  }catch{}
 }
 for(const t of targets)if(cleanIds.includes(t.id)&&dirname(t.path)!==root&&basename(t.path)===t.name)await rm(t.path,{force:true})
 return {disk:await storage(root),programs:programs.map(({name,bytes,time},i)=>({name,bytes,time,keep:i===0})),logs:targets.filter(t=>!cleanIds.includes(t.id)).map(({name,bytes,id})=>({name,bytes,id}))}
}
function randomId(p,s){return Buffer.from(p+'|'+s.mtimeMs+'|'+s.size).toString('base64url')}

export async function privateSpace(user,solo){
 const measure=async d=>{try{const st=await lstat(d);return st.isDirectory()&&!st.isSymbolicLink()?await size(d):0}catch{return 0}}
 const updates=await measure(join(user,'updates'))
 let snapshots=0
 const saves=join(solo,'saves')
 for(const e of await readdir(saves,{withFileTypes:true}).catch(()=>[])){
  if(e.isDirectory()&&/^[1-9][0-9]{0,9}$/.test(e.name))snapshots+=await measure(join(saves,e.name,'backups'))
 }
 return {updates,snapshots}
}
