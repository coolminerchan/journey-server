export function publicPlayer(uid, name, disabled, directory, warning) {
  const nickname=directory.get(uid)||''
  const nicknameState=nickname?'named':warning?'unavailable':directory.has(uid)?'default':'missing'
  return {uid,name,disabled,nickname,nicknameState}
}
function term(value) {
  return String(value ?? '').normalize('NFKC').toLowerCase().trim()
}
export function nicknamePage(players,{names,warning,query,page}={}) {
  const directory=names instanceof Map?names:new Map()
  const nicknameWarning=typeof warning==='string'?warning:''
  const q=term(query)
  const results=[]
  let named=0
  for (const {uid,name,disabled} of players) {
    const player=publicPlayer(uid,name,disabled,directory,nicknameWarning)
    const {nickname}=player
    if(nickname)named++
    const id=String(uid), n=term(nickname), label=term(name)
    if(q && !id.includes(q) && !n.includes(q) && !label.includes(q))continue
    const order=!q ? 0 : id===q ? 0 : n===q ? 1 : label===q ? 2 :
      n.startsWith(q) || id.startsWith(q) ? 3 : 4
    // Project only the public fields of a row. Never send the registry to the renderer.
    results.push({order,player})
  }
  results.sort((a,b)=>a.order-b.order||a.player.uid-b.player.uid)
  const pages=Math.max(1,Math.ceil(results.length/12))
  page=Math.min(pages,Math.max(1,Number.isSafeInteger(page)?page:1))
  return {page,pages,matched:results.length,named,nicknameWarning,
    players:results.slice((page-1)*12,page*12).map(row=>row.player)}
}
