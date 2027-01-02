import { setTimeout as delay } from 'node:timers/promises'

// Read the game-owned ban flag for every login. Never cache database handles
// or eligibility. A missing player, duplicate UID or nonzero ban must fail closed.
export async function accountIsActive(database, uid) {
  if (!Number.isSafeInteger(uid) || uid <= 0 || uid > 0xffffffff) throw Error('无效的账号 UID')
  const { DatabaseSync } = await import('node:sqlite')
  for (let attempt = 0; ; attempt++) {
    let db
    try {
      // SQLite must not wait for file locks on the management event loop.
      db = new DatabaseSync(database, { readOnly: true, timeout: 0 })
      db.exec('PRAGMA query_only=ON; PRAGMA trusted_schema=OFF')
      const rows = db.prepare('SELECT ban FROM of_user WHERE sdk_uid=? LIMIT 2').all(uid)
      return rows.length === 1 && rows[0].ban === 0
    } catch (err) {
      // A concurrent save may hold a short write lock. Retry only BUSY or
      // LOCKED, asynchronously, after closing the previous read connection.
      if (attempt >= 4 || ![5, 6].includes(err.errcode & 255)) throw err
    } finally {
      db?.close()
    }
    await delay(15 * (attempt + 1))
  }
}
