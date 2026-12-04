"""Private server GUI coordinator. Uses the unchanged native offline APIs only."""
import argparse, base64, contextlib, ctypes, gzip, hashlib, io, json, os, re, shutil
import sqlite3, stat, subprocess, sys, time, uuid, zipfile
from pathlib import Path, PurePosixPath

MiB=1024*1024
MAX_INPUT=256*MiB
MAX_TOTAL=768*MiB
MAX_ZIPS=32
MAX_MEMBERS=65000
MAX_EXPANDED=256*MiB
SAFE_COUNTS=('nebula_pages','global_collected_ids','scenic_and_battle_flags','timed_challenges','world_riddles','world_level_snapshots','global_achievement_groups','poster_illustrations','abyss_snapshots','gacha_snapshots','manual_abyss_stages','shop_purchase_grids')
MARKERS={'progress-evidence.json','world-level-evidence.json'}
HEX=re.compile(r'^[0-9a-f]{64}$')
RAW=re.compile(r'_(?:s2c|d0to1|d1to0)_(1006|2584|2586)_(PlayerMainDataRsp|BlessTreeNotice|BlessTreeRsp)\.bin$')

class BatchError(Exception): pass
def digest(b): return hashlib.sha256(b).hexdigest()
def strict_json(raw):
 def pairs(values):
  out={}
  for k,v in values:
   if k in out: raise BatchError('JSON有重复字段')
   out[k]=v
  return out
 return json.loads(raw.decode('utf-8-sig') if isinstance(raw,bytes) else raw,object_pairs_hook=pairs)
def no_links(path,missing=False):
 p=Path(os.path.abspath(path)); chain=[*reversed(p.parents),p]
 for part in chain:
  try:s=part.lstat()
  except FileNotFoundError:
   if missing:continue
   raise BatchError('文件或目录已不存在，请重新预览')
  if stat.S_ISLNK(s.st_mode) or getattr(s,'st_file_attributes',0)&0x400:raise BatchError('不接受符号链接或junction路径')
 return p

@contextlib.contextmanager
def lease(path,directory=False):
 """On Windows prevent replacement while native child processes use a path."""
 path=no_links(path)
 if os.name!='nt':yield path;return
 kernel=ctypes.WinDLL('kernel32',use_last_error=True)
 create=kernel.CreateFileW;create.argtypes=[ctypes.c_wchar_p,ctypes.c_uint32,ctypes.c_uint32,ctypes.c_void_p,ctypes.c_uint32,ctypes.c_uint32,ctypes.c_void_p];create.restype=ctypes.c_void_p
 # Read files may be shared for reads only; held directories cannot be renamed.
 h=create(str(path),0x80 if directory else 0x80000000,3 if directory else 1,None,3,0x02200000 if directory else 0x00200000,None)
 if h==ctypes.c_void_p(-1).value:raise BatchError('文件正被修改或路径无法安全锁定，请关闭占用后重试')
 try:
  no_links(path)
  yield path
 finally:
  kernel.CloseHandle.argtypes=[ctypes.c_void_p];kernel.CloseHandle(h)

def read_file(path,limit=MAX_INPUT):
 p=no_links(path)
 if not p.is_file() or p.stat().st_size>limit:raise BatchError('输入文件超过限制或不是普通文件')
 b=p.read_bytes()
 if len(b)>limit:raise BatchError('输入文件在读取中变大')
 return b
def write_new(path,body):
 no_links(path.parent)
 with open(path,'xb') as f:f.write(body);f.flush();os.fsync(f.fileno())
def atomic_json(path,value):
 no_links(path.parent)
 if path.exists():no_links(path)
 tmp=path.with_name('.pending-'+uuid.uuid4().hex)
 try:
  write_new(tmp,(json.dumps(value,ensure_ascii=False,separators=(',',':'))+'\n').encode())
  os.replace(tmp,path)
 finally:
  if tmp.exists():tmp.unlink()

