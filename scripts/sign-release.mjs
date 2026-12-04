import { createHash, sign, verify } from 'node:crypto'
import { createReadStream } from 'node:fs'
import { readFile, stat, writeFile } from 'node:fs/promises'
import { basename, dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const [archive, privateKeyFile] = process.argv.slice(2)
if (!archive || !privateKeyFile) throw Error('Usage: node scripts/sign-release.mjs <package.zip> <private-key-file>')
const desktop = fileURLToPath(new URL('../desktop/', import.meta.url))
const trust = JSON.parse(await readFile(join(desktop,'server-update.json'),'utf8'))
const product = JSON.parse(await readFile(join(desktop,'product.json'),'utf8'))
const {version,role} = product
if (role !== 'server' || !/^\d+\.\d+\.\d+$/.test(version) || basename(archive)!=='miaomiao-Journey-Server-'+version+'-Windows-x64.zip') throw Error('Unexpected server package')
const hash=createHash('sha256')
for await (const chunk of createReadStream(archive)) hash.update(chunk)
const inventory=await readFile(join(dirname(archive),'Journey-Server-'+version+'-Windows-x64','app-files.json'))
const target_manifest_sha256=createHash('sha256').update(inventory).digest('hex')
const payload=Buffer.from(JSON.stringify({schema:1,role,version,repository:trust.repository,bytes:(await stat(archive)).size,sha256:hash.digest('hex'),target_manifest_sha256,url:'https://github.com/'+trust.repository+'/releases/download/v'+version+'/'+basename(archive)}))
const signature=sign(null,payload,await readFile(privateKeyFile))
if (!verify(null,payload,trust.public_key,signature)) throw Error('Signing identity differs from the installed server trust')
await writeFile(join(dirname(archive),'server-update.json'),JSON.stringify({payload:payload.toString('base64'),signature:signature.toString('base64')},null,2)+'\n',{flag:'wx'})

