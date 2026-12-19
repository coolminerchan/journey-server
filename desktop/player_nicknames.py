"""Read only login UIDs and saved character names from a Journey SQLite instance."""
from contextlib import closing
import json
from pathlib import Path
import sqlite3
import sys
import time


def read_names(path):
    if not path.is_file():
        raise ValueError()
    uri = path.as_uri() + "?mode=ro&cache=private"
    # A closed, checkpointed WAL file can otherwise acquire new -wal and -shm
    # files on the first read. Live WAL readers must see committed WAL frames.
    wal = Path(str(path) + "-wal")
    shm = Path(str(path) + "-shm")
    with path.open("rb") as stream:
        wal_mode = stream.read(20)[18:20] == b"\x02\x02"
    closed_wal = wal_mode and not wal.exists() and not shm.exists()
    if closed_wal:
        before = path.stat()
        uri += "&immutable=1"
    elif wal_mode and not (shm.is_file() and wal.is_file()):
        raise ValueError()

    deadline = time.monotonic() + 2.5
    with closing(sqlite3.connect(uri, uri=True, timeout=1.2)) as db:
        db.execute("PRAGMA query_only=ON")
        db.execute("PRAGMA trusted_schema=OFF")
        db.execute("PRAGMA temp_store=MEMORY")
        db.set_progress_handler(lambda: time.monotonic() > deadline, 10000)
        db.execute("BEGIN")
        tables = db.execute("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('of_user','of_game_basic')").fetchone()[0]
        if tables != 2:
            raise ValueError()
        result = []
        # Use the login UID for lookup, never the internal character ID.
        for uid, name in db.execute("""
            SELECT u.sdk_uid, substr(coalesce(b.nick_name,''),1,161)
              FROM of_user AS u JOIN of_game_basic AS b ON b.user_id=u.user_id
             WHERE u.sdk_uid > 0
             LIMIT 10001
        """):
            if not isinstance(uid, int) or not 1 <= uid <= 0xffffffff or len(result) >= 10000:
                raise ValueError()
            if not isinstance(name, str) or len(name) > 80:
                raise ValueError()
            result.append((uid, name))
    if closed_wal:
        after = path.stat()
        if wal.exists() or shm.exists() or (before.st_ino, before.st_mtime_ns, before.st_size) != (after.st_ino, after.st_mtime_ns, after.st_size):
            raise ValueError()
    return result


if __name__ == "__main__":
    try:
        snapshot = read_names(Path(sys.argv[1]))
        sys.stdout.write(json.dumps(snapshot, ensure_ascii=False, separators=(",", ":")))
    except Exception:
        # No filenames, names or database diagnostics on failure.
        sys.exit(1)
