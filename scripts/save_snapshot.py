"""Create and verify private SQLite snapshots, or prepare a fresh restore directory."""

import argparse
from contextlib import closing, contextmanager
from datetime import datetime, timezone
import hashlib
import json
import os
import re
from pathlib import Path
import shutil
import sqlite3
import sys
import time


DATABASE = "lolo.db"
ACCOUNTS = "accounts.json"
MANIFEST = "snapshot.json"
FILES = (DATABASE, ACCOUNTS)


def open_readonly(path, *, immutable=False):
    if not path.is_file() or path.is_symlink():
        raise ValueError(f"expected a regular file: {path}")
    options = "?mode=ro&immutable=1" if immutable else "?mode=ro"
    return sqlite3.connect(path.resolve().as_uri() + options, uri=True, timeout=5)


def check_database(connection):
    if connection.execute("PRAGMA integrity_check").fetchall() != [("ok",)]:
        raise ValueError("SQLite integrity check failed")


def snapshot_database(source, target):
    deadline = time.monotonic() + 120

    def check_deadline(_status, _remaining, _total):
        if time.monotonic() > deadline:
            raise TimeoutError("SQLite snapshot did not complete within 120 seconds")

    with closing(open_readonly(source)) as reader, closing(sqlite3.connect(target)) as writer:
        reader.backup(writer, pages=256, progress=check_deadline, sleep=0.1)
        if writer.execute("PRAGMA journal_mode=DELETE").fetchone() != ("delete",):
            raise ValueError("could not make the SQLite snapshot self-contained")
        check_database(writer)


def file_digest(path):
    if not path.is_file() or path.is_symlink():
        raise ValueError(f"expected a regular file: {path}")
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def copy_private(source, target):
    if not source.is_file() or source.is_symlink():
        raise ValueError(f"expected a regular file: {source}")
    with source.open("rb") as reader, target.open("xb") as writer:
        shutil.copyfileobj(reader, writer)
        writer.flush()
        os.fsync(writer.fileno())


@contextmanager
def new_output(path):
    path.mkdir(mode=0o700)
    try:
        yield path
    except BaseException:
        # This directory was created exclusively by this call.
        for name in (MANIFEST, *FILES, DATABASE + "-wal", DATABASE + "-shm", DATABASE + "-journal"):
            (path / name).unlink(missing_ok=True)
        path.rmdir()
        raise


def read_object(path):
    return json.loads(path.read_text(encoding="utf-8-sig"))


def configured_files(config):
    config = config.resolve(strict=True)
    host = read_object(config)
    work = (config.parent / host["lolo"]["working_directory"]).resolve(strict=True)
    root = work.parent
    engine = read_object(work / "config.json")["DB"]
    if engine.get("dbType") != "sqlite" or not isinstance(engine.get("dsn"), str):
        raise ValueError("当前实例需要 SQLite 文件数据库")
    database = (work / engine["dsn"].split("?", 1)[0]).resolve()
    accounts = (config.parent / host["accounts"]).resolve()
    if not database.is_relative_to(work) or accounts.parent != root:
        raise ValueError("数据库和账号文件必须属于当前实例")
    identity = read_object(root / "server-instance.json")
    if identity.get("schema") != 1 or not re.fullmatch("[0-9a-f]{32}", identity.get("instance_id", "")):
        raise ValueError("服务实例标识无效")
    return database, accounts, identity["instance_id"]


def account_keys(accounts):
    rows = read_object(accounts)
    if not isinstance(rows, list):
        raise ValueError("账号清单无效")
    keys = {}
    for row in rows:
        uid = row["uid"]
        digest = row["invite_sha256"]
        if type(uid) is not int or not 0 < uid <= 0xffffffff or uid in keys or not re.fullmatch("[a-fA-F0-9]{64}", digest):
            raise ValueError("账号映射无效")
        keys[uid] = digest.lower()
    return keys


def mapping_digest(database, accounts):
    keys = account_keys(accounts)
    with closing(open_readonly(database, immutable=True)) as db:
        pairs = dict(db.execute("SELECT sdk_uid, user_id FROM of_user"))
    if not pairs.keys() <= keys.keys():
        raise ValueError("存档与账号清单的 UID 不匹配")
    rows = [(uid, keys[uid], pairs.get(uid)) for uid in sorted(keys)]
    return hashlib.sha256(json.dumps(rows, separators=(",", ":")).encode("ascii")).hexdigest()


