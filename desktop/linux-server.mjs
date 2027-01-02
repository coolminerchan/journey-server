import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { LinuxHost } from './linux-host.mjs'

process.umask(0o077)
const modes = new Map([[undefined,'run'],['--init','init'],['--check','check'],['--init-admin','admin'],['--rotate-admin','rotate']])
const mode = modes.get(process.argv[2])
if (!mode || process.argv.length > 3) {
  console.error('Usage: ./start.sh [--init | --init-admin | --check | --rotate-admin]')
  process.exit(2)
}
const host = new LinuxHost(fileURLToPath(new URL('../../',import.meta.url)))
try {
  const info = await host.prepare(mode)
  if (mode === 'admin') {
    if (process.stdin.isTTY) throw Error('Pipe administrator JSON to stdin. See docs/linux.md.')
    let input
    try { input = JSON.parse(readFileSync(0,'utf8')) } catch { throw Error('Invalid input. See docs/linux.md.') }
    await host.remote.adminAuth.create(input?.username,input?.password)
    console.log('Administrator account initialized.')
  } else if (mode === 'run') {
    let stopping = false
    const stop = async () => {
      if (stopping) return
      stopping = true
      try { await host.close() } catch { console.error('Shutdown incomplete. Check saves.'); process.exitCode = 1 }
    }
    process.on('SIGINT',stop)
    process.on('SIGTERM',stop)
    console.log('Management',info.localAdminUrl,'\nRegistration',info.localRegisterUrl)
  } else if (info.key) {
    console.log('Store the following administrator key privately. It is shown only once.\n'+info.key)
  } else {
    console.log('Instance and channel checks passed. Existing credentials unchanged.')
  }
} catch (e) {
  console.error(e.code === 'EADDRINUSE' ? 'Listener already occupied.' :
    e.cmd ? 'A host component failed. Check dependencies and instance files.' : e.message)
  await host.close().catch(()=>{})
  process.exitCode = 1
}
