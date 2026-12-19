import Health from './Health.jsx'
import React, { useCallback, useEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  Activity, Archive, ArrowDownToLine, ArrowRight, Box, CalendarDays, CircleCheck, CircleHelp, FileJson, FolderOpen,
  HardDrive, KeyRound, Layers, Library, Play, Radio, ScanLine, Server, ShieldCheck, Square, Swords, X, Settings, ChevronRight, Gamepad2, Users, Mail
} from 'lucide-react'
import './style.css'
import { equipmentLabel } from './capture-presentation.mjs'
import { ClientConnection, ServerConnection } from './connection-setup.jsx'
import GardenImport from './garden-import.jsx'
import ClientUpdate from './client-update.jsx'
import Activities from './activities.jsx'
import BatchImportPanel from './BatchImportPanel.jsx'
import OnlinePlayersPanel from './OnlinePlayersPanel.jsx'
import RemotePanel from './RemotePanel.jsx'
import HostEvents from './HostEvents.jsx'
import ServerMailPanel from './ServerMailPanel.jsx'
import { artwork, roleArt, portraits, ArtHero, ArtLink, ArtHeading } from './artwork.jsx'

const ROLE = 'server'
const ROLE_INFO = {
  server: { name: '服务端管理', icon: Server, tabs: [['overview', '运行概览', Activity], ['online', '在线玩家', Users], ['remote', '远程管理', ShieldCheck], ['mail', '全服邮件', Mail], ['events', '烟花与公告', Radio], ['activities', '活动档期', CalendarDays], ['releases', '资源发布', Layers], ['storage', '账号与存档', Archive], ['updates', '版本更新', Settings]] },
  client: { name: '游戏启动器', icon: Box, tabs: [['single', '单机游玩', Gamepad2], ['overview', '连接与启动', Play], ['settings', '客户端设置', FolderOpen]] },
  capture: { name: '账号采集工具', icon: Radio, tabs: [['overview', '采集与核对', ScanLine], ['gardens', '装修采集', Library], ['scenes', '本人场景', Layers], ['exploration', '探索证据', Activity], ['settings', '工具设置', FolderOpen]] }
}

function Button({ icon: Icon, kind = 'secondary', children, ...props }) {
  return <button className={'button ' + kind} type="button" {...props}>{Icon && <Icon size={17} />}{children}</button>
}
function Card({ icon: Icon, title, help, children, className = '' }) {
  return <section className={'card ' + className}>
    <div className="card-head"><div className="card-icon"><Icon size={19} /></div>
      <div><h2>{title}</h2>{help && <p>{help}</p>}</div></div>
    {children}
  </section>
}
function Value({ label, value }) {
  return <div className="value"><span>{label}</span><strong title={typeof value === 'string' ? value : undefined}>{value || '—'}</strong></div>
}
function Field({ label, children }) {
  return <label className="field"><span>{label}</span>{children}</label>
}
function Empty({ children }) {
  return <div className="empty"><CircleHelp size={17} /><span>{children}</span></div>
}

