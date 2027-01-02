"""Build a clean Windows host distribution from named binaries and source inputs."""
import argparse
import re
import hashlib
import json
from pathlib import Path
import shutil
import zipfile

repo = Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
for key in ('engine','gateway','host','node','python','renderer','out'):
    parser.add_argument('--'+key, required=True, type=Path)
opt = parser.parse_args()
version = json.loads((repo/'desktop/product.json').read_bytes())['version']
out = opt.out.resolve()
pkg = out/f'Journey-Server-{version}-Windows-x64'
pkg.mkdir(parents=True, exist_ok=False)
def copy(src, dest):
    dest.parent.mkdir(parents=True,exist_ok=True)
    shutil.copyfile(src,dest)
def tree(src,dest):
    for p in sorted(src.rglob('*')):
        if p.is_symlink(): raise ValueError(f'Linked input: {p.name}')
        if p.is_file() and '__pycache__' not in p.parts and p.suffix!='.pyc':
            copy(p,dest/p.relative_to(src))
def digest(p):
    with p.open('rb') as f: return hashlib.file_digest(f,'sha256').hexdigest()
def archive(path, entries):
    with zipfile.ZipFile(path,'x',zipfile.ZIP_DEFLATED,compresslevel=5) as z:
        for file,name in entries:z.write(file,name)
r=pkg/'resources';app=r/'app'; game=r/'game-server'
copy(opt.host,pkg/'服务端管理.exe');copy(opt.node,pkg/'runtime/node.exe')
copy(opt.gateway,r/'core/overfield-server.exe');copy(opt.engine,game/'Lolo.exe')
portable = r/'dependencies/tools/python'
# The host reads archives using SQLite, protobuf and Snappy. Only the
# interpreter and those two third-party packages belong in this distribution.
for f in opt.python.iterdir():
    if f.is_file() and f.suffix.lower() in ('.dll','.exe','.pyd','.cat','.zip','._pth','.txt'):
        copy(f,portable/f.name)
site = Path('Lib/site-packages')
for child in (opt.python/site).iterdir():
    if child.name in ('google','cramjam') or child.name.startswith(('protobuf-','cramjam-')) and child.name.endswith('.dist-info'):
        tree(child,portable/site/child.name)
tree(repo/'archive-reader',r/'dependencies')
for src in (repo/'desktop').iterdir():
    if src.is_file() and not src.name.startswith(('linux-','linux_')) and src.suffix in ('.py','.mjs','.js','.json') and src.name not in {'vite.config.mjs','package-lock.json','package.json'}:copy(src,app/src.name)
(app/'package.json').write_text(json.dumps({'name':'miaomiao-journey-server','version':version,'type':'module','main':'main.mjs'})+'\n','utf8')
tree(repo/'desktop/capturelib',app/'capturelib');tree(opt.renderer,app/'rendered')
for name in ('register.html','register.js','register.css'):
    copy(repo/'desktop/remote-ui'/name,app/'remote-ui'/name)
for n in ['initialize_player.py','save_snapshot.py']:copy(repo/'scripts'/n,r/n)
tree(repo/'defaults',game);copy(repo/'engine/LICENSE',game/'LICENSE.txt')
def source_files(module):
    root=repo/module
    for file in sorted(root.rglob('*')):
        name=file.relative_to(root).as_posix()
        if file.is_symlink(): raise ValueError(f'Linked source input: {name}')
        # A vendor file named test_helpers.go or test_deps.go is a build input.
        # Keep ordinary Go sources while excluding tests, fixtures and test scripts.
        if not file.is_file() or name.endswith('_test.go') or 'testdata' in Path(name).parts:
            continue
        if file.suffix != '.go' and re.search(r'(?i)(?:^|[._/-])(?:test|tests|testdata|testing)(?:[._/-]|$)',name):
            continue
        if file.suffix.lower() in {'.pem','.key','.pfx','.sqlite','.db','.pcap','.pcapng','.secret','.exe','.log','.pyc'} or file.relative_to(root).parts[0] in {'world','state','private','key-seeds','.git','__pycache__'}:
            raise ValueError(f'Unexpected source input: {name}')
        yield file,name

archive(game/'Lolo-source.zip',((p,f'Lolo-{version}/{n}') for p,n in source_files('engine')))
gateway=[(p,n) for p,n in source_files('gateway') if n.endswith(('.go','.s')) or
         n in ('go.mod','go.sum','vendor/modules.txt','vendor/github.com/coder/websocket/LICENSE.txt')]
gateway.extend((repo/n,n) for n in ['LICENSE','NOTICE.md','desktop/LICENSE'])
archive(r/'core/overfield-server-source.zip',((p,f'Journey-Gateway-{version}/{n}') for p,n in gateway))
tree(repo/'licenses',pkg/'licenses');tree(repo/'docs',pkg/'docs')
copy(repo/'LICENSE',pkg/'licenses/AGPL-3.0.txt');copy(repo/'desktop/LICENSE',pkg/'licenses/Journey-Desktop-MIT.txt')
copy(repo/'NOTICE.md',pkg/'licenses/Component-sources.md');copy(repo/'README.md',pkg/'README.md')
copy(repo/'docs'/f'RELEASE-{version}.md',pkg/'Release-notes.md')
files=sorted(f for f in pkg.rglob('*') if f.is_file())
for f in files:
    if f.suffix.lower() in ('.pem','.key','.pfx','.sqlite','.db','.pcap','.pcapng','.secret') or set(f.relative_to(pkg).parts)&{'world','state','private','key-seeds'}:
        raise ValueError(f'Private input in package: {f.relative_to(pkg)}')
inventory={'schema':1,'kind':'server_package','version':version,'files':[{'path':p.relative_to(pkg).as_posix(),'bytes':p.stat().st_size,'sha256':digest(p)} for p in files]}
(pkg/'app-files.json').write_text(json.dumps(inventory,ensure_ascii=False,indent=2)+'\n','utf8',newline='\n')
package=out/f'miaomiao-Journey-Server-{version}-Windows-x64.zip'
archive(package,((p,p.relative_to(out).as_posix()) for p in files+[pkg/'app-files.json']))
print(package.name,package.stat().st_size,digest(package))

