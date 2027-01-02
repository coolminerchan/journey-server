import { createHmac, randomBytes, scrypt, timingSafeEqual } from 'node:crypto'
import { promisify } from 'node:util'

const derive = promisify(scrypt)
// v1 uses ~32 MiB per job. Neither the stored row nor an HTTP request may
// select the work factor. Bound the total across all instances in this process.
const options = { N: 32768, r: 8, p: 3, maxmem: 64 * 1024 * 1024 }
const dummySalt = randomBytes(16)
const dummyHash = randomBytes(32)
let pending = 0

export function validUsername(value) {
  return typeof value === 'string' && /^[A-Za-z0-9_]{3,24}$/.test(value)
}

export function validPassword(value) {
  if (typeof value !== 'string' || value.length > 144 || !value.isWellFormed()) return false
  const length = [...value].length
  return length >= 8 && length <= 72 && /\S/u.test(value)
}

async function compute(password, salt, run) {
  if (pending >= 2) throw Object.assign(new Error('账号服务繁忙，请稍后重试'), { status: 429 })
  const input = Buffer.from(password, 'utf8')
  pending++
  let output
  try {
    output = await derive(input, salt, 64, options)
    return run(output.subarray(0, 32), output.subarray(32))
  } finally {
    pending--
    input.fill(0)
    output?.fill(0)
  }
}

// Persist only the first half as a verifier. The independent second half
// regenerates the same gateway secret on login without storing a reusable Key.
function gatewayCredential(key, { id, uid }) {
  return createHmac('sha256', key).update('journey.account.v1\0' + id + ':' + uid).digest('base64url')
}

export async function createPassword(password, row) {
  if (!validPassword(password)) throw new Error('密码格式有误')
  const salt = randomBytes(16)
  return compute(password, salt, (hash, key) => ({
    passwordHash: { scheme: 'scrypt-v1', salt: salt.toString('base64url'), hash: hash.toString('base64url') },
    credential: gatewayCredential(key, row)
  }))
}

function decode(value, size) {
  if (typeof value !== 'string' || value.length !== Math.ceil(size * 4 / 3)) return null
  const bytes = Buffer.from(value, 'base64url')
  return bytes.length === size && bytes.toString('base64url') === value ? bytes : null
}

export async function checkPassword(password, row) {
  if (!validPassword(password)) return null
  const saved = row?.passwordHash
  const hash = decode(saved?.hash, 32)
  const salt = decode(saved?.salt, 16)
  // Unknown, legacy and malformed records incur the same password work.
  return compute(password, salt ?? dummySalt, (actual, key) => {
    if (!timingSafeEqual(actual, hash ?? dummyHash) || !salt || !hash || saved.scheme !== 'scrypt-v1') return null
    return gatewayCredential(key, row)
  })
}
