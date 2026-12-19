import {nicknamePage,publicPlayer} from './nickname-list.mjs'
// Issuing a direct code must never rotate or export the account's legacy Key.
// The gateway only sees an account-bound verifier. The manager retains the
// independent generator in the private world, outside the public pack trees.
import { createHmac, randomBytes } from 'node:crypto'
import { lstat, mkdir, open, readFile, rmdir } from 'node:fs/promises'
import { access, encodeCode, sha } from './direct-code.mjs'
import { safeWrite } from './care.mjs'

const uidOK = id => Number.isInteger(id) && id>0 && id<=0xffffffff
const hex = s => typeof s==='string' && /^[a-f0-9]{64}$/.test(s)
const broken = () => Error('连接码登记或实例密钥异常。已保留原文件，请从同一次备份恢复。')
const doc = obj => JSON.stringify(obj)
const picker = (s,n=80) => typeof s==='string' ? Array.from(s.replace(/[\p{Cc}\p{Cf}]/ug,'').trim()).slice(0,n).join(''):''
async function readFileSafe(path,limit) {
  let info
  try {info=await lstat(path)} catch(e) {if(e.code==='ENOENT')return null;throw e}
  if (!info.isFile() || info.isSymbolicLink() || info.size>limit) throw broken()
  return readFile(path,'utf8')
}
async function master(path,existing) {
  let text=await readFileSafe(path,64)
  if (text===null) {
    if (existing) throw broken()
    const f=await open(path,'wx',0o600)
    try {
      text=randomBytes(32).toString('base64url')
      await f.writeFile(text+'\n','utf8');await f.sync()
    } finally {await f.close()}
  }
  const bytes=Buffer.from(text.trim(),'base64url')
  if(bytes.length!==32 || bytes.toString('base64url')!==text.trim())throw broken()
  return bytes
}
function registered(raw) {
  const list=JSON.parse(raw)
  if(!Array.isArray(list) || list.length>10000)throw broken()
  const uids=new Set(), parents=new Set()
  for(const {uid,invite_sha256:d} of list){
    if(!uidOK(uid)||!hex(d)||uids.has(uid)||parents.has(d))throw broken()
    uids.add(uid);parents.add(d)
  }
  return list
}
function openRows(old,id) {
  const rows=new Map(),seen=new Set()
  if(!old)return rows
  if(old.version!==1 || old.master_id!==id || !Array.isArray(old.keys)||old.keys.length>10000)throw broken()
  for(const r of old.keys) {
    if(!uidOK(r.uid)||rows.has(r.uid)||!hex(r.parent)||!hex(r.digest)||seen.has(r.digest)||
        typeof r.disabled!=='boolean'||typeof r.name!=='string'||typeof r.salt!=='string'||
        !/^[A-Za-z0-9_-]{22}$/.test(r.salt))throw broken()
    rows.set(r.uid,r);seen.add(r.digest)
  }
  return rows
}
// Administrative metadata only. Do not call syncCodes, read the issuer key,
// issue or rotate a code, or forward an enrollment record to the renderer.
export async function readRoster(file,{names,warning}) {
  const lock=file+'.lock'
  try {await mkdir(lock)} catch {throw Error('正在更新账号，请稍后重试')}
  try {
    const source=await readFileSafe(file,2<<20)
    const raw=await readFileSafe(file+'.codes.json',8<<20)
    const outOfSync=()=>Error('账号名单与登记记录不一致。请先核对实例并刷新玩家列表，再导出。')
    if(source===null && raw!==null)throw outOfSync()
    const players=registered(source??'[]')
    const registry=raw===null?{version:1,keys:[]}:JSON.parse(raw)
    if(registry?.version!==1||!Array.isArray(registry.keys)||players.length!==registry.keys.length)throw outOfSync()
    const byId=new Map()
    for(const row of registry.keys){
      if(!uidOK(row?.uid)||byId.has(row.uid)||typeof row.disabled!=='boolean'||typeof row.name!=='string')throw outOfSync()
      byId.set(row.uid,row)
    }
    const result=players.map(account=>{
      const uid=account.uid, row=byId.get(uid)
      if(!row||row.parent!==account.invite_sha256)throw outOfSync()
      return publicPlayer(uid,picker(row.name)||'玩家'+uid,row.disabled,names,warning)
    })
    return result.sort((a,b)=>a.uid-b.uid)
  } catch(error) {
    if(error instanceof SyntaxError)throw Error('无法读取当前实例的玩家名单，未生成 Excel。')
    throw error
  } finally {await rmdir(lock)}
}

