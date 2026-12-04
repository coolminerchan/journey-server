import { mkdtemp, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

export class ActivityManager {
  constructor({ instance, invoke }) { this.instance = instance; this.invoke = invoke }
  async catalog(uid) {
    const instance = await this.instance(uid)
    return this.invoke(instance, ['activity-manage', 'catalog', '--config', join(instance.workingDirectory, 'config.json')])
  }
  async apply(uid, policy, digest) {
    if (!policy || !/^[a-f0-9]{64}$/.test(digest || '')) throw new Error('请先加载当前档期')
    const instance = await this.instance(uid), folder = await mkdtemp(join(tmpdir(), 'journey-activity-'))
    try {
      const input = join(folder, 'policy.json')
      await writeFile(input, JSON.stringify(policy), { mode: 0o600 })
      return await this.invoke(instance, ['activity-manage', 'apply', '--config', join(instance.workingDirectory, 'config.json'), '--policy-file', input, '--expected-sha', digest])
    } finally { await rm(folder, { recursive: true, force: true }) }
  }
}
