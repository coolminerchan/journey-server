import {execFile} from 'node:child_process'
import {promisify} from 'node:util'
import {verify,createHash} from 'node:crypto'
import {fileURLToPath} from 'node:url'
import {readFile,mkdir,writeFile,realpath,rename} from 'node:fs/promises'
import {join} from 'node:path'
import {newer} from './server-update.mjs'

const run=promisify(execFile)
const fail=message=>Object.assign(Error(message),{status:409})
const sha=bytes=>createHash('sha256').update(bytes).digest('hex')
const trustPath=fileURLToPath(new URL('./server-update.json',import.meta.url))
const script=fileURLToPath(new URL('./linux_update.py',import.meta.url))
const hosts=new Set(['github.com','release-assets.githubusercontent.com','objects.githubusercontent.com'])
async function download(url,max) {
  const signal=AbortSignal.timeout(180000)
  for(let redirect=0;redirect<5;redirect++) {
    if(url.protocol!=='https:' || url.port || url.username || url.password || !hosts.has(url.hostname)) break
    const reply=await fetch(url,{redirect:'manual',credentials:'omit',signal})
    if([301,302,303,307,308].includes(reply.status)) {
      await reply.body?.cancel()
      url=new URL(reply.headers.get('location'),url)
      continue
    }
    if(!reply.ok || Number(reply.headers.get('content-length'))>max) break
    const chunks=[]
    let size=0
    for await(const chunk of reply.body) {
      size+=chunk.length
      if(size>max) throw fail('更新文件过大。')
      chunks.push(chunk)
    }
    return Buffer.concat(chunks)
  }
  throw fail('未找到可验证的 Linux 更新。请确认已发布 Linux 签名更新源。')
}

export function validateLinuxUpdate(bytes,trust,current) {
  const envelope=JSON.parse(bytes)
  const data=Buffer.from(envelope.payload,'base64')
  if(!verify(null,data,trust.public_key,Buffer.from(envelope.signature,'base64'))) throw fail('更新签名无效。')
  const r=JSON.parse(data)
  if(r.schema!==1 || r.role!=='server' || r.platform!=='linux-amd64' || r.repository!==trust.repository ||
      !/^\d{1,5}\.\d{1,5}\.\d{1,5}$/.test(r.version) || !Number.isSafeInteger(r.bytes) || r.bytes<1 ||
      r.bytes>256*1024*1024 || !/^[a-f0-9]{64}$/.test(r.sha256)) throw fail('更新元数据与当前平台不符。')
  return {version:r.version,bytes:r.bytes,sha256:r.sha256,available:newer(r.version,current)}
}

export class LinuxUpdater {
  constructor(host) {this.host=host}
  async invoke(op,{version}) {
    const h=this.host
    const check=async (...args)=>{
      try {await run(h.python,['-I','-B',script,h.root,...args],{timeout:180000,windowsHide:true})}
      catch {throw fail('程序清单或升级包校验失败。请检查程序文件、备份和磁盘空间。')}
    }
    if(op==='verify') {
      await check('verify')
      return {message:'当前程序文件与安装清单一致。'}
    }
    const trust=JSON.parse(await readFile(trustPath,'utf8'))
    const base='https://github.com/'+trust.repository+'/releases/'
    if(op==='check') {
      this.offer=null
      const envelope=await download(new URL(base+'latest/download/linux-update.json'),16384).catch(e=>{
        if(e.status) throw e
        throw fail('无法访问 Linux 更新源。请检查网络与发布状态。')
      })
      this.offer=validateLinuxUpdate(envelope,trust,h.product.version)
      const {available,version}=this.offer
      return {available,version,message:available?'发现新版本 '+version:'当前已是最新版本。'}
    }
    const offer=this.offer
    if(!offer?.available || offer.version!==version) throw fail('请重新检查更新。')
    const folder=join(h.home,'linux-update')
    await mkdir(folder,{recursive:true,mode:0o700})
    if(await realpath(folder)!==folder) throw fail('更新目录无效。')
    const path=join(folder,offer.sha256+'.tar.gz')
    if(op==='download') {
      const name='Journey-Server-'+version+'-Linux-x64.tar.gz'
      const bytes=await download(new URL(base+'download/v'+version+'/'+name),offer.bytes)
      if(bytes.length!==offer.bytes || sha(bytes)!==offer.sha256) throw fail('压缩包摘要与签名记录不一致。')
      await writeFile(path+'.part',bytes,{flag:'wx',mode:0o600})
      await rename(path+'.part',path)
      await check('inspect',version,offer.sha256)
      offer.ready=true
      return {prepared:true,version,message:'版本 '+version+' 已下载并通过校验。请停服备份后再安装。'}
    }
    if(op!=='install' || !offer.ready) throw fail('请先验证更新文件。')
    await h.offline()
    if(h.stopFailed || !h.healthBackup || h.healthBackup.at < (h.lastStarted || 0))
      throw fail('请先确认服务正常关闭，在运行概览创建完整备份。')
    await check('install',version,offer.sha256)
    h.updating=true
    setTimeout(()=>process.emit('SIGTERM'),750)
    return {message:'新版本已安装，请重新启动管理服务。'}
  }
}
