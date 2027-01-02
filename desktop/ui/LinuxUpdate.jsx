import React, {useState} from 'react'
import { ShieldCheck, RefreshCw, Download, PackageCheck } from 'lucide-react'

export default function LinuxUpdate() {
  const [state,set] = useState(null)
  const [busy,lock] = useState('')
  const [note,notice] = useState('')
  const perform = async name => {
    if (busy) return
    if (name === 'install' && !window.confirm('请确认已停服并完成私有备份。将替换程序文件并退出管理服务，需重新启动服务后登录。继续吗？')) return
    lock(name)
    notice('')
    try {
      const result = await window.desktop.act('linux-update-'+name,{version:state?.version})
      if (result.error) throw Error(result.error)
      set(result.value)
      notice(result.value.message)
    } catch(e) { notice(e.message) } finally { lock('') }
  }
  return <section className="card">
    <div className="card-head"><div className="card-icon"><PackageCheck size={20}/></div>
      <div><h2>Linux 服务端更新</h2><p>仅接受本项目签名的 Linux x86-64 整包。实例和管理数据独立保留。</p></div>
    </div>
    <div className="actions">
      <button className="button secondary" disabled={!!busy} onClick={()=>perform('verify')}><ShieldCheck size={16}/>核验当前程序</button>
      <button className="button primary" disabled={!!busy} onClick={()=>perform('check')}><RefreshCw size={16}/>检查更新</button>
      <button className="button secondary" disabled={!!busy || !state?.available} onClick={()=>perform('download')}><Download size={16}/>下载并验证</button>
      <button className="button secondary" disabled={!!busy || !state?.prepared} onClick={()=>perform('install')}>停服后安装</button>
    </div>
    <p role="status">{busy?'正在处理，请稍候…':note || '首次使用请先核验当前程序。安装前请在运行概览停服并完成实例备份。'}</p>
    <p>安装成功后管理进程将退出，请通过 systemd 或 ./start.sh 重新启动。更换版本之前请保留原始压缩包。</p>
  </section>
}
