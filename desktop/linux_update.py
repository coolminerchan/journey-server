"""Verify and stage a pinned Linux bundle. Only the supervisor authenticates releases."""
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import stat
import sys
import tarfile
from tempfile import TemporaryDirectory
from uuid import uuid4

TOP = ('resources', 'licenses', 'docs', 'sources', 'journey-server.service', 'start.sh', 'app-files.json')
EXECUTABLE = {'start.sh', 'resources/game-server/Lolo', 'resources/core/overfield-server'}
MAX_BYTES = 1024**3

def require(condition):
    if not condition:
        raise ValueError('Invalid installation, manifest or Linux archive')

def allowed(name):
    require(isinstance(name, str) and name and len(name) < 600 and not set(name).intersection('\\:\0'))
    parts = name.split('/')
    require(parts[0] in TOP and not any(part in ('', '.', '..') for part in parts))
    require((len(parts) == 1) == (parts[0] in TOP[4:]))
    require(PurePosixPath(name).suffix.lower() not in {'.key','.secret','.sqlite','.db','.pem','.exe','.pfx'})

def entries(manifest):
    require(manifest.get('schema') == 1 and manifest.get('kind') == 'server_linux_package')
    require(re.fullmatch(r'\d{1,5}\.\d{1,5}\.\d{1,5}', manifest['version']))
    rows = {}
    for item in manifest['files']:
        name = item['path']
        allowed(name)
        require(name not in rows and name != 'app-files.json')
        require(type(item['bytes']) is int and 0 <= item['bytes'] <= MAX_BYTES)
        require(re.fullmatch('[a-f0-9]{64}', item['sha256']))
        rows[name] = (item['bytes'], item['sha256'])
    require(EXECUTABLE <= rows.keys() and 'resources/app/product.json' in rows)
    require({name.split('/')[0] for name in rows} == set(TOP[:-1]))
    return rows

def regular(path):
    info = path.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and path.resolve(strict=True) == path)
    return info

def digest(stream):
    return hashlib.file_digest(stream,'sha256').hexdigest()

def verify(root, expected=None):
    metadata = root/'app-files.json'
    require(regular(metadata).st_size < 4194304)
    manifest = json.loads(metadata.read_bytes())
    rows = entries(manifest)
    require(expected is None or expected == manifest['version'])
    for name, (size, value) in rows.items():
        path = root/name
        info = regular(path)
        require(info.st_size == size)
        if name in EXECUTABLE and os.name == 'posix':
            require(info.st_mode & stat.S_IXUSR)
        with path.open('rb') as f:
            require(digest(f) == value)
    product = json.loads((root/'resources/app/product.json').read_bytes())
    require(product.get('role') == 'server' and product.get('version') == manifest['version'])
    return rows

def unpack(archive, version, sha, stage):
    require(re.fullmatch('[a-f0-9]{64}',sha) and re.fullmatch(r'\d{1,5}\.\d{1,5}\.\d{1,5}',version))
    require(regular(archive).st_size <= 256*1024**2)
    prefix = 'Journey-Server-'+version+'-Linux-x64/'
    seen = set()
    size = 0
    with archive.open('rb') as stream:
        require(digest(stream) == sha)
        stream.seek(0)
        with tarfile.open(fileobj=stream,mode='r|gz') as bundle:
            for item in bundle:
                require(item.isfile() and not item.issparse() and item.name.startswith(prefix))
                name = item.name[len(prefix):]
                allowed(name)
                require(name not in seen and len(seen)<20000)
                seen.add(name)
                size += item.size
                require(0 <= item.size and size <= MAX_BYTES)
                require(item.mode == (0o755 if name in EXECUTABLE else 0o644))
                dest = stage/name
                dest.parent.mkdir(parents=True,exist_ok=True)
                with bundle.extractfile(item) as src, dest.open('xb') as out:
                    while chunk := src.read(1024*1024):
                        out.write(chunk)
                dest.chmod(item.mode)
    require(seen == set(verify(stage,version)) | {'app-files.json'})

def install(root,stage):
    rows = verify(root)
    # Refuse to replace installation folders containing untracked user data.
    for name in TOP[:4]:
        for current, dirs, files in os.walk(root/name,followlinks=False):
            base = Path(current)
            require(all((base/n).resolve(strict=True) == base/n for n in dirs))
            require(all((base/n).relative_to(root).as_posix() in rows for n in files))
    saved = root/'state'/'linux-update'/('previous-'+uuid4().hex)
    saved.mkdir(mode=0o700)
    moved, applied = [], []
    try:
        for name in TOP:
            (root/name).rename(saved/name)
            moved.append(name)
            (stage/name).rename(root/name)
            applied.append(name)
        verify(root)
    except BaseException:
        for name in reversed(applied):
            (root/name).rename(stage/name)
        for name in reversed(moved):
            (saved/name).rename(root/name)
        raise

def main(root, action, *args):
    root = Path(root).absolute()
    require(root.resolve(strict=True)==root)
    if action == 'verify':
        verify(root)
        return
    require(action in {'inspect','install','validate'} and len(args)==2)
    version, sha = args
    if action == 'validate':
        archive, temp = root, None
    else:
        temp = root/'state/linux-update'
        require(temp.resolve(strict=True)==temp)
        archive = temp/(sha+'.tar.gz')
    with TemporaryDirectory(dir=temp,prefix='journey-release-') as directory:
        stage = Path(directory).resolve()
        unpack(archive,version,sha,stage)
        if action=='install':
            install(root,stage)

if __name__=='__main__':
    main(*sys.argv[1:])