def checked_zip(body):
 try:z=zipfile.ZipFile(io.BytesIO(body))
 except Exception as e:raise BatchError('不是完整可读的ZIP') from e
 names=set();expanded=0
 if len(z.infolist())>MAX_MEMBERS:raise BatchError('ZIP成员过多')
 for m in z.infolist():
  n=m.filename
  if m.orig_filename!=n or '\\' in n or ':' in n or '\x00' in n or len(n)>500 or n.startswith('/') or any(x in ('','..','.') for x in n.rstrip('/').split('/')):raise BatchError('ZIP路径穿越或无效成员名')
  canonical=n.rstrip('/').casefold()
  if canonical in names:raise BatchError('ZIP有重复成员')
  names.add(canonical)
  mode=(m.external_attr>>16)&0xffff
  kind=stat.S_IFMT(mode)
  if kind not in (0,stat.S_IFREG,stat.S_IFDIR) or m.external_attr&0x400:raise BatchError('ZIP含链接或非普通成员')
  if m.flag_bits&1 or m.compress_type not in (zipfile.ZIP_STORED,zipfile.ZIP_DEFLATED):raise BatchError('不支持加密或该ZIP压缩方式')
  expanded+=m.file_size
  if m.file_size>128*MiB or expanded>MAX_EXPANDED or m.file_size>max(4096,m.compress_size*2000):raise BatchError('ZIP解压体积或压缩比超限')
 return z

def account_leaf(z):return any(n.startswith(('raw/','export/raw/')) and n.endswith('_PlayerMainDataRsp.bin') for n in z.namelist())
def collect(path,kind):
 """One collection layer only; a capture ZIP is an opaque native input leaf."""
 path=no_links(path);originals=[];leaves=[];total=0
 if kind=='folder':
  entries=list(path.iterdir())
  if len(entries)>256:raise BatchError('文件夹项过多，请整理需要处理的ZIP到独立文件夹')
  sources=[]
  for p in sorted(entries):
   no_links(p)
   if p.is_file() and p.suffix.lower()=='.zip':sources.append(p)
 else:sources=[path]
 if not sources or len(sources)>MAX_ZIPS:raise BatchError('请选择1至32个ZIP组成的文件或文件夹')
 for source in sources:
  with lease(source):body=read_file(source)
  total+=len(body);originals.append({'path':str(source),'sha256':digest(body),'bytes':len(body)})
  with checked_zip(body) as z:
   if account_leaf(z):leaves.append((source.name,body))
   else:
    if len(z.infolist())>40:raise BatchError('合集成员过多或选中了非账号合集')
    children=0
    for m in z.infolist():
     if m.is_dir():raise BatchError('合集只接受根目录ZIP和说明文件，不递归解包')
     n=m.filename
     if '/' in n:raise BatchError('合集不接受嵌套目录')
     if n.lower().endswith('.zip'):
      b=z.read(m);total+=len(b)
      with checked_zip(b) as inner:
       if not account_leaf(inner):raise BatchError('嵌套层数超限，或子包不是账号/专用补充档')
      leaves.append((n,b));children+=1
     elif n not in ('INDEX.json','PATCH-MANIFEST.json','SHA256SUMS.txt') and not re.fullmatch(r'README(?:-[^/]{1,80})?\.(?:txt|md)',n,re.I):raise BatchError('合集含非账号成员，请勿选择服务端/Key/完整安装包')
    if not children:raise BatchError('合集内没有账号ZIP')
  if total>MAX_TOTAL or len(leaves)>MAX_ZIPS:raise BatchError('批次总体积或账号包数量超限')
 return originals,leaves

def instance_identity(working):
 path=Path(working).parent/'server-instance.json'
 if not path.exists():
  tmp=path.with_name('.instance-'+uuid.uuid4().hex+'.tmp')
  try:
   write_new(tmp,json.dumps({'schema':1,'instance_id':uuid.uuid4().hex}).encode())
   try:os.link(tmp,path)
   except FileExistsError:pass
  finally:tmp.unlink(missing_ok=True)
 value=strict_json(read_file(path,4096))
 if value.get('schema')!=1 or not re.fullmatch('[0-9a-f]{32}',value.get('instance_id','')):raise BatchError('服务实例标识无效，请使用原实例备份')
 return value['instance_id']

def binding(ctx):
 if set(ctx)!= {'configPath','executable','workingDirectory','database'}:raise BatchError('服务实例参数不完整')
 c={k:str(no_links(v).resolve()) for k,v in ctx.items()}
 if not Path(c['workingDirectory']).is_dir():raise BatchError('服务实例目录无效')
 native=Path(c['workingDirectory'])/'config.json';raw=read_file(native,MiB);cfg=strict_json(raw)
 if cfg.get('DB',{}).get('dbType')!='sqlite':raise BatchError('批量入口仅支持已有SQLite实例')
 db=cfg.get('DB',{}).get('dsn','').split('?')[0]
 configured=Path(db) if Path(db).is_absolute() else Path(c['workingDirectory'])/db
 if os.path.normcase(str(no_links(configured).resolve()))!=os.path.normcase(c['database']):raise BatchError('所选数据库与实例配置不一致')
 return {'instance':c,'instance_id':instance_identity(c['workingDirectory']),'config_sha256':digest(read_file(c['configPath'],MiB)),'native_config_sha256':digest(raw),'engine_sha256':digest(read_file(c['executable'],128*MiB))}

