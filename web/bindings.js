"use strict"
// Only enabled wheels in this pack reserve shortcuts. Compute transfers
// from the current draft so a discarded edit never steals a shortcut.
const slots=['Key','Random']
const actionName=slot=>slot==='Key'?'Вызов колеса':'Случайный выбор'
function transfers(index,draft){
 if(!draft.Enabled)return []
 const moves=[]
 for(const [owner,w] of (pack().Wheels||[]).entries()){
  if(owner===index||!w.Enabled)continue
  for(const from of slots){
   const key=w[from]
   if(!key)continue
   const to=slots.find(s=>draft[s]===key)
   if(to)moves.push({owner,from,to,key,name:w.Name})
  }
 }
 return moves
}
function writeWheel(index,draft,moves){
 const next=editableLibrary(),wheels=next.Packs[next.Active].Wheels
 for(const {owner,from,key} of moves){
  const w=wheels[owner]
  if(w[from]!==key)throw Error('Назначения изменились. Открой колесо заново.')
  const updated={...w,[from]:''}
  if(!updated.Key&&!updated.Random)updated.Enabled=false
  wheels[owner]=updated
 }
 wheels[index<0?wheels.length:index]={...draft}
 return next
}
function confirmMove(index,draft,moves,immediate=false){
 if(!moves.length)return Promise.resolve(true)
 const dialog=document.createElement('dialog')
 dialog.id='rebind'
 dialog.setAttribute('aria-labelledby','rebindTitle')
 dialog.setAttribute('aria-describedby','rebindBody')
 const title=moves.length>1?'Клавиши уже заняты':'Клавиша уже занята'
 const name=draft.Name.trim()||'Новое колесо'
 const rows=moves.map(({key,from,to,name:old,owner})=>{
  const w=pack().Wheels[owner]
  const remains=owner===index?draft:slots.reduce((v,slot)=>moves.some(m=>m.owner===owner&&m.from===slot)?{...v,[slot]:''}:v,w)
  const note=owner===index?'':!remains.Key&&!remains.Random?'Колесо выключится. Все его фразы и звуки сохранятся.':!remains.Key?'Останется только случайный выбор по '+remains.Random+'.':'Вызов колеса по '+remains.Key+' сохранится.'
  return `<div class="transfer"><kbd>${esc(key)}</kbd><div>
   <small>${actionName(from)} · ${esc(old||name)}</small>
   <p>${actionName(to)} · ${esc(name)}</p>
   ${note?' <small class="warn">'+esc(note)+'</small>':''}</div></div>`
 }).join('')
 dialog.innerHTML=`<div class="modalHead"><h2 id="rebindTitle">${title}</h2></div>
 <div class="modalBody" id="rebindBody">${rows}<small>${immediate?'При подтверждении назначения изменятся сразу.':'Перенос вступит в силу после сохранения колеса.'}</small></div>
 <div class="modalFoot"><button id="keepBind" autofocus>Отмена</button><button id="replaceBind" class="primary">Переназначить</button></div>`
 document.body.append(dialog)
 return new Promise(resolve=>{
  dialog.onclose=()=>{dialog.remove();resolve(dialog.returnValue==='accept')}
  dialog.querySelector('#keepBind').onclick=()=>dialog.close()
  dialog.querySelector('#replaceBind').onclick=()=>dialog.close('accept')
  dialog.showModal()
 })
}
function bindEditor(index,r,redial){
 const accepted=new Set()
 const stamp=m=>[m.owner,m.from,m.to,m.key].join(':')
 const fields={Key:$('#key'),Random:$('#quick')}
 const paint=()=>{
  fields.Key.textContent=r.Key||'Назначить'
  fields.Random.textContent=r.Random||'Не назначено'
  const active=new Set(transfers(index,r).map(stamp))
  for(const id of accepted)if(!active.has(id))accepted.delete(id)
  redial()
 }
 async function change(patch,slot){
  const draft={...r,...patch}
  const moves=[]
  if(slot&&draft[slot]){
   const other=slot==='Key'?'Random':'Key'
   if(draft[other]===draft[slot]){
    moves.push({owner:index,from:other,to:slot,key:draft[slot],name:r.Name})
    draft[other]=''
   }
  }
  moves.push(...transfers(index,draft).filter(m=>!accepted.has(stamp(m))))
  const ok=await confirmMove(index,draft,moves)
  if(!fields.Key.isConnected||!modal.open)return
  if(ok){
   for(const m of moves)if(m.owner!==index)accepted.add(stamp(m))
   // File import may have completed while the confirmation was open.
   Object.assign(r,{Key:draft.Key,Random:draft.Random,Enabled:draft.Enabled})
  }
  $('#enabled').checked=r.Enabled
  paint()
 }
 for(const slot of slots){
  capture(fields[slot].id,r,slot,slot==='Key'?'Назначить':'Не назначено',key=>change({[slot]:key},slot))
 }
 hit('clear',()=>change({Random:''}))
 $('#enabled').onchange=e=>change({Enabled:e.target.checked}).catch(error)
 return ()=>{
  const moves=transfers(index,r)
  if(moves.some(m=>!accepted.has(stamp(m))))throw Error('Подтверди перенос занятой клавиши.')
  return writeWheel(index,r,moves)
 }
}