def backup(database, accounts, output, config):
    expected_db, expected_accounts, identity = configured_files(config)
    if database.resolve() != expected_db or accounts.resolve() != expected_accounts:
        raise ValueError("所选文件与当前服务实例配置不符")
    with new_output(output):
        target_database = output / DATABASE
        snapshot_database(database, target_database)
        copy_private(accounts, output / ACCOUNTS)
        data = {
            "schema": 2,
            "instance_id": identity,
            "account_mapping_sha256": mapping_digest(target_database, output / ACCOUNTS),
            "created_at": datetime.now(timezone.utc).isoformat(timespec="seconds"),
            "sha256": {name: file_digest(output / name) for name in FILES},
        }
        with (output / MANIFEST).open("x", encoding="utf-8") as manifest:
            json.dump(data, manifest, indent=2)
            manifest.write("\n")
            manifest.flush()
            os.fsync(manifest.fileno())
    return output


def verify(directory, config=None):
    manifest = directory / MANIFEST
    if not manifest.is_file() or manifest.is_symlink() or manifest.stat().st_size > 4096:
        raise ValueError("snapshot manifest is missing or invalid")
    metadata = json.loads(manifest.read_text(encoding="utf-8"))
    if not isinstance(metadata, dict) or metadata.get("schema") not in (1, 2):
        raise ValueError("unsupported snapshot manifest")
    digests = metadata.get("sha256")
    if not isinstance(digests, dict) or set(digests) != set(FILES):
        raise ValueError("snapshot manifest must describe the database and account file")
    for suffix in ("-wal", "-shm", "-journal"):
        if (directory / (DATABASE + suffix)).exists():
            raise ValueError("snapshot has unexpected SQLite sidecars")
    for name, expected in digests.items():
        if file_digest(directory / name) != expected:
            raise ValueError(f"snapshot checksum mismatch: {name}")
    with closing(open_readonly(directory / DATABASE, immutable=True)) as db:
        check_database(db)
    mapping = mapping_digest(directory / DATABASE, directory / ACCOUNTS)
    if metadata["schema"] == 2:
        identity = metadata.get("instance_id", "")
        if not re.fullmatch("[0-9a-f]{32}", identity) or metadata.get("account_mapping_sha256") != mapping:
            raise ValueError("快照身份或账号映射校验失败")
        if config and configured_files(config)[2] != identity:
            raise ValueError("快照属于另一个服务实例")
    elif config:
        # Old backups have no instance ID. Verify against the original credentials
        # before presenting them to the operator of the selected instance.
        old = account_keys(directory / ACCOUNTS)
        current = account_keys(configured_files(config)[1])
        if not old or any(current.get(uid) != digest for uid, digest in old.items()):
            raise ValueError("旧快照的账号归属无法与当前实例核对")
    return metadata


def stage_restore(source, output, config=None):
    with new_output(output):
        for name in (*FILES, MANIFEST):
            copy_private(source / name, output / name)
        verify(output, config)
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    create = commands.add_parser("backup")
    create.add_argument("--database", type=Path, required=True)
    create.add_argument("--accounts", type=Path, required=True)
    create.add_argument("--output", type=Path, required=True)
    create.add_argument("--config", type=Path)
    check = commands.add_parser("verify")
    check.add_argument("snapshot", type=Path)
    check.add_argument("--config", type=Path)
    restore = commands.add_parser("stage-restore")
    restore.add_argument("snapshot", type=Path)
    restore.add_argument("--output", type=Path, required=True)
    restore.add_argument("--config", type=Path)
    args = parser.parse_args()
    try:
        if args.command == "backup":
            print(backup(args.database, args.accounts, args.output, args.config or args.accounts.parent / "server.json"))
        elif args.command == "verify":
            metadata = verify(args.snapshot, args.config)
            print(json.dumps(metadata))
        else:
            print(stage_restore(args.snapshot, args.output, args.config))
    except (OSError, ValueError, TypeError, KeyError, sqlite3.Error) as err:
        print(f"Snapshot operation failed: {err}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