def native(ctx,args):
 try:r=subprocess.run([ctx['executable'],'save-import',*args],cwd=ctx['workingDirectory'],stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=90,creationflags=0x08000000 if os.name=='nt' else 0)
 except (OSError,subprocess.TimeoutExpired) as e:raise BatchError('恢复组件无法执行或超时；未自动启停服务') from e
 if len(r.stdout)>8*MiB or len(r.stderr)>MiB:raise BatchError('恢复组件输出超限')
 if r.returncode:
  text=r.stderr.decode('utf-8','replace').strip()
  raise BatchError('\n'.join(text.splitlines()[-4:])[:1200] or '恢复组件拒绝执行')
 try:return strict_json(r.stdout)
 except Exception as e:raise BatchError('恢复组件未返回有效预览/回执') from e

def current_identity(database,uid):
 uri=Path(database).as_uri()+'?mode=ro'
 with contextlib.closing(sqlite3.connect(uri,uri=True)) as db:
  db.execute('BEGIN')
  rows=db.execute('SELECT u.user_id,g.bin_data FROM of_user u LEFT JOIN of_game g ON g.user_id=u.user_id WHERE u.sdk_uid=?',(uid,)).fetchall()
 if not rows:return None
 if len(rows)!=1 or not rows[0][1]:raise BatchError('UID映射重复或已有账号缺少存档，不能自动处理')
 compressed=rows[0][1]
 if len(compressed)>32*MiB:raise BatchError('现有存档超过安全读取限制')
 with gzip.GzipFile(fileobj=io.BytesIO(compressed)) as f:raw=f.read(64*MiB+1)
 if len(raw)>64*MiB:raise BatchError('现有存档展开超限')
 p=strict_json(raw);captured=p.get('capturedProgress') or {}
 progress=p.get('gameplayProgress')
 groups={} if progress is None else progress.get('groups',{}) if isinstance(progress,dict) else None
 summary=achievement_summary(groups)
 return {'user_id':rows[0][0],'source_uid':captured.get('sourceUid'),'source_player_id':captured.get('sourcePlayerId'),'has_social':bool(captured.get('socialLists')),'achievement_summary':summary}

def achievement_summary(groups):
 """Bounded diagnostic only. Never treats corrupt or unbound blobs as zero."""
 try:
  if not isinstance(groups,dict) or len(groups)>256:raise BatchError('快照组格式或数量无效')
  positive=0;total=0
  for key,value in groups.items():
   if not str(key).isdigit() or not 0<int(key)<2**32 or not isinstance(value,str):raise BatchError('快照组键或编码无效')
   raw=base64.b64decode(value,validate=True);total+=len(raw)
   if total>8*MiB:raise BatchError('快照摘要体积超限')
   outer=protobuf_fields(raw)
   status=[v for f,k,v in outer if f==1 and k==0];body=[v for f,k,v in outer if f==2 and k==2]
   if status!=[1] or len(body)!=1:raise BatchError('快照响应状态或内容不可验证')
   group=protobuf_fields(body[0]);ids=[v for f,k,v in group if f==1 and k==0]
   if ids!=[int(key)]:raise BatchError('快照内外组编号不一致')
   seen=set()
   for field,kind,body in group:
    if field!=3 or kind!=2:continue
    row=protobuf_fields(body);aid=[v for f,k,v in row if f==1 and k==0];count=[v for f,k,v in row if f==2 and k==0]
    if len(aid)!=1 or aid[0]==0 or len(count)>1:raise BatchError('成就条目不可验证')
    if count and count[0]>0:seen.add(aid[0])
   positive+=len(seen)
  return {'available':True,'groups':len(groups),'nonzero':positive}
 except Exception as e:return {'available':False,'groups':None,'nonzero':None,'error':'成就摘要未知／诊断不可用：'+str(e)[:120]}

