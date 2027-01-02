import test from 'node:test'
import assert from 'node:assert/strict'
import { mkdtemp, readFile, rm, stat, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import { accountIsActive } from '../desktop/account-status.mjs'

async function fixture(t) {
  const dir = await mkdtemp(join(tmpdir(), 'journey-eligibility-'))
  t.after(() => rm(dir, { recursive: true, force: true }))
  return join(dir, '用户 数据.db')
}

test('only an existing, unique and unbanned player can sign in, with no stale eligibility cache', async t => {
  const path = await fixture(t)
  const db = new DatabaseSync(path)
  try {
    db.exec(`CREATE TABLE of_user(sdk_uid INTEGER, ban INTEGER);
      INSERT INTO of_user VALUES(1,0),(2,1),(3,0),(3,0),(4,NULL),(4294967295,0)`)
    assert.equal(await accountIsActive(path,1),true)
    for (const uid of [2,3,4,5]) assert.equal(await accountIsActive(path,uid),false)
    for (const uid of [0,-1,1.2,2**32,'1',NaN]) await assert.rejects(accountIsActive(path,uid))
    db.exec('UPDATE of_user SET ban=1 WHERE sdk_uid=1')
    assert.equal(await accountIsActive(path,1),false)
    db.exec('DELETE FROM of_user WHERE sdk_uid=1')
    assert.equal(await accountIsActive(path,1),false)
  } finally { db.close() }
  const before = await readFile(path)
  assert.equal(await accountIsActive(path,0xffffffff),true)
  assert.deepEqual(await readFile(path),before)
})

test('unavailable, malformed and absent databases fail closed without creating a replacement', async t => {
  const path = await fixture(t)
  await assert.rejects(accountIsActive(path,1))
  await assert.rejects(stat(path),{code:'ENOENT'})
  await writeFile(path,'invalid')
  await assert.rejects(accountIsActive(path,1))
  assert.equal(await readFile(path,'utf8'),'invalid')
})

test('a save lock allows timers to run, then retries against the committed ban state', async t => {
  const path = await fixture(t)
  const db = new DatabaseSync(path)
  try {
    db.exec('CREATE TABLE of_user(sdk_uid INTEGER, ban INTEGER); INSERT INTO of_user VALUES(1,0)')
    db.exec('BEGIN EXCLUSIVE; UPDATE of_user SET ban=1')
    const pending = accountIsActive(path,1)
    const unblock = setTimeout(() => db.exec('COMMIT'),10)
    try { assert.equal(await pending,false) } finally { clearTimeout(unblock) }
    db.exec('BEGIN EXCLUSIVE')
    await assert.rejects(accountIsActive(path,1))
    db.exec('ROLLBACK')
  } finally { db.close() }
})
