// Offline Linux release signing. Keep the Ed25519 private key outside the
// distribution and the checkout. Only linux-update.json is published.
import { execFile } from 'node:child_process'
import { createHash, createPrivateKey, createPublicKey, sign, verify } from 'node:crypto'
import { createReadStream } from 'node:fs'
import { lstat, readFile, realpath, writeFile } from 'node:fs/promises'
import { basename, dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'

const desktop = fileURLToPath(new URL('../desktop/', import.meta.url))
const config = async name => JSON.parse(await readFile(join(desktop, name), 'utf8'))

async function regular(path, maximum) {
  const info = await lstat(path)
  if (!info.isFile() || info.size < 1 || info.size > maximum || await realpath(path) !== path)
    throw Error('Expected an ordinary nonempty file within the size limit')
  return info.size
}

async function publish(archive, keyPath) {
  const { version, role } = await config('product.json')
  const { repository, public_key } = await config('server-update.json')
  if (role !== 'server' || !/^\d{1,5}\.\d{1,5}\.\d{1,5}$/.test(version) ||
      basename(archive) !== 'Journey-Server-' + version + '-Linux-x64.tar.gz' ||
      !/^[\w.-]+\/[\w.-]+$/.test(repository))
    throw Error('Unexpected Linux package name or product metadata')

  const bytes = await regular(archive, 256 * 1024 * 1024)
  const hash = createHash('sha256')
  for await (const chunk of createReadStream(archive)) hash.update(chunk)
  const sha256 = hash.digest('hex')
  const python = process.env.TEST_PYTHON || process.env.JOURNEY_PYTHON || (process.platform === 'win32' ? 'python' : 'python3')
  await promisify(execFile)(python, ['-I', '-B', join(desktop, 'linux_update.py'), archive, 'validate', version, sha256],
    { windowsHide:true, timeout:180000 }).catch(() => {
    throw Error('Linux archive validation failed. Check the package and Python 3.11 or later.')
  })

  const payload = Buffer.from(JSON.stringify({ schema:1, role, platform:'linux-amd64', repository, version, bytes, sha256 }))
  const trusted = createPublicKey(public_key)
  await regular(keyPath, 65536)
  const pem = await readFile(keyPath)
  let issuer
  try { issuer = createPrivateKey(pem) } finally { pem.fill(0) }
  if (trusted.asymmetricKeyType !== 'ed25519' || issuer.asymmetricKeyType !== 'ed25519')
    throw Error('Expected an Ed25519 signing identity')
  const signature = sign(null, payload, issuer)
  if (!verify(null,payload,trusted,signature)) throw Error('Signing identity differs from the installed server trust')
  const envelope = { payload:payload.toString('base64'), signature:signature.toString('base64') }
  await writeFile(join(dirname(archive),'linux-update.json'), JSON.stringify(envelope,null,2)+'\n',
    { flag:'wx', mode:0o644, flush:true })
}

const args = process.argv.slice(2)
if (args.length !== 2 || args.some(arg => !arg)) {
  console.error('Usage: node scripts/sign-linux.mjs <Journey-Server-version-Linux-x64.tar.gz> <private-key-file>')
  process.exitCode = 2
} else {
  try {
    await publish(resolve(args[0]), resolve(args[1]))
    console.log('Created linux-update.json')
  } catch (error) {
    // Do not print the private key location, subprocess arguments or key data.
    console.error(error.code === 'EEXIST' ? 'linux-update.json already exists. Refusing to overwrite it.'
      : error.code ? 'Signing failed. Check the release files, key and file permissions.' : error.message)
    process.exitCode = 1
  }
}