function App() {
  const [selectedArt, setSelectedArt] = useState(() => { try { return localStorage.getItem('launcher-art') || 'train' } catch { return 'train' } })
  const clientArt = artwork[selectedArt]?.image ? artwork[selectedArt] : artwork.train
  const [state, updateState] = useState({})
  const [tab, setTab] = useState(ROLE === 'client' ? 'single' : 'overview')
  useEffect(() => {
    if (ROLE === 'capture' && new URLSearchParams(location.search).get('autoCapture') === '1' && state.captureResumePurpose === 'gardens') setTab('gardens')
  }, [state.captureResumePurpose])
  const [busy, setBusy] = useState('')
  const [toast, setToast] = useState(null)
  const [doctor, setDoctor] = useState(null)
  const [installed, setInstalled] = useState(null)
  const [audit, setAudit] = useState(null)
  const [migration, setMigration] = useState(null)
  const [importPreview, setImportPreview] = useState(null)
  const [importReceipt, setImportReceipt] = useState(null)
  const [replaceExisting, setReplaceExisting] = useState(false)
  const [uid, setUID] = useState('')
  const [version, setVersion] = useState('')
  const [targetVersion, setTargetVersion] = useState('2026-10-21-14-05-50')
  const [peer, setPeer] = useState('')
  const [port, setPort] = useState('11003')
  const [consent, setConsent] = useState(false)
  const [dispatchHost, setDispatchHost] = useState('127.0.0.1')
  const [dispatchPort, setDispatchPort] = useState('18080')
  const [dispatchUrl, setDispatchUrl] = useState('')
  const [connection, setConnection] = useState(null)
  const active = useRef(false)
  const config = state.config
  const settings = ROLE_INFO[ROLE]
  useEffect(() => { document.title = ROLE_INFO[ROLE].name }, [])
  useEffect(() => { setDispatchUrl(state.config?.dispatchUrl || ''); setConnection(null) }, [state.config?.path])
  const refresh = useCallback(async () => {
    const result = await window.desktop.act('state')
    if (result.value) updateState(result.value)
  }, [])

  useEffect(() => {
    let polling=false,again=false
    async function sync(){
      if(polling){again=true;return}
      polling=true
      try{do{again=false;await refresh()}while(again)}catch{}finally{polling=false}
    }
    sync()
    const unsubscribe = window.desktop.onChange(sync)
    const timer = setInterval(() => { if (!document.hidden) sync() }, 1800)
    return () => { unsubscribe(); clearInterval(timer) }
  }, [refresh])

  async function act(action, args, success) {
    if (active.current) return
    active.current = true
    setBusy(action)
    setToast(null)
    if (action === 'audit-migration') setMigration(null)
    try {
      const { value, error } = await window.desktop.act(action, args)
      if (error) throw new Error(error)
      if (value) {
        if (action === 'doctor') setDoctor(value)
        if (action === 'sync') setInstalled(value)
        if (action === 'analyze') setAudit(value)
        if (action === 'audit-migration') setMigration(value)
        if (action === 'import-preview') { setImportPreview(value); setImportReceipt(null); setReplaceExisting(false); if (value.kind !== 'garden') setUID(String(value.uid)) }
        if (action === 'import-apply' || action === 'import-world-history') { setImportReceipt(value); setImportPreview(null); setReplaceExisting(false) }
        if (action === 'check-connection') setConnection(value)
        if (['create', 'select-config'].includes(action)) { setDoctor(null); setInstalled(null); setConnection(null) }
      }
      if (success && value !== false) {
        const message = typeof success === 'function' ? success(value) : success
        if (message) setToast({ message })
      }
      await refresh()
      return value
    } catch (err) {
      setToast({ error: true, message: err.message })
    } finally {
      active.current = false
      setBusy('')
    }
  }

  const blocked = Boolean(busy)
  const actionButton = (action, label, icon, options = {}) => <Button kind={options.kind} icon={icon}
    data-action={action} disabled={blocked || options.disabled} onClick={() => act(action, options.args, options.success)}>
    {busy === action ? '处理中…' : label}</Button>
  const chooseConfig = actionButton('select-config', '选择配置', FileJson)
  const openFolder = config && actionButton('open-config-folder', '打开配置目录', FolderOpen)
  const runStatus = state.listening ? '运行中' : state.running ? '启动中' : '已停止'
  const captureStatus = ({ starting: '正在启动', recording: '正在采集', saving: '正在保存', analyzing: '正在解析' })[state.recording] || (state.captureReport ? '结果已就绪' : '等待采集')
  const connectionStatus = ({ connecting: '正在连接服务器', connected: '已连接服务器', reconnecting: '网络中断，正在恢复', expired: '连接已失效，请重新进入' })[state.gameNetwork]
  const status = ROLE === 'server' ? runStatus : ROLE === 'client' ? (state.offline?.phase || (tab === 'single' ? state.offline?.saves?.length ? '单机存档已就绪' : '单机模式' : state.gameRunning ? connectionStatus || '游戏程序运行中' : config ? '配置已加载' : '等待连接')) : captureStatus
  const on = ROLE === 'server' ? state.listening : ROLE === 'client' ? state.offline?.running || config : state.recording === 'recording'

  const serverViews = {
    updates: <ClientUpdate state={state} busy={busy || state.running} act={act} />,
    online: <OnlinePlayersPanel running={Boolean(state.running)} instance={config?.path} />,
    remote: <RemotePanel instance={config?.path} />,
    events: <HostEvents key={String(config?.path)+Boolean(state.running)} running={Boolean(state.running)} instance={config?.path}/>,
    mail: <ServerMailPanel key={String(config?.path)+'/'+Boolean(state.running)} running={Boolean(state.running)} instance={config?.path} />,
    overview: <>
      <ArtHero art={artwork.morning} eyebrow="属于大家的开放空间" title="服务端总览" description="让每一段旅程，都有安心停靠的地方。">
        <div className="actions">
        {state.running ? actionButton('stop', '停止服务', Square, { kind: 'hero-primary', success: '服务已停止' })
          : actionButton('start', '启动服务', Play, { kind: 'hero-primary', disabled: !config })}
        {actionButton('doctor', '检查配置', ShieldCheck, { kind: 'hero-ghost', disabled: !config || !state.publicKey })}
        </div>
      </ArtHero>
      <Health act={act} state={state} busy={busy}/>
      <div className="world-status-strip"><div><span className={'inline-dot ' + (state.listening ? 'ok' : '')} /><span>服务状态</span><strong>{runStatus}</strong></div><div><span>资源分发</span><strong>{config ? config.tls ? 'HTTPS' : 'HTTP' : '等待配置'}</strong></div><div><span>游戏网关</span><strong>{config?.lolo ? '已接入' : '等待接入'}</strong></div></div>
      <div className="art-links"><ArtLink art={artwork.train} title="管理资源包" description="统一资源，随时同步" onClick={() => setTab('releases')} /><ArtLink art={artwork.night} title="查看账号存档" description="保留每一次冒险" onClick={() => setTab('storage')} /></div>
      <div className="grid">
        <Card icon={Server} title="监听地址" help={config?.path || '选择已有配置，或创建本机测试配置。'}>
          <div className="values"><Value label="下载与登录" value={config?.listen} /><Value label="票据验证" value={config?.verifier} />
            <Value label="游戏网关" value={config?.lolo ? '已配置游戏服务' : '未配置'} /></div>
          <div className="actions">{chooseConfig}{openFolder}</div>
        </Card>
        <Card icon={ShieldCheck} title="部署检查" help="核对签名数据包、账号文件、证书和网关接入。">
          <div className="values"><Value label="签名公钥" value={state.publicKey ? state.publicKey.split(/[\\/]/).at(-1) : '未选择'} />
            <Value label="传输" value={config ? (config.tls ? 'HTTPS' : 'HTTP') : ''} /></div>
          <div className="actions">{actionButton('select-key', '选择公钥', KeyRound)}
            {actionButton('create', '创建本机测试配置', Box, { disabled: state.running,
              success: value => value && '已创建。客户端请选择 ' + value.client })}</div>
        </Card>
      </div>
      {doctor && <div className="result"><CircleCheck size={20} /><div><strong>部署检查通过</strong><p>
        {doctor.release?.client_version} · 资源版本 {doctor.release?.version}{doctor.tls_expires && ' · 证书有效期 ' + doctor.tls_expires}
      </p>{doctor.game_listen && <p>游戏本地监听 · {doctor.game_listen}</p>}{doctor.game_advertised && <p>游戏公布地址 · {doctor.game_advertised}</p>}
      {doctor.dispatch_listen && <p>调度本地监听 · {doctor.dispatch_listen}</p>}</div></div>}
    </>,
    releases: <>
      <ArtHeading title="资源发布" description="为指定客户端版本构建并签名统一数据包。" art={artwork.design} />
      <Card icon={Layers} title="发布数据包" help="选择资源目录和本机签名私钥。每次发布时递增资源版本。">
        <div className="form-grid">
          <Field label="资源版本"><input value={version} inputMode="numeric" placeholder="例如 2" onChange={e => setVersion(e.target.value)} /></Field>
          <Field label="客户端程序版本"><input value={targetVersion} onChange={e => setTargetVersion(e.target.value)} /></Field>
        </div>
        <div className="actions">{actionButton('publish', '选择资源并发布', Layers, { kind: 'primary', disabled: !config,
          args: { version, clientVersion: targetVersion }, success: result => result && '已发布资源版本 ' + result.version })}</div>
      </Card>
    </>,
    activities: <Activities key={config?.path || config?.name || ''} act={act} busy={busy} disabled={!config} />,
    storage: <>
      <ArtHeading title="账号与存档" description="按游戏昵称、UID 或登记名查询玩家，核对后私发连接码。" art={artwork.harbor} />
      <ServerConnection state={state} busy={busy} act={act} uid={uid} setUID={setUID} />
      <BatchImportPanel act={act} busy={busy} running={state.running} configured={Boolean(config?.lolo)} />
      <Card icon={Archive} title="逐个导入账号与家园（高级）" help="选择 ZIP 备份。账号导入后自动生成联机 Key；家园包可另选接收账号。">
        <div className="actions">{actionButton('import-preview', '选择备份并预览', FileJson, { disabled: !config?.lolo })}</div>
        {importPreview?.kind === 'garden' ? <GardenImport key={importPreview.sha256} preview={importPreview} running={state.running} busy={busy} act={act} /> : importPreview && <div className="result"><Archive size={20} /><div>
          <strong>{importPreview.name || '账号备份'}</strong>
          <p>UID {importPreview.uid}</p>
          <div className="import-counts">{Object.entries({ characters: '角色', weapons: '武器', armor: '护甲', posters: '装备海报', pets: '宠物', furniture_objects: '家园家具' }).map(([key, label]) => <Value key={key} label={label} value={String(importPreview.counts[key] || 0)} />)}</div>
          <details className="import-notes"><summary>查看采集与恢复详情</summary>
          <p>原内部角色 ID · {importPreview.player_id}　本地编号 · {importPreview.target_user_id || '导入时创建'}</p>
          <div className="form-grid">{Object.entries({ scenes: '场景', dungeons: '副本编号', life_professions: '生活职业', life_skills: '生活技能', life_achievements: '生活成就', life_rewarded_achievements: '已领奖记录', social_contacts: '社交资料', global_achievement_groups:'全局成就组', poster_illustrations:'映像图鉴', abyss_snapshots:'深渊来源', gacha_snapshots:'卡池来源',manual_abyss_stages:'人工普通通关层',manual_abyss_entry_prerequisites:'人工入口前置',blessing_tree_pages:'祈愿树期数',blessing_tree_nodes:'祈愿树节点',blessing_tree_unknown_nodes:'未匹配树节点' }).map(([key, label]) => <Value key={key} label={label} value={String(importPreview.counts[key] || 0)} />)}</div>
          <p>{importPreview.snapshot_policy}</p>
          <p>星云树 {importPreview.counts.nebula_pages || 0} 页 · 已激活 {importPreview.counts.nebula_active_nodes || 0} 节点 · 已领奖 {importPreview.counts.nebula_rewarded_achievements || 0} 项；全局收集 {importPreview.counts.global_collected_ids || 0} 项；挑战用时 {importPreview.counts.self_challenge_times || 0} 条。</p>
          {Boolean(importPreview.counts.dungeon_conflicts) && <p>跨地图重复副本 · {importPreview.counts.dungeon_conflicts} 个编号（{importPreview.dungeon_conflicts?.join('、')}），分别保存。</p>}
          {importPreview.warnings?.map((warning, i) => <p key={i}>{warning}</p>)}
          </details>
          {importPreview.blockers?.map((issue, i) => <p key={'blocker-' + i}>{issue}</p>)}
          {importPreview.requires_replace && !importPreview.progress_evidence_only && !importPreview.world_level_evidence_only && <label className="consent"><input type="checkbox" checked={replaceExisting} onChange={e => setReplaceExisting(e.target.checked)} />更新这个 UID 的已有账号；未观测到的其他物品和模块继续保留</label>}
          <div className="actions">{actionButton('import-apply', '备份并导入', ArrowDownToLine, { kind: 'primary', disabled: state.running || importPreview.world_level_evidence_only || importPreview.progress_evidence_only || Boolean(importPreview.blockers?.length) || importPreview.requires_replace && !replaceExisting, args: { replaceExisting }, success: '账号已导入，原数据库已备份' })}</div>
          {importPreview.requires_replace && ['nebula_pages','global_collected_ids','scenic_and_battle_flags','timed_challenges','world_riddles','world_level_snapshots','global_achievement_groups','poster_illustrations','abyss_snapshots','gacha_snapshots','manual_abyss_stages','blessing_tree_nodes'].some(key=>importPreview.counts?.[key]>0) && <div className="actions">{actionButton('import-world-history',importPreview.blessing_tree_evidence_only ? '仅补充祈愿树历史' : '仅补充历史与玩法进度',Archive,{disabled:state.running,success:'历史已补充，物品、等级和家园保留'})}</div>}
          {state.running && <p>当前服务运行中，可以预览；停止服务后才能导入。</p>}
        </div></div>}
        {importReceipt && <div className="result"><CircleCheck size={20} /><div><strong>{importReceipt.blessing_tree_only ? '祈愿树历史补充完成' : importReceipt.progress_only ? '进度补充完成' : importReceipt.kind === 'garden' ? '家园导入完成' : '账号恢复完成'}</strong><p>UID {importReceipt.uid}{importReceipt.kind === 'garden' ? ' · ' + importReceipt.furniture + ' 件家具' : ''}</p><p>{importReceipt.blessing_tree_only ? '仅合并已记录的祈愿树节点，已有节点、钱包、装备、家园和联机 Key 保留；未自动领奖。' : importReceipt.progress_only ? '历史与玩法进度已补充，原物品、家园、世界历史和联机 Key 保留。' : importReceipt.kind === 'garden' ? '启动服务后回家，即可查看新布局。' : importReceipt.connection_key ? '联机 Key 已自动生成，可在下方领取。' : importReceipt.key_warning}</p><details className="import-notes"><summary>备份与导入记录</summary><p>{importReceipt.backup}</p>{importReceipt.receipt_warning && <p>{importReceipt.receipt_warning}</p>}</details></div></div>}
      </Card>
      <details className="maintenance-tools"><summary>备份与维护</summary>
      <div className="grid">
        <Card icon={KeyRound} title="旧版访问码与账号初始化" help="创建访问码后，停服初始化新账号的昵称。已有服务需重启后读取新增账号。">
          <Field label="玩家 UID"><input value={uid} inputMode="numeric" placeholder="输入 UID" onChange={e => setUID(e.target.value)} /></Field>
          <div className="actions">{actionButton('account', '创建访问码', KeyRound, { kind: 'primary', disabled: !config, args: { uid }, success: value => value && '访问码已保存' })}
            {actionButton('initialize-player', '初始化游戏账号', Box, {
              disabled: !config || state.running, args: { uid },
              success: value => value && (value.changed ? '游戏账号已初始化，原数据库已备份' : '游戏账号已有昵称')
            })}</div>
        </Card>
        <Card icon={HardDrive} title="存档备份" help="恢复演练会在选定目录中生成副本。">
          <div className="actions">{[
            ['backup', '创建快照', Archive], ['verify', '校验快照', ShieldCheck], ['stage-restore', '生成恢复副本', FolderOpen]
          ].map(([mode, label, icon]) => <React.Fragment key={mode}>{actionButton('snapshot', label, icon,
            { args: { mode }, disabled: mode === 'backup' && !config, success: value => value && (value.path || '快照校验通过') })}</React.Fragment>)}</div>
        </Card>
      </div>
      <Card icon={Swords} title="装备迁移核对" className="migration-card" help="按装备标识对照账号备份和游戏存档，报告采集到却未入库的武器、护甲。">
        <div className="actions">{actionButton('audit-migration', '核对已导入的装备', ShieldCheck, { disabled: !state.toolkit })}</div>
        {migration && <Migration result={migration.migration} errors={migration.decode_errors} input={migration.input} />}
      </Card>
      </details>
    </>
  }

  const panel = serverViews[tab]
  return <div className={"desktop role-" + ROLE} style={{ '--ambient-art': `url("${roleArt[ROLE].blur}")` }}>
    <aside>
      <div className="brand"><div className="brand-icon"><img src={portraits[{server:4,client:0,capture:2}[ROLE]]} alt="" /></div><div><b>{settings.name}</b><span>{{server:'服务与数据',client:'单机与联机',capture:'账号备份'}[ROLE]}</span></div></div>
      {ROLE === 'client' && <div className="game-library-label">游戏模式<span>02</span></div>}
      <nav aria-label="工具选项">{settings.tabs.map(([key, label, Icon]) =>
        <button type="button" key={key} onClick={() => setTab(key)} aria-current={tab === key ? 'page' : undefined}>
          <Icon size={18} /><span>{label}</span>{ROLE === 'client' && key === 'settings' && state.clientUpdate?.phase === 'available' && <small className="update-badge">更新</small>}{tab === key && <ArrowRight className="nav-arrow" size={14} />}</button>)}</nav>
      <div className="sidebar-memory"><img src={roleArt[ROLE].thumb} alt="" /><div><small>每一次相遇，都值得珍藏</small><strong>{roleArt[ROLE].title}</strong><span>OPEN SPACE · MEMORIES</span></div></div>
      <div className="app-credit"><span>版本 {state.version || '0.5.2'}{state.releaseChannel === 'test' && ' · 测试版'}</span><button type="button" onClick={() => setToast({ message: '感谢 YCLiuge（OF_SF、OF_Contracts）、Lolo、of-ps 和 miaomiao-launcher 的作者与测试者。许可见随包说明。' })}>致谢</button></div>
    </aside>
    <main>
      <header><div className="breadcrumb"><span>{settings.name}</span><ChevronRight size={13} /><strong>{settings.tabs.find(([key]) => key === tab)[1]}</strong></div>
        <div className={'status ' + (on ? 'on' : '')}><span />{status}</div></header>
      <div className="content">
        {(state.configError || state.serviceError) && <div className="notice error" role="alert">{state.configError || state.serviceError}</div>}
        {panel}
      </div>
      {toast && <div className={'notice toast ' + (toast.error ? 'error' : '')} role={toast.error ? 'alert' : 'status'}>
        {!toast.error && <CircleCheck size={19} />}{toast.message}<button type="button" aria-label="关闭提示" onClick={() => setToast(null)}><X size={16} /></button></div>}
    </main>
  </div>
}

