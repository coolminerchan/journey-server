import labels from './activity-labels.json' with { type: 'json' }

// Presentation only: instance IDs and reusable templates are different. A
// localized title may replace the old asset-folder fallback only when both
// the configured template and kind still match the verified client row.
export function namedActivityChoices(rows) {
  if (!Array.isArray(rows)) return []
  return rows.map(row => {
    const known = labels.choices[String(row.id)]
    if (known && known.template === row.template && known.kind === row.kind) {
      return { ...row, name: known.name }
    }
    const category = row.kind === 3 ? '通行证' : row.kind === 6 ? '扭蛋' : '活动'
    const date = typeof row.opening === 'string' && /^\d{4}-\d{2}-\d{2}/.test(row.opening)
      ? ` · ${row.opening.slice(0, 10)}` : ''
    return { ...row, name: `${category}名称未收录${date}` }
  })
}