function derive(key,server,row) {
  const payload=doc(['Journey direct code 1',server.public_key,row.uid,row.parent,row.salt])
  const bytes=createHmac('sha256',key).update(payload).digest()
  try {return encodeCode(server.api,bytes.subarray(0,12))} finally {bytes.fill(0)}
}
export async function syncCodes(pc,mobile=null,opts={}) {
  const file=pc.accountsPath
  const server=pc.candidate.server
  if(mobile && (mobile.accountsPath!==file||doc(server)!==doc(mobile.candidate.server)))throw Error('安卓与 PC 的实例信息不一致')
  const registry=file+'.codes.json'
  const lock=file+'.lock'
  const action=opts.action||'sync'
  const uid=Number(opts.uid)
  if(!['sync','show','rotate','disable'].includes(action))throw Error('请选择连接码操作')
  if(action!=='sync'&&(!uidOK(uid)||String(uid)!==String(opts.uid)))throw Error('请填写有效的玩家 UID')
  if(['rotate','disable'].includes(action) && opts.ack!==true)throw Error('请确认原连接码将失效')
  const pcList=pc.candidate.profiles,android=mobile?.candidate.profiles||[]
  if(!pcList.length||pcList.some(p=>!['cn-pc','cn-bilibili-pc'].includes(p.channel))||
     android.length>1||android.some(p=>p.channel!=='cn-android'))throw Error('渠道配置不匹配')
  encodeCode(server.api,Buffer.alloc(12))
  try {await mkdir(lock)} catch {throw Error('正在更新账号，请稍后重试')}
  let key
  try {
    const players=registered(await readFileSafe(file,2<<20)??'[]')
    const raw=await readFileSafe(registry,8<<20)
    const old=raw===null?null:JSON.parse(raw)
    if(raw!==null&&!old)throw broken()
    if(action!=='sync' && !players.some(a=>a.uid===uid))throw Error('该 UID 尚未登记，请先新建账号或导入存档')
    key=await master(file+'.codes.key',old)
    const master_id=sha(key).toString('hex')
    const rows=openRows(old,master_id)
    const keys=[]
    const seen=new Set()
    let created=0,active=0,changed=0,selected
    const reroute=!!old&&(old.server?.api!==server.api||old.server?.public_key!==server.public_key)
    for(const a of players) {
      const prior=rows.get(a.uid)
      const chosen=action!=='sync'&&a.uid===uid
      const replacement=chosen&&action==='rotate'
      const disabled=replacement?false:(chosen&&action==='disable')||!!prior?.disabled
      const same=prior?.parent===a.invite_sha256
      const row={uid:a.uid,name:picker((a.uid===Number(opts.nameUID)?opts.name:'')||prior?.name||'') || '玩家'+a.uid,
        parent:a.invite_sha256,salt:same&&!replacement?prior.salt:randomBytes(16).toString('base64url'),disabled}
      // Steady-state synchronization does not need to derive another player's code.
      if(same&&!replacement&&!reroute&&!chosen)row.digest=prior.digest
      else {
        const code=derive(key,server,row)
        row.digest=sha(access(code)).toString('hex')
        if(same&&!reroute&&!replacement&&row.digest!==prior.digest)throw broken()
        if(chosen && !disabled)selected={uid:row.uid,name:row.name,code}
      }
      if(!prior)created++
      else if(row.digest!==prior.digest)changed++
      if(!row.disabled)active++
      if(seen.has(row.digest))throw broken()
      seen.add(row.digest)
      keys.push(row)
    }
    const data={version:1,master_id,server,pc:pcList,android,keys}
    if(Buffer.byteLength(JSON.stringify(data,null,2))>8<<20)throw Error('连接码登记文件过大')
    if(doc(data)!==doc(old))await safeWrite(registry,data)
    const basic={total:keys.length,active,disabled:keys.length-active,created,changed,reroute,
      api:server.api,android:!!android.length}
    if(action==='show'&&!selected)throw Error('连接码已撤销，如需恢复请确认换发新码')
    if(opts.list===true) {
      Object.assign(basic,nicknamePage(keys,{names:opts.names,warning:opts.warning,
        query:picker(opts.query,80),page:opts.page}))
    }
    return {...basic,...selected}
  } finally {key?.fill(0);await rmdir(lock)}
}
