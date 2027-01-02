import { cpus, freemem, totalmem } from 'node:os'
import { statfs } from 'node:fs/promises'
import { performance } from 'node:perf_hooks'

function ticks() {
  let total=0, idle=0
  for (const {times} of cpus()) {
    total+=times.user+times.nice+times.sys+times.idle+times.irq
    idle+=times.idle
  }
  return {total,idle}
}

// Fixed, non-sensitive event descriptions only. Never relay process output,
// registration payloads, file names, credentials or command arguments.
export class HostMetrics {
  constructor() {
    this.events = []
    this.previous = ticks()
    this.log('管理服务已就绪')
  }
  log(message,level='info') {
    this.events.push({time:Date.now(),level,message})
    if(this.events.length>60) this.events.shift()
  }
  start() { this.since = performance.now(); this.log('游戏服务正在启动') }
  stop(failed) {
    this.since = undefined
    this.log(failed?'服务异常退出，请检查保存结果。':'游戏服务已停止',failed?'error':'info')
  }
  async sample(path,online,transport,capacity) {
    const fs = await statfs(path)
    const current=ticks(), last=this.previous
    const diff=current.total-last.total
    if(diff>0) {
      this.cpu=Math.max(0,Math.min(100,Math.round(1000*(1-(current.idle-last.idle)/diff))/10))
      this.previous=current
    }
    const memoryTotal=totalmem()
    return {cpu:this.cpu ?? 0,memoryTotal,memoryUsed:memoryTotal-freemem(),diskTotal:fs.blocks*fs.bsize,
      diskFree:fs.bavail*fs.bsize,uptime:this.since===undefined?0:Math.floor((performance.now()-this.since)/1000),
      online:online.available?online.count:online.status==='stopped'?0:null,active:transport?.active??0,
      capacity:transport?.capacity||capacity||64,waiting:transport?.waiting??0,events:this.events.slice()}
  }
}
