export function activitySelected(policy, id) {
  return policy?.scene_activity === id || policy?.battle_pass === id ||
    (policy?.turntables || []).includes(id) || (policy?.activities || []).includes(id)
}

// Retain selected unsupported entries long enough to remove them explicitly.
// Merely loading a stored policy never clears a choice or enables a closed one.
export function visibleActivityChoices(rows, policy) {
  return rows.filter(row => (row.supported && row.kind !== 5) || activitySelected(policy, row.id))
}

export function toggleActivityChoice(selected, row, checked) {
  if (!checked) return selected.filter(id => id !== row.id)
  if (!row.supported || row.kind === 5 || selected.includes(row.id)) return selected
  return [...selected, row.id]
}

export function activityRestriction(row) {
  return row.supported ? '' : (row.resource_problem || '此档期暂未提供完整流程，可取消原选择。')
}