function Equipment({ audit }) {
  return <div className="audit">
    {Object.entries(audit.equipment).map(([kind, item]) => <div className="audit-row" key={kind}>
      <div><strong>{kind === 'weapon' ? '武器' : '护甲'}</strong><p>列表 {item.snapshot} 件 · 全部来源 {item.observed} 件</p></div>
      <div className={'audit-count ' + (item.quantity_matches || item.matches || item.list_matches ? 'on' : '')}>
        {equipmentLabel(item)}
        <span>报送 {item.reported.length ? item.reported.join(' / ') : '—'}</span>
      </div>
    </div>)}
    <p className="audit-note">穿戴响应 {audit.sources.equipped} 条 · 背包推送 {audit.sources.pack} 条
      {audit.decode_errors > 0 && ' · 解码异常 ' + audit.decode_errors + ' 条'}</p>
    {audit.accounts > 1 && <Empty>文件包含多个账号，请按账号分别采集。</Empty>}
  </div>
}

function Migration({ result, errors, input }) {
  if (!result.found) return <p className="migration-identity">该数据库里没有 UID {result.uid} 的存档。</p>
  return <div className="audit">
    <p className="migration-identity">UID {result.uid} · {input.split(/[\\/]/).at(-1)}{errors > 0 && ' · 解码异常 ' + errors + ' 条'}</p>
    {Object.entries(result.equipment).map(([kind, row]) => <div className="audit-row" key={kind}>
      <div><strong>{kind === 'weapon' ? '武器' : '护甲'}</strong><p>采集包 {row.captured} 件 · 存档 {row.saved} 件</p></div>
      <div className={'audit-count ' + (row.captured && !row.missing ? 'on' : '')}>
        {row.captured ? (row.missing ? '未入库 ' + row.missing + ' 件' : '所采集均已入库') : '采集包未见此类装备'}
      </div>
    </div>)}
  </div>
}

createRoot(document.getElementById('root')).render(<App />)
