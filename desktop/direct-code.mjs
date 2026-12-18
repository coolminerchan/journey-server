// Portable copy/paste syntax. Route bytes and check bytes are not secret.
// Only the account's random capability grants access. Never log the code.
import { createHash } from 'node:crypto'
import { isIP } from 'node:net'

const letters = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz'
const dns = '0123456789abcdefghijklmnopqrstuvwxyz-.'
const bad = () => Error('连接码有误，请完整复制并保留大小写')
export const sha = bytes => createHash('sha256').update(bytes).digest()
export const access = text => sha('journey.direct.1\0'+text)
function encode(n,abc) {
  const base=BigInt(abc.length)
  let s=''
  for (;n;n/=base) s=abc[Number(n%base)]+s
  return s
}
function read(s,abc,value=0n) {
  for (const c of s) {
    const i=abc.indexOf(c)
    if (i<0) throw bad()
    value=value*BigInt(abc.length)+BigInt(i)
  }
  return value
}
function bytes(n) {
  const hex=n.toString(16)
  return Buffer.from((hex.length%2?'0':'')+hex,'hex')
}
const number = b => BigInt('0x'+b.toString('hex'))
const isDNS = s => s.length<=253 && s.split('.').every(part=>/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(part))
function ipv6(host) {
  const [l,r] = host.split('::')
  const left=l?l.split(':'):[], right=r?r.split(':'):[]
  const all=[...left,...Array(8-left.length-right.length).fill('0'),...right]
  return Buffer.from(all.map(n=>n.padStart(4,'0')).join(''),'hex')
}
export function encodeCode(api,secret) {
  const u=new URL(api)
  if (api!==u.origin || !Buffer.isBuffer(secret) || secret.length!==12 || u.port==='0') throw bad()
  let type,host
  if(u.protocol==='http:' && u.hostname==='127.0.0.1') {type=2;host=Buffer.alloc(0)}
  else if(u.protocol !=='https:') throw bad()
  else if(isIP(u.hostname)===4) {type=1; host=Buffer.from(u.hostname.split('.').map(Number))}
  else if(u.hostname.startsWith('[') && isIP(u.hostname.slice(1,-1))===6) {type=3;host=ipv6(u.hostname.slice(1,-1))}
  else {
    if (!isDNS(u.hostname)) throw bad()
    type=0;host=bytes(read(u.hostname,dns,1n))
  }
  const header=Buffer.alloc(u.port?3:1)
  header[0]=0x10|type|(u.port?4:0)
  if(u.port)header.writeUInt16BE(Number(u.port),1)
  const data=Buffer.concat([header,host,secret])
  return 'J'+encode(number(Buffer.concat([data,sha(data).subarray(0,2)])),letters)
}
export function decodeCode(raw) {
  if (typeof raw!=='string' || raw.length>400) throw bad()
  const text=raw.trim()
  if(!/^J[A-Za-z0-9]{19,290}$/.test(text) || text[1]==='0') throw bad()
  const all=bytes(read(text.slice(1),letters)),data=all.subarray(0,-2)
  if(data.length<13 || (data[0]&0xf8)!==0x10 || !sha(data).subarray(0,2).equals(all.subarray(-2))) throw bad()
  const type=data[0]&3, port=(data[0]&4)?data.readUInt16BE(1):null
  const h=data.subarray(port===null?1:3,-12)
  let host
  if(type===0 && h.length>0) {
    const full=encode(number(h),dns)
    if(full[0]!=='1'||!isDNS(full.slice(1)))throw bad()
    host=full.slice(1)
  }else if(type===1 && h.length===4)host=Array.from(h).join('.')
  else if(type===2 && h.length===0)host='127.0.0.1'
  else if(type===3 && h.length===16)host='['+h.toString('hex').match(/..../g).join(':')+']'
  else throw bad()
  if(port===0)throw bad()
  try {
    const origin=new URL((type===2?'http://':'https://')+host+(port?':'+port:'')).origin
    if(encodeCode(origin,data.subarray(-12))!==text)throw bad()
    return {origin,credential:access(text).toString('base64url')}
  } catch {throw bad()}
}