def protobuf_fields(raw):
 if len(raw)>2*MiB:raise BatchError('单组protobuf超限')
 out=[];pos=0
 while pos<len(raw):
  tag,pos=wire_varint(raw,pos);field,kind=tag>>3,tag&7
  if field==0 or len(out)>20000:raise BatchError('protobuf字段无效或过多')
  if kind==0:value,pos=wire_varint(raw,pos)
  elif kind==2:
   length,pos=wire_varint(raw,pos);value=raw[pos:pos+length];pos+=length
  elif kind in (1,5):length=8 if kind==1 else 4;value=raw[pos:pos+length];pos+=length
  else:raise BatchError('protobuf编码不支持')
  if pos>len(raw):raise BatchError('protobuf截断')
  out.append((field,kind,value))
 return out

def wire_varint(b,pos):
 value=0
 for shift in range(0,70,7):
  if pos>=len(b):raise BatchError('原始protobuf截断')
  c=b[pos];pos+=1;value|=(c&127)<<shift
  if c<128:
   if value>=2**64:raise BatchError('原始protobuf整数超限')
   return value,pos
 raise BatchError('原始protobuf整数超限')
def wire_numbers(b):
 out={};pos=0
 while pos<len(b):
  tag,pos=wire_varint(b,pos);field,kind=tag>>3,tag&7
  if not field:raise BatchError('原始protobuf字段无效')
  if kind==0:v,pos=wire_varint(b,pos);out.setdefault(field,v)
  elif kind==2:n,pos=wire_varint(b,pos);pos+=n
  elif kind in (1,5):pos+=8 if kind==1 else 4
  else:raise BatchError('不支持该原始protobuf编码')
  if pos>len(b):raise BatchError('原始protobuf长度越界')
 return out

def derive_tree(source,sha,uid,player,path):
 with checked_zip(source) as z:
  main=None;records=[];bodies={};seen=set()
  for name in sorted(z.namelist()):
   m=RAW.search(name)
   if not m or not name.startswith(('raw/','export/raw/')):continue
   code,msg=m.groups()
   if {'1006':'PlayerMainDataRsp','2584':'BlessTreeNotice','2586':'BlessTreeRsp'}[code]!=msg:raise BatchError('树来源命令号与名称冲突')
   b=z.read(name)
   if len(b)>4*MiB:raise BatchError('树来源响应超限')
   values=wire_numbers(b)
   if values.get(1)!=1:continue
   h=digest(b)
   if msg=='PlayerMainDataRsp':
    if main is None and values.get(2)==player and values.get(26)==uid:main=(name,b,h,msg)
   elif (msg,h) not in seen:seen.add((msg,h));records.append((name,b,h,msg))
  if not records:return False
  if main is None or len(records)>128:raise BatchError('缺少同源成功主身份，或树快照过多')
  for name,b,h,msg in [main,*records]:bodies[name]=b
  marker={'format':'journey.progress-evidence.v3','uid':uid,'player_id':player,'main_sha256':main[2],'source_archive_sha256':sha,'records':[{'path':n,'sha256':h,'message':msg} for n,b,h,msg in [main,*records]]}
  buf=io.BytesIO()
  with zipfile.ZipFile(buf,'w',zipfile.ZIP_DEFLATED) as out:
   for name,b in bodies.items():out.writestr(name,b)
   out.writestr('progress-evidence.json',json.dumps(marker,ensure_ascii=False,separators=(',',':')))
  write_new(path,buf.getvalue())
  return True

def validate_plan(p,uid,player):
 if p.get('kind')=='garden' or p.get('uid')!=uid or p.get('player_id')!=player or not HEX.fullmatch(p.get('sha256','')):raise BatchError('预览身份或摘要不一致')

def module_name(plan):
 if plan.get('shop_history_evidence_only'):return '商店购买历史（保留本服更高次数）'
 if plan.get('blessing_tree_evidence_only'):return '祈愿树历史'
 return '世界／玩法进度'

def verify_achievement_result(row,state):
 expected=row.get('achievement_source',{})
 actual=state.get('achievement_after',{})
 if expected.get('available') and (expected.get('groups',0)>0 or expected.get('nonzero',0)>0) and (not actual.get('available') or actual.get('groups',-1)<expected['groups'] or actual.get('nonzero',-1)<expected['nonzero']):
  raise BatchError('已执行后目标数据库成就摘要未达到来源下界；未标成功。请核对所选实例，保留备份并安全重试')

