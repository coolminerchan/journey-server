"""Initialize a local Lolo account's missing nickname before first game entry."""

import argparse
from contextlib import closing
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import sqlite3
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from save_snapshot import snapshot_database


def initialize(database, sdk_uid, nickname):
    if not 1 <= sdk_uid <= 0xffffffff or not nickname.strip():
        raise ValueError("Provide a nonzero uint32 UID and a nonempty nickname")
    database = database.resolve()
    uri = database.as_uri() + "?mode=rw"
    with closing(sqlite3.connect(uri, uri=True, timeout=5)) as db:
        row = db.execute(
            "SELECT b.nick_name FROM of_user u LEFT JOIN of_game_basic b ON u.user_id=b.user_id WHERE u.sdk_uid=?",
            (sdk_uid,),
        ).fetchone()
        if row and row[0]:
            return {"uid": sdk_uid, "changed": False}

    now = datetime.now(timezone.utc)
    backup = database.parent / ("before-player-init-" + now.strftime("%Y%m%d-%H%M%S-%f") + ".db")
    snapshot_database(database, backup)
    with closing(sqlite3.connect(uri, uri=True, timeout=5)) as db, db:
        db.execute("BEGIN IMMEDIATE")
        row = db.execute("SELECT user_id FROM of_user WHERE sdk_uid=?", (sdk_uid,)).fetchone()
        if row:
            user_id = row[0]
        else:
            last_id = db.execute("SELECT COALESCE(MAX(user_id), 0) FROM of_user").fetchone()[0]
            user_id = max(1000000, last_id + 1)
            if user_id > 0xffffffff:
                raise ValueError("No uint32 game user ID is available")
            db.execute("INSERT INTO of_user(user_id,sdk_uid,ban) VALUES(?,?,0)", (user_id, sdk_uid))
        stamp = now.isoformat()
        db.execute(
            """INSERT INTO of_game_basic(user_id,nick_name,created_at,updated_at)
               VALUES(?,?,?,?)
               ON CONFLICT(user_id) DO UPDATE SET nick_name=excluded.nick_name,updated_at=excluded.updated_at
               WHERE of_game_basic.nick_name IS NULL OR of_game_basic.nick_name=''""",
            (user_id, nickname.strip(), stamp, stamp),
        )
    return {"uid": sdk_uid, "changed": True, "backup": str(backup)}


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--database", type=Path, required=True)
    cli.add_argument("--sdk-uid", type=int, required=True)
    cli.add_argument("--name", required=True)
    cli.add_argument("--registration-id")
    args = cli.parse_args()
    try:
        if args.registration_id:
            result = register(args.database, args.sdk_uid, args.name, args.registration_id)
        else:
            result = initialize(args.database, args.sdk_uid, args.name)
        print(json.dumps(result, ensure_ascii=False))
    except (OSError, sqlite3.Error, ValueError) as error:
        cli.error(str(error))


def register(database, sdk_uid, nickname, registration_id):
    if not (1 <= sdk_uid <= 0xffffffff and 1 <= len(nickname) <= 24
            and re.fullmatch(r"[0-9a-f]{32}", registration_id)):
        raise ValueError("Invalid online registration fields")
    uri = database.resolve().as_uri() + "?mode=rw"
    with closing(sqlite3.connect(uri, uri=True, timeout=5)) as db, db:
        db.execute("BEGIN IMMEDIATE")
        db.execute("""CREATE TABLE IF NOT EXISTS web_registration_receipt (
            registration_id TEXT PRIMARY KEY,
            sdk_uid INTEGER NOT NULL UNIQUE
        )""")
        receipt = db.execute("SELECT sdk_uid FROM web_registration_receipt WHERE registration_id=?",
                             (registration_id,)).fetchone()
        if receipt is not None:
            if receipt[0] != sdk_uid:
                raise ValueError("Registration receipt belongs to a different account")
            if db.execute("SELECT ban FROM of_user WHERE sdk_uid=? LIMIT 2", (sdk_uid,)).fetchall() != [(0,)]:
                raise ValueError("Registration receipt refers to an unavailable account")
            return {"uid": sdk_uid, "changed": False}
        if db.execute("SELECT 1 FROM of_user WHERE sdk_uid=?", (sdk_uid,)).fetchone():
            raise ValueError("The reserved SDK UID already belongs to an existing account")
        last_id = db.execute("SELECT COALESCE(MAX(user_id),0) FROM of_user").fetchone()[0]
        user_id = max(1000000, last_id + 1)
        if user_id > 0xffffffff:
            raise ValueError("No uint32 game user ID is available")
        db.execute("INSERT INTO of_user(user_id,sdk_uid,ban) VALUES(?,?,0)", (user_id, sdk_uid))
        stamp = datetime.now(timezone.utc).isoformat()
        db.execute("INSERT INTO of_game_basic(user_id,nick_name,created_at,updated_at) VALUES(?,?,?,?)",
                   (user_id, nickname, stamp, stamp))
        db.execute("INSERT INTO web_registration_receipt(registration_id,sdk_uid) VALUES(?,?)",
                   (registration_id, sdk_uid))
    return {"uid": sdk_uid, "changed": True}


if __name__ == "__main__":
    main()
