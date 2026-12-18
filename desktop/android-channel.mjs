// A channel of the existing signed-pack publisher. No Android accounts or second listener.
import { createHash, createPublicKey, randomUUID, verify } from 'node:crypto'
import { execFile } from 'node:child_process'
import { copyFile, lstat, mkdtemp, readFile, rename, rm, writeFile } from 'node:fs/promises'
import { constants } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { promisify } from 'node:util'
const execute = promisify(execFile)
export const channel = 'cn-android'
export const program = '2026-10-21-14-08-39'
export const resource = '2026-11-25-19-55-01'
const target = program+'_'+resource
const historical = [program+'_2026-11-25-17-28-15',program+'_2026-12-16-13-40-00']
const pack = 'published-android'
const writeNew = (path, data) => writeFile(path, data, { flag:'wx', mode:0o600 })
const encode = doc => JSON.stringify(doc,null,2)+'\n'
const exists = async path => lstat(path).then(()=>true,e=>{if(e.code==='ENOENT')return false;throw e})
async function checkedRead(path,max=512*1024){
  const info=await lstat(path)
  if(!info.isFile() || info.isSymbolicLink() || info.size>max) throw Error('安卓渠道的配置、清单或数据包无效')
  return readFile(path)
}
async function json(path){
  const bytes=await checkedRead(path)
  return {path, bytes, value:JSON.parse(bytes.toString('utf8').replace(/^\uFEFF/,''))}
}

export async function verifyAndroidPack(directory, publicKey){
  const info=await lstat(directory)
  if(!info.isDirectory()||info.isSymbolicLink()) throw Error('安卓签名包目录无效')
  const raw=(await checkedRead(join(directory,'manifest.json'),65536)).toString('utf8').trim()
  const env=JSON.parse(raw), m=env?.manifest
  // Gateway publishes a compact JSON envelope signed over the exact bytes of manifest.
  if(!m||JSON.stringify(env)!==raw||m.schema!==1||m.channel!==channel||m.client_version!==program||
      !Number.isSafeInteger(m.version)||m.version<1||!/^[a-f0-9]{64}$/.test(m.sha256)||
      m.package!=='packs/'+m.sha256+'.zip'||!Number.isSafeInteger(m.size)||m.size<=0||
      !/^[a-zA-Z0-9+/]{43}=$/.test(publicKey)||!/^[a-zA-Z0-9+/]{86}==$/.test(env.signature))
    throw Error('安卓签名清单与客户端不匹配')
  const key=createPublicKey({key:Buffer.concat([Buffer.from('302a300506032b6570032100','hex'),Buffer.from(publicKey,'base64')]),type:'spki',format:'der'})
  if(!verify(null,Buffer.from(JSON.stringify(m)),key,Buffer.from(env.signature,'base64')))
    throw Error('安卓包签名无效，请核对当前实例与签名公钥')
  const data=await checkedRead(join(directory,m.package),4*1024*1024)
  if(data.length!==m.size||createHash('sha256').update(data).digest('hex')!==m.sha256)
    throw Error('安卓数据包大小或哈希不匹配')
  return m
}

export async function publishAndroid(root,gateway,publicKey){
  const output=join(root,pack)
  if(await exists(output)){await verifyAndroidPack(output,publicKey);return}
  const stage=await mkdtemp(join(root,'.android-channel-'))
  try {
    const input=join(stage,'payload'),dir=join(stage,'published')
    const {mkdir}=await import('node:fs/promises')
    await mkdir(input)
    await writeNew(join(input,'android.json'),JSON.stringify({channel,client_version:program,resource_version:resource})+'\n')
    await execute(gateway,['publish','--input',input,'--output',dir,'--private',join(root,'signing.key'),
      '--channel',channel,'--client-version',program,'--version','1'],{windowsHide:true,timeout:30000})
    await verifyAndroidPack(dir,publicKey)
    await rename(dir,output)
  } finally {await rm(stage,{recursive:true,force:true,maxRetries:3})}
}

// Only update known mappings, while stopped. Preserve originals before replacing any JSON.
// Publish first and enable the route last. Interrupted runs can safely be repeated.
export async function enableAndroid(configPath,gateway,publicPath,probe) {
  const config=await json(configPath), cfg=config.value, base=dirname(configPath)
  if(!cfg.lolo?.working_directory || !publicPath || typeof probe!=='function') throw Error('请先选择实例与签名公钥')
  const game=resolve(base,cfg.lolo.working_directory)
  const {value:native}=await json(join(game,'config.json'))
  const {InnerIp,InnerPort,HttpsPort,Tls}=native.HttpNet
  const addr=(ip,port)=>(ip.includes(':')&&!ip.startsWith('[')?'['+ip+']':ip)+':'+port
  const stopped=async()=>{
    const gatewayListener = native.GateWay.OuterAddr || addr(native.GateWay.OuterIp,native.GateWay.OuterPort)
    const addrs=[cfg.listen,cfg.check_listen,gatewayListener,addr(InnerIp,Tls?HttpsPort:InnerPort)]
    for (const a of addrs) if (await probe(a)) throw Error('启用安卓渠道前，请先正常停止该实例')
  }
  await stopped()
  if(!native.GateWay.CheckToken||native.GateWay.CheckUrl!=='http://'+cfg.check_listen+'/check-sdk-token')
    throw Error('请检查 Lolo 的回环票据校验地址')
  const table=await json(resolve(game,native.Resources.DataPath,'ClientVersion.json'))
  const current=table.value.VersionMap[program]
  if(current!==undefined&&current!==target&&!historical.includes(current)) throw Error('存在自定义安卓版本，已保留原设置')
  const existing=cfg.pack_channels?.[channel]
  if(existing===undefined&&Object.keys(cfg.pack_channels||{}).length>=16) throw Error('渠道数量已达上限')
  const publicKey=(await checkedRead(publicPath,512)).toString('utf8').trim()
  if(existing!==undefined)await verifyAndroidPack(resolve(base,existing),publicKey)
  else await publishAndroid(base,gateway,publicKey)
  const edits=[]
  if(current!==target||table.bytes[0]===0xef){table.value.VersionMap[program]=target;edits.push(table)}
  if(existing===undefined||config.bytes[0]===0xef){
    cfg.pack_channels={...cfg.pack_channels,[channel]:existing??pack}
    edits.push(config)
  }
  if(!edits.length)return {changed:false,channel,resource}
  await stopped()
  const suffix='.pre-android-'+randomUUID()
  const replace=async (doc,data)=>{
    const pending=doc.path+'.'+randomUUID()+'.tmp'
    try {await writeNew(pending,data);await rename(pending,doc.path)}
    finally {await rm(pending,{force:true})}
  }
  const done=[]
  try {
    for(const doc of edits){
      await copyFile(doc.path,doc.path+suffix,constants.COPYFILE_EXCL)
      if(!(await readFile(doc.path+suffix)).equals(doc.bytes)) throw Error('实例配置已变化，请重新操作')
    }
    for(const doc of edits) {
      if(!(await readFile(doc.path)).equals(doc.bytes)) throw Error('实例配置已变化，请重新操作')
      await replace(doc,encode(doc.value))
      done.push(doc)
    }
  } catch(err) {
    for(const doc of done.reverse()){
      if((await readFile(doc.path,'utf8'))===encode(doc.value)) await replace(doc,doc.bytes)
    }
    throw err
  }
  return {changed:true,channel,resource,backupSuffix:suffix}
}