def preview(root,input_path,kind,ctx):
 root=no_links(root,missing=True);root.mkdir(parents=True,exist_ok=True);no_links(root)
 b=binding(ctx);sid=uuid.uuid4().hex;stage=root/sid;stage.mkdir()
 try:
  with lease(root,True),lease(stage,True):
   originals,leaves=collect(input_path,kind);rows=[];sources=[];seen={}
   for label,body in leaves:
    sha=digest(body)
    if sha in seen:rows.append({'name':label,'status':'duplicate','reason':'相同SHA已去重','duplicate_of':seen[sha]});continue
    seen[sha]=label;n=len(sources);file=stage/f'input-{n:03d}.zip';write_new(file,body)
    source={'file':file.name,'sha256':sha,'name':label};sources.append(source)
    row={'name':label,'source_sha256':sha,'source_index':n,'status':'blocked','modules':[],'warnings':[],'key_action':'preserve'};rows.append(row)
    try:
     with checked_zip(body) as checked:
      dedicated=[n for n in checked.namelist() if n.rsplit('/',1)[-1] in MARKERS]
     p=native(ctx,['inspect','--archive',str(file),'--database',ctx['database']]);uid=p.get('uid');player=p.get('player_id');validate_plan(p,uid,player)
     if dedicated and not (p.get('progress_evidence_only') or p.get('world_level_evidence_only')):raise BatchError('恢复组件没有识别专用补充格式；拒绝按完整账号导入，请先更新累计组件')
     if type(uid)!=int or not 0<uid<2**32 or type(player)!=int or not 0<player<2**32:raise BatchError('缺少有效UID/原角色身份')
     old=current_identity(ctx['database'],uid);row.update(uid=uid,player_id=player,name=str(p.get('name') or label)[:128],target_user_id=old['user_id'] if old else None)
     special=p.get('progress_evidence_only') or p.get('world_level_evidence_only')
     row['special']=bool(special)
     row['achievement_before']=old['achievement_summary'] if old else {'available':True,'groups':0,'nonzero':0}
     counts=p.get('counts') or {}
     observed=counts.get('global_achievement_groups',0)>0
     row['achievement_source']={'available':observed and counts.get('global_achievement_diagnostic_unavailable',0)==0 and 'global_achievement_nonzero' in counts,'groups':counts.get('global_achievement_groups') if observed else None,'nonzero':counts.get('global_achievement_nonzero') if observed else None}
     warnings=p.get('warnings') or []
     row['warnings'].extend(str(v)[:1000] for v in warnings[:80])
     if len(warnings)>80:row['warnings'].append(f'另有{len(warnings)-80}项来源提示，请在原逐个预览中查看')
     row['counts']={k:v for k,v in p.get('counts',{}).items() if k in (*SAFE_COUNTS,'blessing_tree_pages','blessing_tree_nodes','blessing_tree_unknown_nodes','social_lists')}
     if old and (old['source_uid']!=uid or old['source_player_id']!=player):raise BatchError('同UID的原player_id/来源身份冲突，未选择覆盖')
     steps=[]
     if not old:
      if special:
       row['mode']='waiting_import'
       row['steps']=[{'action':'world-apply','file':file.name,'sha256':sha,'module':module_name(p)}]
       row['modules']=[row['steps'][0]['module']]
       raise BatchError('专用补充包不能创建新账号，请先提供完整账号采集包')
      if p.get('blockers'):raise BatchError('完整导入有阻塞：'+'；'.join(map(str,p['blockers']))[:800])
      row.update(mode='new',key_action='generate');steps=[{'action':'apply','file':file.name,'sha256':sha,'module':'完整新账号'}]
     else:
      row['mode']='supplement';counts=p.get('counts',{})
      if p.get('blessing_tree_evidence_only') or any(counts.get(k,0)>0 for k in SAFE_COUNTS):steps.append({'action':'world-apply','file':file.name,'sha256':sha,'module':module_name(p)})
      if not special:
       tree=stage/f'tree-{n:03d}.zip'
       if derive_tree(body,sha,uid,player,tree):
        tp=native(ctx,['inspect','--archive',str(tree),'--database',ctx['database']]);validate_plan(tp,uid,player)
        if tp.get('blessing_tree_evidence_only') and tp.get('counts',{}).get('blessing_tree_nodes',0)>0:steps.append({'action':'world-apply','file':tree.name,'sha256':digest(tree.read_bytes()),'module':'祈愿树历史'})
        else:row['warnings'].append('树来源没有当前配置可用节点，未安排此模块')
       if counts.get('social_lists',0)>0:
        if old['has_social']:row['warnings'].append('已有分类好友来源保留，未自动覆盖；本服好友/拉黑保持')
        else:steps.append({'action':'social-apply','file':file.name,'sha256':sha,'module':'缺失的分类好友来源'})
      row['warnings'].append('已有账号的钱包、装备、等级、角色和家园不替换；未知/不支持模块不伪造')
      if not steps:raise BatchError('没有可安全补充的已支持模块；当前账号与Key保留')
     row['status']='ready';row['modules']=[x['module'] for x in steps];row['counts']={k:v for k,v in p.get('counts',{}).items() if k in (*SAFE_COUNTS,'blessing_tree_pages','blessing_tree_nodes','blessing_tree_unknown_nodes','social_lists')};row['special']=bool(special);row['steps']=steps
    except Exception as e:row['reason']=str(e)[:1500]
   by_uid={}
   for row in rows:
    if row.get('uid'):by_uid.setdefault(row['uid'],[]).append(row)
   for uid,group in by_uid.items():
    full=[r for r in group if r.get('special') is False]
    if len(full)>1:
     for r in group:r['status']='blocked';r['reason']='同UID有多个不同完整快照，请只保留一个可信来源；不按时间或大小猜选'
    if len({r.get('player_id') for r in group})>1:
     for r in group:r['status']='blocked';r['reason']='同UID的多个原player_id冲突'
    elif len(full)==1 and full[0].get('mode')=='new':
     for r in group:
      if r.get('mode')=='waiting_import' and any(r.get('counts',{}).get(k,0)>0 for k in (*SAFE_COUNTS,'blessing_tree_nodes')):
       r.update(mode='supplement',status='ready',depends_on=full[0]['source_index']);r.pop('reason',None);r['warnings'].append('本批先建立同UID账号，再执行专用补充')
   files={p.name:digest(p.read_bytes()) for p in stage.iterdir() if p.is_file()}
   control={'format':'journey.private.batch-import.v1','id':sid,'binding':b,'input_path':str(input_path),'input_kind':kind,'originals':originals,'rows':rows,'files':files}
   raw=(json.dumps(control,ensure_ascii=False,separators=(',',':'))+'\n').encode();write_new(stage/'control.json',raw)
   return public_result(control,digest(raw),{})
 except Exception:
  # All created members are flat regular files; never recursively delete input.
  for p in stage.iterdir():
   no_links(p)
   if p.is_file():p.unlink()
  stage.rmdir();raise

