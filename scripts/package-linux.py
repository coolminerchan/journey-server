"""Create a clean, reproducible Linux x86-64 server tarball from a Git worktree."""
import argparse
import gzip
import hashlib
import io
import json
from pathlib import Path
import re
import stat
import subprocess
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
APP = 'resources/app/'
GAME = 'resources/game-server/'
GATE = 'resources/core/overfield-server'
EXEC = {'start.sh', GAME + 'Lolo', GATE}
PRIVATE = {'.key', '.pem', '.pfx', '.secret', '.db', '.sqlite', '.pcap', '.pcapng', '.log', '.exe'}


def checked(path):
    info = path.lstat()
    if not stat.S_ISREG(info.st_mode) or path.resolve(strict=True) != path or (
        getattr(info, 'st_file_attributes', 0) & stat.FILE_ATTRIBUTE_REPARSE_POINT
    ):
        raise ValueError(f'Not a regular input: {path}')
    return path


def binary(path):
    with checked(path).open('rb') as stream:
        header = stream.read(20)
    if header[:7] != b'\x7fELF\x02\x01\x01' or header[16:20] != b'\x02\x00\x3e\x00':
        raise ValueError(f'Expected Linux amd64 ELF executable: {path}')
    return path


def tracked():
    names = subprocess.check_output(
        ['git', 'ls-files', '-z', '--', 'engine', 'gateway', 'defaults', 'licenses',
         'archive-reader', 'desktop/capturelib'], cwd=ROOT)
    for name in sorted(names.decode('utf8').split('\0')):
        if not name:
            continue
        path = Path(name)
        if path.suffix.lower() in PRIVATE or '..' in path.parts or path.parts[1] in {'world', 'state', 'private', 'key-seeds'}:
            raise ValueError(f'Unexpected tracked file: {name}')
        yield name, checked(ROOT / name)


