import { createHash } from 'node:crypto'
import { readFile, mkdir, writeFile } from 'node:fs/promises'
import { isIP } from 'node:net'
import { dirname, join, resolve } from 'node:path'

const versionPattern = /^\d{4}(?:-\d{2}){5}$/
import {channel as android,program,resource} from './android-channel.mjs'
const supported = new Set(['cn-pc', 'cn-bilibili-pc'])
export function assertClientVersion(inspected, config) {
  if (inspected.program_version !== config.client_version)
    throw new Error(`游戏程序版本不匹配：本机 ${inspected.program_version}，联机配置 ${config.client_version}；请向管理员确认版本`)
  if (!versionPattern.test(config.resource_version || '')) throw new Error('联机配置缺少资源版本，请管理员重新导出联机 Key')
  if (inspected.resource_version !== config.resource_version)
    throw new Error(`游戏资源版本不匹配：本机 ${inspected.resource_version}，联机配置 ${config.resource_version}；请管理员更新兼容配置和联机 Key`)
}
function endpoint(value, label) {
  let url
  try { url = new URL(value) } catch { throw new Error(label + '地址无效') }
  const local = url.hostname === '127.0.0.1'
  if (url.protocol !== 'https:' && !(url.protocol === 'http:' && local) || url.username || url.password || url.search || url.hash || url.pathname !== '/')
    throw new Error(label + '请使用 HTTPS 根地址；本机测试可使用回环 HTTP')
  return url.origin
}
function gateway(value) {
  if (typeof value !== 'string' || value.length > 260 || /[\s/@?#\\]/.test(value)) throw new Error('游戏网关地址无效')
  const match = /^(\[[\da-fA-F:]+\]|[a-zA-Z\d.-]+):([1-9]\d{0,4})$/.exec(value)
  if (!match || Number(match[2]) > 65535 || match[1].startsWith('[') && isIP(match[1].slice(1, -1)) !== 6) throw new Error('游戏网关需填写域名或 IP 和端口')
  return value
}
export function validateServerEndpoints(server) {
  return { name: String(server.name || '我的服务器').slice(0, 80), api: endpoint(server.api, '资源与会话'),
    dispatch: endpoint(server.dispatch, '游戏调度'), gateway: gateway(server.gateway) }
}
export function validateConnectionKey(value) {
  if (!value || value.format !== 'overfield.connection.v1') throw new Error('请选择完整的联机 Key，旧访问码请使用原来的连接方式')
  const { server, player, profiles } = value
  if (!server || !player || !Array.isArray(profiles) || !profiles.length || profiles.length > 2) throw new Error('联机 Key 缺少服务器或玩家信息')
  if (!Number.isInteger(player.uid) || player.uid < 1 || player.uid > 0xffffffff || !/^[A-Za-z0-9_-]{43}$/.test(player.access_code || '')) throw new Error('联机 Key 中的玩家身份或访问码无效')
  if (typeof server.public_key !== 'string' || !/^[A-Za-z0-9+/]{43}=$/.test(server.public_key) || Buffer.from(server.public_key, 'base64').length !== 32) throw new Error('联机 Key 的资源公钥无效')
  const isAndroid = profiles.some(row => row?.channel === android)
  if (isAndroid && (profiles.length !== 1 || profiles[0].manifest_path !== '/releases/cn-android/manifest.json' ||
        profiles[0].client_version !== program || profiles[0].resource_version !== resource)) throw Error('安卓 Key 必须单独签发，且版本须与当前安装包一致')
  const seen = new Set()
  const checked = profiles.map(profile => {
    if ((!isAndroid && !supported.has(profile?.channel)) || seen.has(profile.channel) || !versionPattern.test(profile.client_version) ||
      typeof profile.manifest_path !== 'string' || !/^\/(?:manifest\.json|releases\/(?:cn-pc|cn-bilibili-pc|cn-android)\/manifest\.json)$/.test(profile.manifest_path) ||
      profile.resource_version && !versionPattern.test(profile.resource_version)) throw new Error('联机 Key 中的渠道配置无效')
    if (!versionPattern.test(profile.resource_version || '')) throw new Error('此联机 Key 缺少渠道资源版本，请管理员重新导出')
    if (profile.manifest_path !== '/manifest.json' && !profile.manifest_path.includes('/' + profile.channel + '/')) throw new Error('联机 Key 的资源渠道不一致')
    seen.add(profile.channel)
    return { channel: profile.channel, client_version: profile.client_version, manifest_path: profile.manifest_path,
      ...(profile.resource_version ? { resource_version: profile.resource_version } : {}) }
  })
  if (value.tls_ca && (typeof value.tls_ca !== 'string' || value.tls_ca.length > 32768 || !/^-----BEGIN CERTIFICATE-----[\s\S]+-----END CERTIFICATE-----\s*$/.test(value.tls_ca))) throw new Error('联机 Key 中的证书无效')
  // Copy only declared data. Never preserve executable paths, commands, or args.
  return { format: value.format, server: { ...validateServerEndpoints(server), public_key: server.public_key },
    player: { uid: player.uid, name: String(player.name || '').slice(0, 80), access_code: player.access_code }, profiles: checked,
    ...(value.tls_ca ? { tls_ca: value.tls_ca } : {}) }
}
export async function readConnectionKey(path) {
  const handle = await import('node:fs/promises').then(fs => fs.open(path, 'r'))
  try {
    const stat = await handle.stat()
    if (!stat.isFile() || stat.size > 65536) throw new Error('联机 Key 文件无效或过大')
    return validateConnectionKey(JSON.parse((await handle.readFile('utf8')).replace(/^\uFEFF/, '')))
  } finally { await handle.close() }
}
export function connectionSummary(key) {
  return { serverName: key.server.name, api: key.server.api, dispatch: key.server.dispatch, gateway: key.server.gateway,
    uid: key.player.uid, name: key.player.name, channels: key.profiles.map(profile => profile.channel) }
}
export async function installConnectionKey(root, key, inspected) {
  key = validateConnectionKey(key)
  if (key.profiles[0].channel === android) throw Error('请使用 PC 版联机 Key')
  const channel = inspected ? inspected.sdk_layout === 'pcgamesdk' ? 'cn-bilibili-pc' : 'cn-pc' : key.profiles[0].channel
  const profile = key.profiles.find(item => item.channel === channel)
  if (!profile) throw new Error('此联机 Key 不支持当前游戏渠道，请向管理员取得对应版本')
  const identity = createHash('sha256').update(JSON.stringify(key)).digest('hex')
  const folder = join(root, identity)
  await mkdir(folder, { recursive: true })
  await writeFile(join(folder, 'connection.key'), JSON.stringify(key), { mode: 0o600 })
  await writeFile(join(folder, 'signing.pub'), key.server.public_key + '\n', { mode: 0o600 })
  await writeFile(join(folder, 'access.key'), key.player.access_code + '\n', { mode: 0o600 })
  if (key.tls_ca) await writeFile(join(folder, 'server-ca.pem'), key.tls_ca, { mode: 0o600 })
  const config = { expected_uid: key.player.uid, manifest_url: key.server.api + profile.manifest_path, session_url: key.server.api + '/api/session',
    game_gateway: key.server.gateway, public_key: join(folder, 'signing.pub'), channel: profile.channel, client_version: profile.client_version,
    install_dir: join(folder, 'installed'), dispatch_url: key.server.dispatch, ...(profile.resource_version ? { resource_version: profile.resource_version } : {}),
    ...(key.tls_ca ? { tls_ca: join(folder, 'server-ca.pem') } : {}) }
  await writeFile(join(folder, 'client.json'), JSON.stringify(config, null, 2), { mode: 0o600 })
  return { config: join(folder, 'client.json'), credential: join(folder, 'access.key'), key: join(folder, 'connection.key'), summary: connectionSummary(key) }
}
export async function serverProfiles(configPath, platform = 'pc') {
  if (!['pc','android'].includes(platform)) throw Error('无效的客户端平台')
  const config = JSON.parse((await readFile(configPath, 'utf8')).replace(/^\uFEFF/, '')), base = dirname(configPath)
  const profiles = []
  for (const [channel, path] of [['', config.pack_dir], ...Object.entries(config.pack_channels || {})]) {
    // A missing or disabled mobile channel must not block PC Key exports.
    if ((channel === android) !== (platform === 'android')) continue
    const envelope = JSON.parse(await readFile(join(resolve(base, path), 'manifest.json'), 'utf8'))
    const manifest = envelope.manifest || envelope
    if (platform === 'android') {
      if (manifest.channel !== android || manifest.client_version !== program) throw Error('安卓渠道的签名清单与目标版本不符')
    } else if (!supported.has(manifest.channel)) continue
    if (channel && channel !== manifest.channel) throw new Error('资源包渠道与服务配置不一致')
    profiles.push({ channel: manifest.channel, client_version: manifest.client_version,
      manifest_path: channel ? `/releases/${channel}/manifest.json` : '/manifest.json' })
  }
  if (config.lolo?.working_directory) {
    try {
      const working = resolve(base, config.lolo.working_directory), native = JSON.parse((await readFile(join(working, 'config.json'), 'utf8')).replace(/^\uFEFF/, ''))
      const versions = JSON.parse((await readFile(join(resolve(working, native.Resources.DataPath), 'ClientVersion.json'), 'utf8')).replace(/^\uFEFF/,''))
      for (const profile of profiles) {
        const mapping = versions.VersionMap?.[profile.client_version]
        if (platform === 'android' && mapping !== program + '_' + resource) continue
        const mappedResource = mapping?.split('_')[1]
        if (versionPattern.test(mappedResource || '')) profile.resource_version = mappedResource
      }
    } catch {}
  }
  if (!profiles.length || profiles.some(profile => !profile.resource_version))
    throw new Error('服务端缺少对应渠道的资源版本映射，请更新 ClientVersion.json 后导出 Key')
  return profiles
}
export async function credentialMatches(accountsPath, uid, credential) {
  const accounts = JSON.parse(await readFile(accountsPath, 'utf8'))
  if (!/^[A-Za-z0-9_-]{43}$/.test(credential || '')) return false
  const raw = Buffer.from(credential, 'base64url')
  if (raw.length !== 32 || raw.toString('base64url') !== credential) return false
  const digest = createHash('sha256').update(raw).digest('hex')
  return accounts.some(item => item.uid === uid && item.invite_sha256 === digest)
}