def public_result(control,plan_sha,journal):
 rows=[]
 for row in control['rows']:
  r={k:v for k,v in row.items() if k not in ('steps','source_index')}
  progress=journal.get(str(row.get('source_index')),{})
  r.update({k:v for k,v in progress.items() if k in ('status','error','receipts','imported','key','key_error','applied_steps','achievement_after','verified')})
  rows.append(r)
 return {'batch_id':control['id'],'plan_sha256':plan_sha,'instance_database':control['binding']['instance']['database'],'instance_directory':control['binding']['instance'].get('workingDirectory'),'rows':rows,'summary':{s:sum(r['status']==s for r in rows) for s in ('ready','blocked','duplicate','success','failed','not_executed','committed_unverified','verification_failed','verified_key_pending','key_pending')},'complete':all(r['status'] in ('success','duplicate') for r in rows),'created_at':control.get('created_at')}

@contextlib.contextmanager
def opened(root,sid,plan_sha,ctx,originals=True):
 if not re.fullmatch(r'[0-9a-f]{32}',sid) or not HEX.fullmatch(plan_sha):raise BatchError('批次标识无效')
 root=no_links(root);stage=no_links(root/sid)
 with contextlib.ExitStack() as stack:
  stack.enter_context(lease(root,True));stack.enter_context(lease(stage,True))
  raw=read_file(stage/'control.json',4*MiB)
  if digest(raw)!=plan_sha:raise BatchError('批次计划已变化，请重新预览')
  control=strict_json(raw)
  if control.get('id')!=sid or control.get('binding')!=binding(ctx):raise BatchError('所选实例/引擎/配置已变化，请重新预览')
  for name,h in control['files'].items():
   if '/' in name or '\\' in name:raise BatchError('暂存清单路径无效')
   stack.enter_context(lease(stage/name))
   if digest(read_file(stage/name))!=h:raise BatchError('暂存来源已变化，请重新预览')
  # Selected originals must still match the exact previewed bytes.
  for f in control['originals'] if originals else []:
   stack.enter_context(lease(f['path']))
   if digest(read_file(f['path']))!=f['sha256']:raise BatchError('原采集/合集文件已变化，请重新预览')
  yield stage,control

