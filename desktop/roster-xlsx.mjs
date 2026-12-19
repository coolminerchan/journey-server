import { crc32, deflateRawSync } from 'node:zlib'

const xml = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>'
const sheetNS = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const relNS = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const packageNS = 'http://schemas.openxmlformats.org/package/2006'
const types = 'application/vnd.openxmlformats-officedocument.spreadsheetml.'
const headers = ['游戏昵称', '玩家 UID', '登记名', '连接码状态', '昵称状态']
const states = new Map([['named', '已设置'], ['default', '默认昵称'], ['missing', '未建角色'], ['unavailable', '暂不可用']])

// The package only has six known XML entries, all well below the ZIP32 limits.
function archive(parts) {
  const local = [], index = []
  let offset = 0
  for (const [path, part] of Object.entries(parts)) {
    const name = Buffer.from(path), raw = Buffer.from(xml + part)
    const data = deflateRawSync(raw, { level: 4 })
    const entry = Buffer.alloc(30)
    entry.writeUInt32LE(0x04034b50)
    entry.writeUInt16LE(20, 4)
    entry.writeUInt16LE(8, 8)
    entry.writeUInt16LE(33, 12) // 1980-01-01
    entry.writeUInt32LE(crc32(raw), 14)
    entry.writeUInt32LE(data.length, 18)
    entry.writeUInt32LE(raw.length, 22)
    entry.writeUInt16LE(name.length, 26)
    const directory = Buffer.alloc(46)
    directory.writeUInt32LE(0x02014b50)
    directory.writeUInt16LE(20, 4)
    entry.copy(directory, 6, 4)
    directory.writeUInt32LE(offset, 42)
    local.push(entry, name, data)
    index.push(directory, name)
    offset += entry.length + name.length + data.length
  }
  const directory = Buffer.concat(index), end = Buffer.alloc(22)
  end.writeUInt32LE(0x06054b50)
  end.writeUInt16LE(index.length / 2, 8)
  end.writeUInt16LE(index.length / 2, 10)
  end.writeUInt32LE(directory.length, 12)
  end.writeUInt32LE(offset, 16)
  return Buffer.concat([...local, directory, end])
}

function escapeText(value) {
  if (typeof value !== 'string' || value.length > 320) throw Error('昵称或登记名格式异常，已取消导出。')
  return value.toWellFormed()
    .replace(/[\u0000-\u0008\u000B\u000C\u000E-\u001F\uFFFE\uFFFF]/gu, '\uFFFD')
    .replace(/_(?=[xX][\da-fA-F]{4}_)/g, '_x005F_')
    .replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('\r', '&#13;')
}

// Explicit inline strings keep IDs, leading whitespace and formula-like names literal.
function cell(ref, value, style) {
  return '<c r="' + ref + '" s="' + style + '" t="inlineStr"><is><t xml:space="preserve">' +
    escapeText(value) + '</t></is></c>'
}

function worksheet(players) {
  if (!Array.isArray(players) || players.length > 10000) throw Error('名单格式或人数超出范围。')
  const range = 'A1:E' + (players.length + 1)
  const rows = ['<row r="1" ht="31" customHeight="1">' +
    headers.map((text, i) => cell('ABCDE'[i] + 1, text, 1)).join('') + '</row>']
  const seen = new Set()
  // No raw records are serialized. Keep the export projection independent of future fields.
  for (const {uid, nickname, name, disabled, nicknameState} of players) {
    if (!Number.isInteger(uid) || uid <= 0 || uid > 0xffffffff || seen.has(uid) ||
         typeof disabled !== 'boolean' || !states.has(nicknameState)) throw Error('玩家 UID 或状态异常，已取消导出。')
    seen.add(uid)
    const n = rows.length + 1, style = n % 2 === 0 ? 2 : 3
    rows.push('<row r="' + n + '">' +
      cell('A' + n, nicknameState === 'named' ? nickname : '', style) +
      cell('B' + n, String(uid), style + 2) +
      cell('C' + n, name, style) +
      cell('D' + n, disabled ? '已撤销' : '可用', disabled ? 7 : 6) +
      cell('E' + n, states.get(nicknameState), nicknameState === 'named' ? 6 : nicknameState === 'unavailable' ? 7 : 8) +
      '</row>')
  }
  const cols = [34, 21, 34, 19, 19].map((width, i) =>
    '<col min="' + (i+1) + '" max="' + (i+1) + '" width="' + width + '" customWidth="1"/>').join('')
  return '<worksheet xmlns="' + sheetNS + '"><sheetPr><tabColor rgb="FF106D68"/></sheetPr>' +
    '<dimension ref="' + range + '"/><sheetViews><sheetView workbookViewId="0" showGridLines="0">' +
    '<pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/>' +
    '<selection pane="bottomLeft" activeCell="A2" sqref="A2"/></sheetView></sheetViews>' +
    '<sheetFormatPr defaultRowHeight="23"/><cols>' + cols + '</cols><sheetData>' + rows.join('') +
    '</sheetData><autoFilter ref="' + range + '"/></worksheet>'
}