def files(binaries):
    files = {
        GATE: binary(binaries / 'overfield-server'), GAME + 'Lolo': binary(binaries / 'Lolo'),
        'start.sh': ROOT / 'scripts/linux/start.sh',
        'journey-server.service': ROOT / 'scripts/linux/journey-server.service',
        'licenses/AGPL-3.0.txt': ROOT / 'LICENSE',
        'licenses/Journey-Desktop-MIT.txt': ROOT / 'desktop/LICENSE',
        'licenses/Component-sources.md': ROOT / 'NOTICE.md',
        GAME + 'LICENSE.txt': ROOT / 'engine/LICENSE',
    }
    for name in ('initialize_player.py', 'save_snapshot.py'):
        files['resources/' + name] = ROOT / 'scripts' / name
    for name in ('linux.md', 'linux-build.md', 'remote-management.md', 'server-sizing.md'):
        files['docs/' + name] = ROOT / 'docs' / name
    for name in ('product.json', 'player_nicknames.py', 'batch_import_worker.py', 'equipment_audit.py'):
        files[APP + name] = ROOT / 'desktop' / name
    # Ship only the module graph used by the Linux supervisor.
    todo = ['linux-host.mjs', 'linux-server.mjs']
    while todo:
        name = todo.pop()
        if APP + name in files:
            continue
        path = checked(ROOT / 'desktop' / name)
        files[APP + name] = path
        todo.extend(re.findall(r"""['"]\./([a-zA-Z0-9_-]+\.mjs)['"]""", path.read_text('utf8')))
    rendered = ROOT / 'desktop/rendered'
    files[APP + 'rendered/index.html'] = checked(rendered / 'index.html')
    for asset in (rendered / 'assets').iterdir():
        if asset.suffix in {'.js','.css','.png','.webp','.svg','.woff2'}:
            files[APP + 'rendered/assets/' + asset.name] = checked(asset)
    files[APP + 'server-update.json'] = ROOT / 'desktop/server-update.json'
    files[APP + 'linux_update.py'] = ROOT / 'desktop/linux_update.py'
    web = ROOT / 'desktop/remote-ui'
    for path in web.rglob('*'):
        if path.suffix in {'.html', '.css', '.js', '.svg', '.webp', '.png', '.woff2'}:
            files[APP + 'remote-ui/' + path.relative_to(web).as_posix()] = checked(path)
    for name in ('admin.html', 'register.html'):
        if APP + 'remote-ui/' + name not in files:
            raise ValueError(f'Web page missing: {name}')
    source = io.BytesIO()
    with zipfile.ZipFile(source, 'w') as archive:
        for name, path in tracked():
            if name.startswith('defaults/') and path.suffix == '.json':
                files[GAME + name.removeprefix('defaults/')] = path
            elif name.startswith('licenses/'):
                files[name] = path
            elif name.startswith('archive-reader/'):
                files['resources/dependencies/' + name.removeprefix('archive-reader/')] = path
            elif name.startswith('desktop/capturelib/'):
                files[APP + name.removeprefix('desktop/')] = path
            elif name.startswith(('engine/', 'gateway/')):
                # Vendor files such as test_helpers.go are ordinary build
                # inputs. Only remove Go's actual test files and fixtures.
                if name.endswith('_test.go') or '/testdata/' in name:
                    continue
                info = zipfile.ZipInfo(name)
                info.create_system = 3
                info.external_attr = 0o100644 << 16
                archive.writestr(info, path.read_bytes(), zipfile.ZIP_DEFLATED, compresslevel=4)
    files['sources/go-modules.zip'] = source.getvalue()
    files['sources/package-linux.py'] = ROOT / 'scripts/package-linux.py'
    if GAME + 'template.json' not in files:
        raise ValueError('Missing game template')
    return files


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--bin', type=Path, default=ROOT / 'build/linux/bin', help='Prebuilt Lolo and overfield-server')
    parser.add_argument('--out', type=Path, default=ROOT / 'build/linux/dist')
    opt = parser.parse_args()
    inputs = files(opt.bin.absolute())
    version = json.loads(checked(inputs[APP + 'product.json']).read_bytes())['version']
    if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+(?:-[a-zA-Z0-9.-]+)?', version):
        raise ValueError('Invalid product version')
    notes = f'docs/RELEASE-{version}.md'
    if (ROOT / notes).is_file():
        inputs[notes] = checked(ROOT / notes)
    prefix = f'Journey-Server-{version}-Linux-x64'
    opt.out.mkdir(parents=True, exist_ok=True)
    output = opt.out / (prefix + '.tar.gz')
    manifest = {'schema': 1, 'kind': 'server_linux_package', 'version': version, 'files': []}
    with output.open('xb') as raw, gzip.GzipFile(filename='', fileobj=raw, mode='wb', mtime=0,
                                                 compresslevel=5) as gz, tarfile.open(fileobj=gz, mode='w|') as tar:
        def add(name, content):
            entry = tarfile.TarInfo(prefix + '/' + name)
            entry.size = len(content)
            entry.mode = 0o755 if name in EXEC else 0o644
            tar.addfile(entry, io.BytesIO(content))

        for name, path in sorted(inputs.items()):
            content = path if isinstance(path, bytes) else checked(path).read_bytes()
            if name in {'start.sh', 'journey-server.service'}:
                content = content.replace(b'\r\n', b'\n')
            add(name, content)
            manifest['files'].append({'path': name, 'bytes': len(content), 'sha256': hashlib.sha256(content).hexdigest()})
        add('app-files.json', (json.dumps(manifest, indent=2) + '\n').encode())
    with output.open('rb') as stream:
        digest = hashlib.file_digest(stream, 'sha256').hexdigest()
    with (output.parent / (output.name + '.sha256')).open('x', encoding='utf8', newline='\n') as sums:
        sums.write(f'{digest}  {output.name}\n')
    print(output, output.stat().st_size, digest)


if __name__ == '__main__':
    main()