def apply(root,sid,plan_sha,ctx):
 with opened(root,sid,plan_sha,ctx) as (stage,control):
  journal_path=stage/'journal.json'
  journal=strict_json(read_file(journal_path,4*MiB)) if journal_path.exists() else {}
  for row in sorted(control['rows'],key=lambda r:0 if r.get('mode')=='new' else 1):
   if row['status']=='duplicate':continue
   index=str(row['source_index']);state=journal.setdefault(index,{'status':'not_executed','applied_steps':[],'receipts':[]})
   if row['status']!='ready':state.update(status='not_executed',error=row.get('reason','预览阻塞'));continue
   if state['status']=='success':continue
   try:
    old=current_identity(ctx['database'],row['uid'])
    if row['mode']=='supplement' and (not old or old['source_uid']!=row['uid'] or old['source_player_id']!=row['player_id']):raise BatchError('当前UID/原角色身份已变化，未执行')
    for number,step in enumerate(row['steps']):
     signature=step['action']+':'+step['sha256']
     if signature in state['applied_steps']:continue
     p=native(ctx,['inspect','--archive',str(stage/step['file']),'--database',ctx['database']]);validate_plan(p,row['uid'],row['player_id'])
     if p['sha256']!=step['sha256']:raise BatchError('预览散列不一致，未执行')
     receipt=native(ctx,[step['action'],'--archive',str(stage/step['file']),'--database',ctx['database'],'--instance',ctx['workingDirectory'],'--digest',step['sha256'],'--instance-id',control['binding']['instance_id'],'--batch-id',sid,'--step-id',f"{index}.{number}-{step['action']}"])
     state['applied_steps'].append(signature);state['receipts'].append({k:receipt[k] for k in ('uid','backup','target_user_id','target_database','target_instance','blessing_tree_nodes_added','shop_purchase_grids','achievement_before','achievement_source','achievement_after') if k in receipt})
     if row['mode']=='new':state['imported']=True
     state.update(status='committed_unverified',verified=False)
     atomic_json(journal_path,journal)
    saved=current_identity(ctx['database'],row['uid'])
    if not saved or saved['source_uid']!=row['uid'] or saved['source_player_id']!=row['player_id']:raise BatchError('目标身份读回不一致')
    state['achievement_after']=saved['achievement_summary']
    verify_achievement_result(row,state)
    state['verified']=True
    state['status']='verified_key_pending' if row['mode']=='new' and not state.get('key') else 'success'
    state.pop('error',None)
   except Exception as e:
    state.update(status='verification_failed' if state.get('applied_steps') else 'failed',verified=False,error=str(e)[:1500])
   atomic_json(journal_path,journal)
  atomic_json(journal_path,journal)
  return public_result(control,plan_sha,journal)

def key_state(root,sid,plan_sha,ctx,uid,result=None):
 with opened(root,sid,plan_sha,ctx,originals=False) as (stage,control):
  journal=strict_json(read_file(stage/'journal.json',4*MiB))
  row=next((r for r in control['rows'] if r.get('uid')==uid and r.get('mode')=='new'),None)
  if not row:raise BatchError('该UID不是本批新建账号，未操作凭据')
  state=journal.get(str(row['source_index']),{})
  old=current_identity(ctx['database'],uid)
  if not state.get('imported') or not old or old['source_uid']!=uid or old['source_player_id']!=row['player_id']:raise BatchError('数据库尚未成功导入该身份，不能生成Key')
  if not state.get('verified') or state.get('status') not in ('verified_key_pending','key_pending','success'):
   raise BatchError('存档尚未通过读回核验，不能生成 Key')
  state['achievement_after']=old['achievement_summary']
  verify_achievement_result(row,state)
  if result is None:
   state['status']='key_pending'
   atomic_json(stage/'journal.json',journal)
   name=state.get('credential_file')
   if not name:
    name='.credential-'+uuid.uuid4().hex+'.secret';file=stage/name
    nonce=uuid.uuid4().hex+uuid.uuid4().hex
    # Allocate durable rescue capacity before the SDK creates a one-time code.
    header=('journey-private-credential-v1:'+nonce+'\n').encode().ljust(256,b'\0')
    write_new(file,header+b'\0'*(4096-256))
    s=file.stat();state.update(credential_file=name,credential_inode=str(s.st_ino),credential_device=str(s.st_dev),credential_nonce=nonce)
    atomic_json(stage/'journal.json',journal)
   file=no_links(stage/name);s=file.stat()
   if str(s.st_ino)!=state['credential_inode'] or str(s.st_dev)!=state['credential_device'] or s.st_size!=4096:raise BatchError('凭据救援暂存身份已变化，未创建凭据')
   if not re.fullmatch('[0-9a-f]{64}',state.get('credential_nonce','')):raise BatchError('凭据暂存格式不匹配，请保留当前记录并重新核对')
   return {'path':str(file),'nonce':state['credential_nonce']}
  if set(result)-{'path','uid','name','existing','api','error'} or result.get('uid',uid)!=uid:raise BatchError('Key结果不匹配')
  if result.get('error'):state.update(status='key_pending',key_error=str(result['error'])[:1000])
  else:state.update(status='success',key={k:v for k,v in result.items() if k in ('path','uid','name','existing','api')});state.pop('key_error',None)
  atomic_json(stage/'journal.json',journal)
  return public_result(control,plan_sha,journal)