function styles() {
  const fonts = ['25394B', 'FFFFFF', '116451', '973C34', '86520F'].map((rgb, i) =>
    '<font>' + (i === 1 ? '<b/>' : '') + '<sz val="11"/><color rgb="FF' + rgb + '"/><name val="Microsoft YaHei"/></font>').join('')
  const fills = ['145B61', 'F0F5F8', 'DCF4EC', 'FDE9E8', 'FFF2D4'].map(rgb =>
    '<fill><patternFill patternType="solid"><fgColor rgb="FF' + rgb + '"/><bgColor indexed="64"/></patternFill></fill>').join('')
  const base = '<xf numFmtId="0" fontId="0" fillId="0" borderId="0"/>'
  const formats = [[1,2],[0,0],[0,3],[0,0],[0,3],[2,4],[3,5],[4,6]].map(([font, fill], i) => {
    const alignment = i === 0 || i >= 5 ? 'horizontal="center"' : 'horizontal="left" indent="1"'
    return '<xf numFmtId="' + (i===3 || i===4 ? 49 : 0) + '" fontId="' + font + '" fillId="' + fill +
      '" borderId="0" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyAlignment="1">' +
      '<alignment vertical="center" ' + alignment + '/></xf>'
  }).join('')
  return '<styleSheet xmlns="' + sheetNS + '"><fonts count="5">' + fonts + '</fonts><fills count="7">' +
    '<fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>' + fills +
    '</fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>' +
    '<cellStyleXfs count="1">' + base + '</cellStyleXfs><cellXfs count="9">' + base + formats + '</cellXfs>' +
    '<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>'
}

function relationships(items) {
  return '<Relationships xmlns="' + packageNS + '/relationships">' +
    items.map(([kind, target], i) => '<Relationship Id="rId' + (i+1) + '" Type="' + relNS + '/' +
      kind + '" Target="' + target + '"/>').join('') + '</Relationships>'
}

export function rosterXlsx(players) {
  return archive({
    '[Content_Types].xml': '<Types xmlns="' + packageNS + '/content-types">' +
      '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>' +
      '<Default Extension="xml" ContentType="application/xml"/>' +
      '<Override PartName="/xl/workbook.xml" ContentType="' + types + 'sheet.main+xml"/>' +
      '<Override PartName="/xl/worksheets/sheet1.xml" ContentType="' + types + 'worksheet+xml"/>' +
      '<Override PartName="/xl/styles.xml" ContentType="' + types + 'styles+xml"/></Types>',
    '_rels/.rels': relationships([['officeDocument','xl/workbook.xml']]),
    'xl/_rels/workbook.xml.rels': relationships([['worksheet','worksheets/sheet1.xml'],['styles','styles.xml']]),
    'xl/workbook.xml': '<workbook xmlns="' + sheetNS + '" xmlns:r="' + relNS +
      '"><sheets><sheet name="玩家名单" sheetId="1" r:id="rId1"/></sheets></workbook>',
    'xl/styles.xml': styles(),
    'xl/worksheets/sheet1.xml': worksheet(players)
  })
}
