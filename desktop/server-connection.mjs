import { createHash, randomUUID } from 'node:crypto'
import { mkdir, open, readFile, unlink, writeFile } from 'node:fs/promises'
import { dirname, join, resolve } from 'node:path'
import { credentialMatches, serverProfiles, validateConnectionKey, validateServerEndpoints } from './connection-key.mjs'

import { channel as android, verifyAndroidPack } from './android-channel.mjs'
const json = async path => JSON.parse((await readFile(path, 'utf8')).replace(/^\uFEFF/, ''))
const optional = async path => { try { return await readFile(path, 'utf8') } catch (error) { if (error.code === 'ENOENT') return ''; throw error } }
const usableHost = host => typeof host === 'string' && host && !['0.0.0.0', '::', '[::]'].includes(host)
const address = (host, port) => (host.includes(':') && !host.startsWith('[') ? '[' + host + ']' : host) + ':' + port

export async function serverEndpoints(configPath, saved) {
  let values = saved
  if (!values) {
    const config = await json(configPath)
    const native = config.lolo?.working_directory ? await json(resolve(dirname(configPath), config.lolo.working_directory, 'config.json')) : {}
    const http = native.HttpNet || {}, gate = native.GateWay || {}
    if (!usableHost(http.InnerIp) || !usableHost(gate.OuterIp) || !config.listen || /^(?:0\.0\.0\.0|\[::\]):/.test(config.listen))
      throw new Error('请先在服务器连接地址中保存玩家可访问的 IP 或域名')
    values = { name: '我的服务器', api: (config.tls_cert ? 'https://' : 'http://') + config.listen,
      dispatch: (http.Tls ? 'https://' : 'http://') + address(http.InnerIp, http.Tls ? http.HttpsPort : http.InnerPort),
      gateway: address(gate.OuterIp, gate.OuterPort) }
  }
  return validateServerEndpoints(values)
}

export async function preparePlayerKey(configPath, publicKeyPath, savedEndpoints, platform = 'pc') {
  if (!publicKeyPath) throw new Error('请先选择资源签名公钥')
  const config = await json(configPath)
  const endpoints = await serverEndpoints(configPath, savedEndpoints)
  const publicKey = (await readFile(publicKeyPath, 'utf8')).trim()
  if (platform === 'android') {
    const directory = config.pack_channels?.[android]
    if (!directory) throw Error('请先停服并启用安卓渠道')
    await verifyAndroidPack(resolve(dirname(configPath), directory), publicKey)
  }
  const profiles = await serverProfiles(configPath, platform)
  const candidate = validateConnectionKey({ format: 'overfield.connection.v1', server: { ...endpoints, public_key: publicKey },
    player: { uid: 1, access_code: 'a'.repeat(43) }, profiles })
  return { accountsPath: resolve(dirname(configPath), config.accounts || 'accounts.json'), candidate }
}

export class PlayerKeys {
  constructor({ root, createAccount }) { this.root = root; this.createAccount = createAccount }
  directory(accountsPath) { return join(this.root, createHash('sha256').update(accountsPath).digest('hex')) }
  exportDirectory(accountsPath) { return join(this.directory(accountsPath), '联机Key') }
  async issue(prepared, { uid, name = '', credential = '', path, codeOnly = false } = {}) {
    uid = String(uid)
    if (!/^[1-9]\d{0,9}$/.test(uid) || Number(uid) > 0xffffffff) throw new Error('请输入有效的玩家 UID')
    const { accountsPath, candidate } = prepared
    const accounts = JSON.parse(await optional(accountsPath) || '[]')
    const existing = accounts.some(account => account.uid === Number(uid))
    const folder = this.directory(accountsPath), cache = join(folder, 'credentials', uid + '.secret')
    const cached = (await optional(cache) || await optional(join(folder, uid + '.key'))).trim()
    if (existing) {
      if (cached && await credentialMatches(accountsPath, Number(uid), cached)) credential = cached
      if (!credential || !await credentialMatches(accountsPath, Number(uid), credential)) {
        const error = new Error('该 UID 已有访问码，请在“导出玩家联机 Key”中选择原访问码；账号已保留')
        error.code = 'EXISTING_CREDENTIAL_REQUIRED'; throw error
      }
    }
    await mkdir(dirname(cache), { recursive: true })
    if (!codeOnly) await mkdir(this.exportDirectory(accountsPath), { recursive: true })
    const prefix = candidate.profiles[0].channel === android ? '安卓联机-' : '联机-'
    const output = path || join(this.exportDirectory(accountsPath), prefix + uid + '-' + randomUUID().slice(0, 8) + '.key')
    const handle = codeOnly ? null : await open(output, 'wx', 0o600)
    let completed = false
    try {
      if (!existing) {
        credential = (await this.createAccount(accountsPath, uid)).trim()
        // Save the one-time code immediately; later export errors must not lose it.
        await writeFile(cache, credential + '\n', { mode: 0o600 })
      }
      if (!await credentialMatches(accountsPath, Number(uid), credential)) throw new Error('访问码与本服账号不匹配，未生成联机 Key')
      const key = validateConnectionKey({ ...candidate, player: { uid: Number(uid), name, access_code: credential } })
      if (codeOnly) return {uid:key.player.uid, name:key.player.name}
      await handle.writeFile(JSON.stringify(key, null, 2), 'utf8')
      await handle.sync()
      completed = true
      if (existing && credential !== cached) await writeFile(cache, credential + '\n', { mode: 0o600 })
      return { path: output, uid: Number(uid), name: key.player.name, existing, api: key.server.api }
    } finally {
      await handle?.close()
      if (handle && !completed) await unlink(output).catch(() => {})
    }
  }
}