def status(root,sid,plan_sha,ctx):
 with opened(root,sid,plan_sha,ctx,originals=False) as (stage,control):
  journal=strict_json(read_file(stage/'journal.json',4*MiB)) if (stage/'journal.json').exists() else {}
  return public_result(control,plan_sha,journal)

def cleanup(root,sid):
 if not re.fullmatch(r'[0-9a-f]{32}',sid):raise BatchError('无效暂存标识')
 root=no_links(root);stage=no_links(root/sid)
 with lease(root,True),lease(stage,True):
  control=strict_json(read_file(stage/'control.json',4*MiB))
  if control.get('id')!=sid:raise BatchError('暂存所有权不匹配')
  journal=strict_json(read_file(stage/'journal.json',4*MiB)) if (stage/'journal.json').exists() else {}
  for state in journal.values():
   if (state.get('imported') or state.get('credential_file')) and not state.get('key'):
    raise BatchError('旧批次已导入、Key待导出；暂存与救援码已保留，请回原实例及组件完成后再选择新批次')
   if state.get('applied_steps') and state.get('status')!='success':
    raise BatchError('旧批次已有部分补充未完成，请回原实例重试；暂存未删除')
  allowed=set(control['files'])|{'control.json','journal.json'}
  for state in journal.values():
   if state.get('credential_file'):
    name=state['credential_file']
    if not re.fullmatch(r'\.credential-[0-9a-f]{32}\.secret',name):raise BatchError('凭据暂存名无效')
    file=no_links(stage/name);s=file.stat()
    if str(s.st_ino)!=state['credential_inode'] or str(s.st_dev)!=state['credential_device']:raise BatchError('凭据暂存所有权改变，保留待审')
    allowed.add(name)
  for p in stage.iterdir():
   no_links(p)
   if p.name not in allowed or not p.is_file():raise BatchError('暂存含未知文件，保留待审，不扩大清理范围')
  for p in stage.iterdir():no_links(p);p.unlink()
 stage.rmdir()
 return {'cleaned':True}

def main():
 p=argparse.ArgumentParser();p.add_argument('action',choices=['preview','apply','cleanup','status','reserve-key','record-key']);p.add_argument('--root',required=True);p.add_argument('--context');p.add_argument('--input');p.add_argument('--kind',choices=['file','folder'],default='file');p.add_argument('--id');p.add_argument('--digest');p.add_argument('--uid',type=int);p.add_argument('--result');a=p.parse_args()
 if a.action=='cleanup':result=cleanup(Path(a.root),a.id)
 else:
  ctx=strict_json(a.context)
  if a.action=='preview':result=preview(Path(a.root),Path(a.input),a.kind,ctx)
  elif a.action=='apply':result=apply(Path(a.root),a.id,a.digest,ctx)
  elif a.action=='status':result=status(Path(a.root),a.id,a.digest,ctx)
  else:result=key_state(Path(a.root),a.id,a.digest,ctx,a.uid,strict_json(a.result) if a.action=='record-key' else None)
 print(json.dumps(result,ensure_ascii=False,separators=(',',':')))
if __name__=='__main__':
 try:main()
 except Exception as e:print(str(e),file=sys.stderr);sys.exit(1)
