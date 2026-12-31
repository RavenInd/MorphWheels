"use strict";
const $=s=>document.querySelector(s), all=s=>Array.from(document.querySelectorAll(s)),modal=$('#modal'),page=$('#page');
let tok=location.hash.slice(1)
try{tok=tok||sessionStorage.gd;if(tok)sessionStorage.gd=tok}catch{}
if(tok)history.replaceState(null,'','/')
const maxWheels=5
const paths={
 language:"M22 12A10 10 0 1 1 2 12a10 10 0 1 1 20 0M2 12h20M12 2C6.8 7 6.8 17 12 22C17.2 17 17.2 7 12 2Z",
 rings:"M12 2a10 10 0 1 0 .01 0M12 8a4 4 0 1 0 .01 0M12 2v6m0 8v6M2 12h6m8 0h6",
 audio:"M3 10v4m4-9v14m5-17v20m5-16v12m4-8v4",
 settings:"M3 6h7m5 0h6M3 18h12m5 0h1M3 12h2m5 0h11M10 6a2.5 2.5 0 1 0 5 0 2.5 2.5 0 1 0-5 0M5 12a2.5 2.5 0 1 0 5 0 2.5 2.5 0 1 0-5 0M15 18a2.5 2.5 0 1 0 5 0 2.5 2.5 0 1 0-5 0",
 help:"M12 2a10 10 0 1 0 .01 0M9 9a3 3 0 1 1 5 2.2q-2 1-2 3M12 17h.01",
 team:"M8 4a3.5 3.5 0 1 0 .01 0M2 20v-2c0-6 12-6 12 0v2M16 4a3.5 3.5 0 0 1 0 7m1 3q5 0 5 6",
 sound:"M9 5a3 3 0 0 1 6 0v6a3 3 0 0 1-6 0zM5 10v1a7 7 0 0 0 14 0v-1m-7 8v4m-4 0h8",
 all:"M12 2a10 10 0 1 0 .01 0M2 12h20M12 2q-9 10 0 20 9-10 0-20",
 plus:"M12 4v16M4 12h16",del:"M4 6h16M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7",
 close:"M5 5l14 14M5 19L19 5",export:"M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5",
 import:"M12 16V3m-5 5 5-5 5 5M4 15v5h16v-5",play:"M6 3l14 9-14 9z",pause:"M8 5v14m8-14v14",stop:"M5 5h14v14H5z",exit:"M12 2v10M6 5a9 9 0 1 0 12 0",edit:"M4 16 17 3l4 4L8 20l-5 1zM14 6l4 4",
 random:"M3 6h3c5 0 7 12 12 12h3m-3-3 3 3-3 3M3 18h3q2 0 4-3M14 9q2-3 4-3h3m-3-3 3 3-3 3",
 more:"M4 12h1m6 0h1m6 0h1",up:"M5 16l7-8 7 8",down:"M5 8l7 8 7-8"
}
const icon=(n,w=18)=>`<svg width="${w}" height="${w}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="${n==='more'?3:1.8}" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true"><path d="${paths[n]}"/></svg>`
const esc=v=>String(v??'').replace(/[&<>"']/g,s=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[s]))
const btn=(id,ic,name,cls='')=>`<button type="button" id="${id}" class="${cls}" title="${esc(name)}" aria-label="${esc(name)}">${ic?icon(ic):''}${cls.includes('icon')?'':esc(name)}</button>`
const hit=(id,fn)=>{
 const el=$('#'+id)
 el.onclick=async e=>{
  if(el.getAttribute('aria-busy')==='true')return
  el.setAttribute('aria-busy','true')
  try{await fn(e)}catch(e){error(e)}finally{el.removeAttribute('aria-busy')}
 }
}
const modes={team:'Союзники',all:'Все игроки',sound:'Звук'}, colors={team:'#ff81b2',all:'#ff9aa0',sound:'#fa7bd3'}
const sections={rings:'Колёса',audio:'Звук',settings:'Настройки',help:'Помощь'}
let lib,statusInfo={},idx=0,tab='rings',player,displayTimer,busy=false,rec=null,draw=null,training=null,changed=false,ended=false,editing=false
const pack=()=>lib.Packs[lib.Active], ring=()=>pack().Wheels?.[idx]
let renderID=0, polling=null, offline=false, steamAt=0
async function api(path,body,signal){
 const ctrl=new AbortController()
 const ms=['status','diagnostic','devices','direct-status','steam-mode','state','rescan'].includes(path)?11000:0
 const timer=ms&&setTimeout(()=>ctrl.abort(),ms)
 try{
  const res=await fetch('/'+path,{method:'POST',headers:{'X-GachiDuo':tok||''},signal:signal||ctrl.signal,body:body instanceof Blob?body:JSON.stringify(body??{})})
  if(!res.ok){let msg=await res.text();try{msg=JSON.parse(msg).error}catch{}throw Error(msg||'Ошибка приложения')}
  if(path==='clip'||path==='pack-file')return await res.blob()
  return await res.json()
 }catch(e){
  if(e.name==='AbortError')throw Error('Приложение не ответило вовремя. Повтори попытку.')
  if(e instanceof TypeError)throw Error('Нет связи с MorphWheels. Проверь, запущено ли приложение.')
  if(e instanceof SyntaxError)throw Error('Не удалось прочитать ответ MorphWheels.')
  throw e
 }finally{clearTimeout(timer)}
}
const adjust=patch=>api('adjust',{Revision:lib.Revision,...patch})
function toast(text){const t=$('#toast');t.textContent=text;t.style.display='block';clearTimeout(displayTimer);displayTimer=setTimeout(()=>t.style.display='none',4200)}
function error(e){const msg=e.message||String(e);if(modal.open&&$('#err'))$('#err').textContent=msg;else toast(msg)}
function stopLocal(){
 const old=player;player=null
 $('#stop').hidden=!statusInfo.Playing
 if(!old)return
 old.abort?.abort()
 if(old.objectURL)URL.revokeObjectURL(old.objectURL)
 old.onended=old.onerror=null
 old.pause();old.removeAttribute('src');old.load()
}
function clipSeconds(it){
 if(it.Clip)return (it.Clip.Bytes-44)/96000
 const wav=it.Sound
 return (Math.floor(wav.length*3/4)-(wav.endsWith('==')?2:wav.endsWith('=')?1:0)-44)/96000
}
async function listen(it,vol=lib.Options.Volume){
 if(!it?.Sound&&!it?.Clip)return
 stopLocal()
 const audio=new Audio()
 player=audio
 audio.gain=it.Gain
 $('#stop').hidden=false
 const finish=()=>{if(player===audio)stopLocal()}
 const fail=()=>{if(player===audio){finish();error(Error('Не удалось воспроизвести клип. Проверь аудиовыход.'))}}
 audio.onended=finish;audio.onerror=fail
 audio.volume=Math.min(1,it.Gain*vol/10000)
 try{
  if(it.Clip){
   audio.abort=new AbortController()
   const wav=await api('clip',{Revision:lib.Revision,Clip:it.Clip},audio.abort.signal)
   if(player!==audio)return
   audio.objectURL=URL.createObjectURL(wav)
   audio.src=audio.objectURL
  }else audio.src='data:audio/wav;base64,'+it.Sound
  await audio.play()
 }catch(e){if(player!==audio)return;if(e.name==='AbortError')finish();else if(!audio.src){finish();error(e)}else fail()}
}
function show(title,html,foot='',wide=false){
 rec=null;stopLocal();editing=true
 modal.className=wide?'wide':''
 modal.innerHTML=`<div class="top modalHead"><h2 id="dialogTitle">${esc(title)}</h2>${btn('x','close','Закрыть','icon')}</div><div class="modalBody">${html}</div><div class="modalFoot"><span id="err" role="alert" class="error" style="flex:1"></span>${foot}</div>`
 modal.setAttribute('aria-labelledby','dialogTitle')
 if(training?.held){training.held=false;training.demo(-1)}
 if(!modal.open)modal.showModal()
 hit('x',closeModal)
}
function closeModal(){$('#confirmAction')?.close();$('#rebind')?.close();modal.close();rec=null;stopLocal();editing=false}
modal.addEventListener('close',()=>{
 if(modal.open)return
 ++loadID;rec=null;editing=false;stopLocal()
 modal.replaceChildren()
})
function ask(title,body,accept,action,danger=false){
 show(title,body,btn('cancel','','Отмена')+btn('ok','',accept,danger?'danger':'primary'))
 hit('cancel',closeModal);hit('ok',async()=>{await action()})
}
async function save(next,msg='Сохранено'){
 if(busy)throw Error('Дождись завершения сохранения')
 busy=true
 try{
 const pepperChange=next.Options.Pepper!==lib.Options.Pepper
 if(pepperChange){
  const was=pack().Name
  lib=await api('stock-options',{Revision:lib.Revision,Options:next.Options})
  if(pack().Name!==was){idx=0;msg='Активный пак · '+pack().Name}
 }else if(next.Packs===lib.Packs&&next.Revision===lib.Revision){
  next.Revision=await adjust(next.Active!==lib.Active?{Active:next.Active}:{Options:next.Options})
  lib=next
 }else lib=await api('save-editor',next)
 changed=false;closeModal();await render()
 if(pepperChange&&tab==='settings')$('#stockPanel')?.click()
 toast(msg)
 }finally{busy=false}
}
function confirmAction(message){
 if($('#rebind')||$('#confirmAction'))return Promise.resolve(false)
 const previous=document.activeElement
 if(training?.held){training.held=false;training.demo(-1)}
 const d=document.createElement('dialog')
 d.id='confirmAction'
 d.setAttribute('aria-labelledby','confirmTitle')
 d.setAttribute('aria-describedby','confirmMessage')
 d.innerHTML=`<div class="modalHead"><h2 id="confirmTitle">Подтверждение</h2></div>
 <div class="modalBody" id="confirmMessage"></div>
 <div class="modalFoot"><button autofocus id="decline">Отмена</button><button id="accept" class="primary">Продолжить</button></div>`
 d.querySelector('#confirmMessage').textContent=message
 document.body.append(d)
 return new Promise(resolve=>{
  d.onclose=()=>{
   d.remove()
   if(previous?.isConnected)previous.focus({preventScroll:true})
   resolve(d.returnValue==='accept')
  }
  $('#decline').onclick=()=>d.close()
  $('#accept').onclick=()=>d.close('accept')
  d.showModal()
 })
}
async function switchable(){return !changed||confirmAction('Закрыть страницу без сохранения изменений?')}
async function changeActive(i){if(!await switchable())return;tab='rings';idx=0;return save({...lib,Active:i},'Пак активирован')}
function editableLibrary(){
 const next={...lib,Packs:lib.Packs.slice()}
 const p=pack()
 next.Packs[next.Active]={...p,Wheels:(p.Wheels||[]).slice()}
 return next
}
function packDialog(create=false){
 const p=pack()
 const extra=create?'':`<div class="actions">${btn('archiveOut','export','Экспорт пака')}${btn('removePack','del','Удалить пак','danger')}</div>`
 ask(create?'Новый пак':'Управление паком',`<label>Название<input id="packName" maxlength="58" placeholder="Например, Саппорт" value="${create?'':esc(p.Name)}"></label>${extra}`,create?'Создать':'Сохранить',async()=>{
 const name=$('#packName').value.trim();if(!name)throw Error('Введи название')
 const n=editableLibrary()
 if(create){n.Active=n.Packs.push({Name:name,Wheels:[]})-1;idx=0;tab='rings'}else n.Packs[n.Active].Name=name
 await save(n)
 })
 if(!create){
 hit('archiveOut',async()=>{
 if(statusInfo.OS==='linux'){
 const file=await api('export-pack',{Revision:lib.Revision})
 toast('Сохранено · '+file);return
 }
 const url=URL.createObjectURL(await api('pack-file',{Revision:lib.Revision}))
 const link=document.createElement('a');link.href=url;link.download=p.Name.replace(/[^\p{L}\d -]/gu,'_')+'.gdpack';link.click();setTimeout(()=>URL.revokeObjectURL(url),5000)
 })
 $('#removePack').disabled=lib.Packs.length<=1
 hit('removePack',()=>ask('Удалить пак?',`<p>Все колёса «${esc(p.Name)}» будут удалены из этой библиотеки.</p>`,'Удалить',async()=>{const n=editableLibrary();n.Packs.splice(n.Active,1);n.Active=0;idx=0;await save(n)},true))
 }
 $('#packName').select()
}
$('#archive').onchange=async e=>{
 const f=e.target.files[0];e.target.value='';if(!f)return
 try{
 if(f.size>96*1048576)throw Error('Размер больше 96 МиБ')
 const data=JSON.parse(await f.text());if(data.Version!==1||!data.Pack)throw Error('Выбери файл .gdpack версии 1')
 const p=data.Pack;await api('validate',p)
 let name=p.Name,i=1;while(lib.Packs.some(v=>v.Name.toLowerCase()===name.toLowerCase()))name=p.Name.slice(0,48)+' ('+(++i)+')'
 p.Name=name
 ask('Импортировать пак?',`<p>${esc(name)} · колёс ${(p.Wheels||[]).length}</p><p class="soft">Колёса добавятся в отдельный пак. Проверь фразы и клавиши перед активацией.</p>`,'Добавить',async()=>{await save({...lib,Packs:[...lib.Packs,p]},'Пак импортирован')})
 }catch(e){error(e)}
}
// Avoid invalidating layout on every status poll when the tray is idle.
function setIfChanged(el,prop,value){
 if(el&&el[prop]!==value)el[prop]=value
}
async function status(){
 if(ended)return
 if(polling)return polling
 polling=(async()=>{
 try{
 statusInfo=await api('status');const s=statusInfo;offline=false
 setIfChanged($('#soundWarning'),'hidden',!s.CableWarning)
 if(s.CableWarning)hit('windowsSound',()=>api('sound-settings'))
 if(s.Version){
  setIfChanged($('#buildTag'),'textContent','v'+s.Version)
  setIfChanged($('#buildTag'),'hidden',false)
 }
 showResults(s)
 paintQuad(s)
 showWaiting(s)
 setIfChanged($('#game'),'className',(s.Match?s.Match==='На карте':s.Game)?'live':'')
 const gameInfo=s.Paused?'Пауза':s.Match==='Нет данных GSI'?'Ожидание матча':s.Match?.startsWith('Ошибка')?'Проверь настройки':s.Match||(s.Game?'Запущена':'Ожидание игры')
 setIfChanged($('#gameInfo'),'textContent',gameInfo)
 setIfChanged($('#gameInfo'),'title',s.Match||'')
 const steam=$('#steamState')
 if(steam&&!$('#steamSetup')?.disabled&&Date.now()-steamAt>15000){steamAt=Date.now();api('steam-mode').then(v=>{if(steam.isConnected&&!$('#steamSetup')?.disabled)steam.textContent=v}).catch(()=>{if(steam.isConnected)steam.textContent='Не удалось прочитать настройки Steam'})}
 setIfChanged($('#matchState'),'textContent',s.Match||'Ожидание игры')
 const pause=$('#pause'),title=s.Paused?'Возобновить':'Пауза'
 setIfChanged(pause,'className',s.Paused?'paused':'')
 if(pause.title!==title){pause.innerHTML=icon(s.Paused?'play':'pause',16);pause.title=title}
 if(pause.getAttribute('aria-label')!==title)pause.setAttribute('aria-label',title)
 setIfChanged($('#playGame'),'hidden',s.OS!=='windows'||!!s.Game||!!s.Waiting||![0,2,6,7].includes(s.Quad||0))
 setIfChanged($('#stop'),'hidden',!s.Playing&&!player)
 setIfChanged($('#stop'),'className',s.Playing?'activeKey':'')
 $('#message').classList.toggle('alertNote',!!s.Problem||!!s.Note&&lib?.Options.TextMode==='local'&&!!s.ChatResult)
 setIfChanged($('#message'),'textContent',[s.Paused?'Горячие клавиши отключены':s.Ready?'Оверлей подключён':s.Problem||'Оверлей не подключён',s.Note].filter(Boolean).join('    ·    '))
 setIfChanged($('#liveState'),'textContent',s.Paused?'Пауза':s.Ready?'Оверлей подключён':'Настройка оверлея')
 }catch(e){
  offline=true
  if(!ended){
   $('#message').classList.add('alertNote');$('#message').textContent=e.message
   $('#game').className='';$('#gameInfo').textContent='Нет связи'
  }
 }})()
 try{await polling}finally{polling=null}
}
async function render(){
 rec=null;stopLocal();training=null;draw=null;changed=false
 const here=++renderID;page.scrollTop=0
 $('#nav').innerHTML=Object.entries(sections).map(([k,t])=>btn('tab'+k,k,t,k===tab?'active':'')+(k==='settings'?btn('gameActions','sound','Чат и PTT'):'')).join('')
 hit('gameActions',async()=>{if(!await switchable())return;tab='settings';await render();if(tab==='settings')$('#panel1').click()})
 for(const k in sections)hit('tab'+k,async()=>{if(!await switchable())return;tab=k;return render()})
 $('#crumb').innerHTML=tab==='rings'?'':btn('back','rings','Мои колёса')+' / '+esc(sections[tab])
 if($('#back'))hit('back',()=>$('#tabrings').click())
 $('#extras').open=false
 document.body.classList.toggle('home',tab==='rings')
 if(tab==='rings')dashboard()
 if(tab==='settings')settings()
 if(tab==='audio'){page.innerHTML='<p class="soft">Ищем аудиоустройства…</p>';let list=[],msg='';try{list=await api('devices')||[]}catch(e){msg=e.message}if(renderID===here)audioPage(list,msg)}
 if(tab==='help')help()
 if(renderID===here && tab!=='rings')setupPanels()
}
const heading=(title,sub,actions='')=>`<div class="top heading"><div style="min-width:0"><h1>${esc(title)}</h1><p class="soft">${esc(sub)}</p></div><div class="actions">${actions}</div></div>`
const hotConflict=k=>k&&[...(statusInfo.Keys?.Conflicts||[]).map(a=>a.split(' / ')[0]),statusInfo.Keys?.TeamPTT,statusInfo.Keys?.PartyPTT].includes(k)
function setupPanels(){
 const form=page.querySelector('.form')
 if(!form||tab==='help')return
 const panes=[...form.querySelectorAll(':scope > section')]
 const navigation=document.createElement('nav')
 const notice=form.querySelector(':scope > .alert')
 if(notice)panes[0].prepend(notice)
 navigation.className='subnav'
 navigation.setAttribute('aria-label','Разделы')
 form.classList.add('workspace')
 form.prepend(navigation)
 const buttons=panes.map((pane,i)=>{
  const b=document.createElement('button')
  b.textContent=pane.querySelector('h3').textContent
  b.type='button';b.id=pane.querySelector('#Pepper')?'stockPanel':'panel'+i
  b.onclick=()=>open(i)
  navigation.append(b)
  return b
 })
 function open(which){
  panes.forEach((pane,i)=>{
   pane.classList.toggle('current',i===which)
   buttons[i].setAttribute('aria-pressed',String(i===which))
  })
  panes[which].scrollTop=0
 }
 function refresh(){
  panes.forEach((pane,i)=>buttons[i].hidden=pane.hidden)
  if(!panes.some(p=>!p.hidden&&p.classList.contains('current')))open(panes.findIndex(p=>!p.hidden))
 }
 open(0)
 if(tab==='audio'){
  $('#Direct').addEventListener('change',refresh);refresh()
 }
}
function dashboard(){
 training=null;draw=null;const p=pack(),list=p.Wheels||[];idx=Math.max(0,Math.min(idx,list.length-1))
 const r=ring()
 const count=v=>!v.Key&&v.Random?'Случайно · '+v.Random:v.Items.length+' '+(v.Kind==='sound'?['клипов','клип','клипа','клипа','клипа']:['фраз','фраза','фразы','фразы','фразы'])[v.Items.length<5?v.Items.length:0]
 page.innerHTML=`<div class="dashboard"><section class="rings ${list.length>=4?'dense':''} ${list.length>maxWheels?'legacy':''}">
 <div class="packbar"><div class="packName"><label for="packList">АКТИВНЫЙ ПАК</label><div class="picker"><select id="packList" aria-label="Активный пак">${lib.Packs.map((v,i)=>`<option value="${i}" ${i===lib.Active?'selected':''}>${esc(v.Name)}</option>`).join('')}</select></div></div>
 <details class="menu"><summary aria-label="Паки" title="Управление паками">${icon('more')}</summary><div class="pop">${btn('newPack','plus','Создать пак')+btn('import','import','Импорт пака')+btn('manage','edit','Изменить или экспортировать')}</div></details></div>
 <div class="stack wheels">${list.map((v,i)=>`<button class="card ${idx===i?'chosen':''} ${v.Enabled?'':'muted'}" id="r${i}" aria-pressed="${idx===i}" title="${esc(v.Name)}"><span class="row"><span class="mark">${icon(v.Kind==='sound'?'audio':v.Kind,23)}</span><span class="info"><b class="ell">${esc(v.Name)}</b><small>${!v.Enabled?'Выключено':hotConflict(v.Key)||hotConflict(v.Random)?'Проверь клавишу':count(v)}</small></span>${v.Key?'<kbd>'+esc(v.Key)+'</kbd>':''}</span></button>`).join('')}</div>
 ${list.length<maxWheels?`<div class="addRow">${btn('add','plus','Добавить колесо','dashed')}</div>`:''}
 ${r?.Kind==='sound'?`<label class="level"><span>${icon('sound',17)}Громкость клипов <b id="percent">${lib.Options.Volume}%</b></span><input type="range" min="0" max="100" value="${lib.Options.Volume}" id="volumeNow"></label>`:''}
 </section>
 ${!r?'<div class="box empty"><h2>Первое колесо</h2><p class="soft">Добавь файл с фразами или папку со звуками.</p></div>':`<section class="preview"><div class="top"><div class="inline"><h3 class="ell" title="${esc(r.Name)}">${esc(r.Name)}</h3>${btn('edit','edit','Изменить колесо','icon')}</div>
 <button id="toggle" role="switch" aria-checked="${r.Enabled}" aria-label="Использовать колесо в игре" title="${r.Enabled?'Отключить':'Включить'} в игре"><span>${r.Enabled?'Вкл':'Выкл'}</span><i></i></button></div>
 <div class="stage"><div class="platter"><canvas id="wheel" width="640" height="640" class="dial" tabindex="0" aria-label="Предпросмотр. Стрелки выбирают сектор, Enter проверяет, Escape отменяет"></canvas></div></div>
 <div class="tools">${btn('rand','random','Случайно') }${r.Random?'<kbd>'+esc(r.Random)+'</kbd>':''}</div>
 <p class="hint" id="hint" aria-live="polite"></p></section>`}</div>`
 $('#packList').onchange=async e=>{
  const el=e.target,old=idx
  if(busy){el.value=String(lib.Active);return}
  try{await changeActive(Number(el.value))}catch(e){idx=old;error(e)}
  finally{if(el.isConnected)el.value=String(lib.Active)}
 }
 if(list.length>maxWheels)$('#r'+idx).scrollIntoView({block:'nearest'})
 if(list.length<maxWheels)hit('add',()=>edit(-1))
 hit('newPack',()=>packDialog(true));hit('import',()=>$('#archive').click())

 hit('manage',()=>packDialog(false))
 if(!r)return
 hit('edit',()=>edit(idx))
 hit('toggle',async()=>{
  if(busy)return
  const button=$('#toggle'),active=idx
  const v={...r,Enabled:!r.Enabled}
  if(v.Enabled){
   if(!v.Key&&!v.Random||v.Key&&v.Key===v.Random){edit(active,true);return}
   const moves=transfers(active,v)
   if(moves.length){
    if(!await confirmMove(active,v,moves,true)||!button.isConnected||statusInfo.Waiting)return
    await save(writeWheel(active,v,moves),'Клавиши переназначены');return
   }
  }
  const paint=on=>{button.setAttribute('aria-checked',on);button.querySelector('span').textContent=on?'Вкл':'Выкл';button.title=(on?'Отключить':'Включить')+' в игре'}
  paint(v.Enabled);busy=true
  try{
   lib.Revision=await adjust({Wheel:active,Enabled:v.Enabled})
   r.Enabled=v.Enabled
   if(button.isConnected){
    const card=$('#r'+active);card.classList.toggle('muted',!v.Enabled)
    card.querySelector('small').textContent=!v.Enabled?'Выключено':hotConflict(v.Key)||hotConflict(v.Random)?'Проверь клавишу':count(v)
   }else if(tab==='rings'&&!editing)dashboard()
  }catch(e){paint(r.Enabled);throw e}
  finally{busy=false}
 })
 list.forEach((v,i)=>hit('r'+i,()=>{if(idx===i)return;idx=i;training=null;stopLocal();dashboard();$('#r'+i).focus({preventScroll:true})}))
 const vol=$('#volumeNow')
 if(vol){
  vol.oninput=()=>{vol.style.setProperty('--pct',vol.value+'%');$('#percent').textContent=vol.value+'%';if(player)player.volume=+vol.value*(player.gain??100)/10000}
  vol.oninput()
  vol.onchange=async()=>{
   if(busy){vol.value=lib.Options.Volume;vol.oninput();return}
   busy=true;vol.disabled=true
   const next={...lib,Options:{...lib.Options,Volume:+vol.value}}
   try{next.Revision=await adjust({Volume:next.Options.Volume});lib=next}
   catch(e){vol.value=lib.Options.Volume;vol.oninput();error(e)}
   finally{vol.disabled=false;busy=false}
  }
 }
 const canvas=$('#wheel'),hint=$('#hint');let last=-1,hover=-1,layer,fade
 const rest=()=>{hint.title='';hint.innerHTML=r.Key?'Удерживай <kbd>'+esc(r.Key)+'</kbd> для проверки · Центр отменяет выбор':'Нажми на сектор для проверки'}
 rest()
 draw=(i=-1)=>{
  if(i!==hover&&canvas.isConnected&&!matchMedia('(prefers-reduced-motion: reduce)').matches){
   const holder=canvas.parentElement
   if(!layer){
    layer=document.createElement('canvas')
    layer.className='fade'
    layer.setAttribute('aria-hidden','true')
   }
   fade?.cancel()
   if(layer.width!==canvas.width||layer.height!==canvas.height){
    layer.width=canvas.width;layer.height=canvas.height
   }
   const ctx=layer.getContext('2d')
   ctx.clearRect(0,0,layer.width,layer.height)
   ctx.drawImage(canvas,0,0);holder.append(layer)
   fade=layer.animate([{opacity:1},{opacity:0}],{duration:115,easing:'ease-out'})
   fade.onfinish=()=>{
    if(fade.playState!=='finished')return
    layer.remove();layer.width=layer.height=1
   }
  }
  hover=i;dial(canvas,r,i)
 }
 draw()
 const explain=i=>{const it=r.Items[i];if(!it){rest();return}
 hint.textContent=it.Text||it.Label
 hint.title=hint.textContent}
 function demo(i){
 if(i<0){draw();rest();stopLocal();return}
 draw(i);last=i;const it=r.Items[i]
 explain(i)
 if(it.Sound||it.Clip)listen(it)
 }
 canvas.onpointermove=e=>{const i=locate(canvas,r.Items.length,e,canvas.painted);if(i!==hover){draw(i);explain(i)}}
 canvas.onpointerleave=()=>{if(hover>=0){draw();rest()}}
 canvas.onpointerup=e=>{if(!training?.held&&e.button===0)demo(locate(canvas,r.Items.length,e,canvas.painted))}
 canvas.onkeydown=e=>{
  if(e.key.startsWith('Arrow')){e.preventDefault();let step=['ArrowLeft','ArrowUp'].includes(e.key)?-1:1;draw(hover===-1?step===1?0:r.Items.length-1:(hover+step+r.Items.length)%r.Items.length);explain(hover)}
  if(e.key==='Enter'||e.key===' '){e.preventDefault();demo(hover)}
 }
 hit('rand',()=>{let n=r.Items.length;let i=Math.floor(Math.random()*(n-(last>=0&&n>1?1:0)));if(i>=last&&last>=0&&n>1)i++;demo(i)})
 training={canvas,r,demo,held:false,point:null,get hover(){return hover}}
}

function locate(c,n,e,prev=-1){
 if(!n)return -1
 const b=c.getBoundingClientRect(),x=(e.clientX-b.left)/b.width-.5,y=(e.clientY-b.top)/b.height-.5
 const radius=Math.hypot(x,y)
 if(!(radius>.205000001&&radius<.484999999))return -1
 const step=Math.PI*2/n,v=(Math.atan2(x,-y)+2*Math.PI+step/2)% (2*Math.PI),m=v%step
 if(prev>=0&&prev<n){
  const delta=Math.atan2(x,-y)-prev*step
  if(Math.abs(Math.atan2(Math.sin(delta),Math.cos(delta)))<=step/2+Math.PI/72)return prev
 }
 if(n>1&&Math.min(m,step-m)<Math.PI/600)return -1
 return Math.floor(v/step)%n
}
// Use the full message for chat and the file label for voice. Fit by
// measured width, since equal-length strings can need very different space.
function wheelRows(g,raw,n,index,audio,diameter){
 const s=String(raw||'…').trim().replace(/\s+/gu,' '), unit=640/diameter
 const half=Math.PI/n,angle=2*index*half,ux=Math.sin(angle),uy=-Math.cos(angle)
 const mid=ux*222,y0=uy*222,sin=Math.sin(half),cos=Math.cos(half)
 const box=(y,h)=>{
  const ok=x=>[y-h/2,y+h/2].every(v=>{
   const r=x*x+v*v
   return r>=144**2&&r<=296**2&&(n===1||(x*ux+v*uy)*sin-Math.abs(x*uy-v*ux)*cos>5)
  })
  let anchor=mid
  for(let k=1;k<65&&!ok(anchor);k++){
   if(ok(mid+k))anchor=mid+k
   else if(ok(mid-k))anchor=mid-k
  }
  if(!ok(anchor))return {x:mid,w:0}
  let lo=anchor,hi=anchor
  while(lo>mid-160&&ok(lo-1))lo--
  while(hi<mid+160&&ok(hi+1))hi++
  const w=Math.min(160,hi-lo)
  return {x:Math.max(lo+w/2,Math.min(mid,hi-w/2)),w}
 }
 let best=[],most=-1
 const start=Math.max(12,Math.round(.024*diameter))+(audio?2:0)
 for(let px=start;px>=Math.max(12,start-2);px--){
  const font=px*unit, pitch=(px+2)*unit
  g.font='700 '+font+'px Manrope,"Segoe UI",sans-serif'
  const width=str=>g.measureText(str).width
  for(let count=1;count<=5;count++){
   let rest=s,rows=[]
   const numbered=audio&&count<4
   for(let j=0;j<count&&rest;j++){
    const y=y0+(j-(count-1)/2+(numbered?.5:0))*pitch
    const {x,w}=box(y,pitch)
    if(w<font*2)break
    let line='',cut=-1
    for(const ch of rest){
     if(ch===' '&&line!=='♂')cut=line.length
     if(width(line+ch)>w){if(cut>0&&j<count-1)line=line.slice(0,cut);break}
     line+=ch
    }
    rest=rest.slice(line.length).trim()
    if(rest&&j===count-1){
     const chars=Array.from(line)
     while(chars.length&&width(chars.join('')+'…')>w)chars.pop()
     line=chars.join('').trimEnd()+'…'
    }
    rows.push({x,y,w,font,line})
   }
   if(!rows.length||rows.length<count&&rest)continue
   for(let j=rows.length-1;j>0;j--){
    const p=rows[j-1],q=rows[j],cut=p.line.lastIndexOf(' ')
    if(cut<1||p.line.slice(0,cut)==='♂')continue
    const alt=p.line.slice(cut+1)+' '+q.line
    if(width(alt)<=q.w&&(q.line==='♂'||width(alt)<width(p.line))){
      p.line=p.line.slice(0,cut);q.line=alt
    }
   }
   if(numbered){
    const y=y0-(count+1)*pitch/2,{x,w}=box(y,pitch)
    if(w>28)rows.push({x,y,w,font:font-3,line:String(index+1).padStart(2,'0'),number:true})
   }
   if(!rest)return rows
   if(s.length-rest.length>most){most=s.length-rest.length;best=rows}
  }
 }
 return best
}

// Keep the logical 640px coordinate system. Only allocate a high resolution
// backing store for displays that can show it. DOM state survives suspension.
function dialPixels(canvas){
 return Math.min(1120,Math.max(640,Math.ceil(canvas.clientWidth*devicePixelRatio/64)*64))
}
function redrawDials(){
 for(const c of all('canvas')){
  if(!c.dialState)continue
  const {r,slot,diameter}=c.dialState
  if(document.hidden){
   c.width=c.height=1
  }else if(c.width!==dialPixels(c))dial(c,r,slot,diameter)
 }
}
let resizeDialTimer
window.addEventListener('resize',()=>{
 clearTimeout(resizeDialTimer)
 if(!document.hidden)resizeDialTimer=setTimeout(redrawDials,120)
})
function dial(c,r,slot=-1,diameter=lib.Options.WheelSize||576){
 c.dialState={r,slot,diameter}
 const pixels=dialPixels(c)
 if(c.width!==pixels)c.width=c.height=pixels
 c.painted=slot
 const g=c.getContext('2d'),items=r.Items,n=items.length,col=colors[r.Kind]
 g.setTransform(1,0,0,1,0,0);g.clearRect(0,0,c.width,c.height);g.translate(pixels/2,pixels/2);g.scale(pixels/640,pixels/640)
 const text=(s,x,y,size,color,weight=550)=>{g.font=weight+' '+size+'px Manrope,"Segoe UI",system-ui,sans-serif';g.fillStyle=color;g.textAlign='center';g.textBaseline='middle';g.fillText(s,x,y)}
 function lines(s,width,max,size){
 g.font='550 '+size+'px Manrope,"Segoe UI",system-ui,sans-serif'
 const out=[];let line=''
 for(const ch of s.trim()){
 if(g.measureText(line+ch).width>width){let cut=line.lastIndexOf(' ');if(cut<line.length*.4)cut=line.length;out.push(line.slice(0,cut));line=line.slice(cut).trimStart()}
 line+=ch
 }
 out.push(line)
 if(out.length>max)out[max-1]=out[max-1].slice(0,-2)+'…'
 return out.slice(0,max)
 }
 const circle=(radius,fill,stroke)=>{g.beginPath();g.arc(0,0,radius,0,2*Math.PI);g.fillStyle=fill;g.fill();g.strokeStyle=stroke;g.lineWidth=1.5;g.stroke()}
 const grad=(x,y,X,Y,...stops)=>{
  const p=g.createLinearGradient(x,y,X,Y)
  stops.forEach((col,i)=>p.addColorStop(i/(stops.length-1),col))
  return p
 }
 const tint=grad(-170,250,135,-285,'#ca48eb','#ff5ca8','#ff9998')
 const arc=(rad,a,b,colour,width)=>{g.beginPath();g.arc(0,0,rad,a,b);g.strokeStyle=colour;g.lineWidth=width;g.stroke()}
 const tau=Math.PI*2
 const key=JSON.stringify([diameter,r.Kind,items.map(it=>it.Text||it.Label)])
 if(c.layoutKey!==key){
   c.rows=items.map((it,i)=>wheelRows(g,it.Text||it.Label,n,i,r.Kind==='sound',diameter))
   c.preview=items.map(it=>lines(it.Text||it.Label,169,5,15))
   c.firstY=-9*(Math.max(1,...c.preview.map(rows=>rows.length))-1)
   c.layoutKey=key
 }
 const sheen=grad(-200,-240,155,260,'#35333ed4','#24222acd','#17151fd4')
 items.forEach((it,i)=>{
  const a=tau*i/n-Math.PI/2,step=Math.PI/n-(n>1?.006:0),on=slot===i
  g.save()
  g.shadowColor=on?'#ff69b4':'#ff458277';g.shadowBlur=on?32:12
  arc(307,a-step,a+step,on?'#ffdaec':tint,on?7:5)
  g.restore()
  g.beginPath();g.arc(0,0,304,a-step,a+step);g.arc(0,0,133,a+step,a-step,true);g.closePath()
  g.fillStyle=on?grad(0,-280,70,280,'#ffa9b2ef','#ff81bdea','#e572d7eb'):sheen;g.fill()
  g.save();g.lineWidth=on?3:1.5;g.strokeStyle=on?'#ffdaef':'#0e0c16';if(on){g.shadowColor='#ff4899';g.shadowBlur=23}g.stroke();g.restore()
  g.save()
  for(const row of c.rows[i])text(row.line,row.x,row.y,row.font,on?'#211621':row.number?'#ff97c2':'#fffaff',700)
  g.restore()
 })
 circle(131,'#17161a','#444147')
 circle(123,grad(-60,-105,68,105,'#55515b','#242327','#0e0d10'),'#0c0b0e')
 circle(118,grad(-45,-110,58,116,'#414046','#2d2c31','#242328'),'#18171b')
 g.save();g.shadowColor='#ff4586';g.shadowBlur=16
 arc(109,0,tau,tint,2.6);g.restore()
 circle(102,grad(-48,-105,56,94,'#46444a','#302f34','#26252a'),'#151418')
 const entry=items[slot]
 if(entry){
  text(modes[r.Kind].toUpperCase(),0,-57,14,'#ff98c5',700)
  c.preview[slot].forEach((line,i)=>text(line,0,c.firstY+i*18,15,'#fff3fa'))
  text('Проверка',0,57,14,'#d2cbd8')
 }else{
  g.save();g.translate(-16,-68);g.scale(1.35,1.35)
  g.lineWidth=1.7;g.lineJoin='round';g.lineCap='round';g.strokeStyle='#ff92bc'
  g.stroke(new Path2D(paths[r.Kind==='sound'?'audio':r.Kind]));g.restore()
  const key=n?(c.id==='wheel'&&training?.held?'Отмена':r.Key||'—'):'—'
  text(key,0,4,Math.min(44,168/Math.max(1,key.length*.68)),'#fffaff',700)
  text(n?modes[r.Kind]:'Добавь фразу',0,50,16,'#ddd7e0')
 }
}

const keyOf=e=>{
 let code=e.code||''
 if(e.type.startsWith('mouse'))code=({3:'MOUSE4',4:'MOUSE5'})[e.button]||''
 let base=({Space:'SPACE',Tab:'TAB',Enter:'ENTER',Insert:'INSERT',Delete:'DEL',PageUp:'PGUP',PageDown:'PGDN',Home:'HOME',End:'END',Backspace:'BACKSPACE'})[code]||code.replace(/^Key|^Digit|^Arrow/,'').replace(/^Numpad/,'NUM').toUpperCase()
 if(!/^(F([1-9]|1\d|2[0-4])|[A-Z0-9]|MOUSE[45]|SPACE|TAB|ENTER|UP|DOWN|LEFT|RIGHT|HOME|END|INSERT|DEL|PGUP|PGDN|BACKSPACE|NUM\d)$/.test(base))return ''
 return [e.ctrlKey?'CTRL':'',e.altKey?'ALT':'',e.shiftKey?'SHIFT':'',base].filter(Boolean).join('+')
}
function capture(id,obj,key,empty='Назначить',assign=null){
 const b=$('#'+id)
 const reset=()=>{b.textContent=obj[key]||empty;b.classList.remove('activeKey')}
 reset()
 b.onclick=()=>{
 if(rec)rec.reset()
 b.textContent='Нажми клавишу…';b.classList.add('activeKey')
 rec={reset,button:b,done:v=>{
 if(assign){rec=null;reset();assign(v).catch(error);return}
 obj[key]=v;changed=tab!=='rings';reset();rec=null;b.dispatchEvent(new Event('bound'))}}
 }
}
function record(e){
 if(!rec)return false
 if(e.type==='mousedown'&&e.button<3){if(e.target!==rec.button){rec.reset();rec=null}return false}
 e.preventDefault();e.stopPropagation()
 if(e.code==='Escape'){rec.reset();rec=null;return true}
 const key=keyOf(e);if(key)rec.done(key)
 return true
}
window.addEventListener('mousedown',record,true)
window.addEventListener('mousemove',e=>{if(training)training.point={clientX:e.clientX,clientY:e.clientY}})
window.addEventListener('keydown',e=>{
 if($('#rebind')||$('#confirmAction'))return
 if(record(e)||editing||!training||e.target.closest?.('.menu[open]')||e.repeat||e.target.matches('input,select,textarea'))return
 if(e.key==='Escape'){training.held=false;training.demo(-1);stopLocal();return}
 const key=keyOf(e)
 if(key&&key===training.r.Random){e.preventDefault();$('#rand').click();return}
 if(key&&key===training.r.Key){
 e.preventDefault();training.held=e.code;training.start=training.point;training.since=Date.now();draw()
 }
},true)
window.addEventListener('keyup',e=>{
 const t=training;if(!t||t.held!==e.code)return
 e.preventDefault();t.held=false
 const p=t.point,s=t.start,d=t.canvas.getBoundingClientRect().width
 t.demo(p&&s&&Date.now()-t.since<8000&&Math.hypot(p.clientX-s.clientX,p.clientY-s.clientY)>=18*d/640?locate(t.canvas,t.r.Items.length,p,t.hover):-1)
})
window.onblur=()=>{if(training?.held){training.held=false;training.demo(-1)}if(rec){rec.reset();rec=null}}
let loadID=0
function edit(index,enable=false){
 const fresh=index<0
 if(fresh&&(pack().Wheels?.length||0)>=maxWheels)throw Error('В одном паке может быть до 5 колёс')
 let r=fresh?{Name:'',Kind:'team',Key:'',Random:'',Items:[],Enabled:true}:structuredClone(pack().Wheels[index])
 if(enable)r.Enabled=true
 const token=++loadID
 show(fresh?'Добавить колесо':'Изменить колесо',`<div class="editCols"><section class="column">
 <div class="grid"><label>Название<input id="name" value="${esc(r.Name)}" maxlength="58" placeholder="Название колеса"></label>
 <label>Тип<select id="kind"><option value="team">Текст · союзники</option><option value="all">Текст · общий чат</option><option value="sound">Голосовое</option></select></label></div>
 <div class="grid"><label>Вызов колеса<button class="capture" id="key"></button></label><div class="stack"><small>Случайный выбор</small><div class="inline"><button id="quick" class="capture full"></button>${btn('clear','close','Снять','icon')}</div></div></div>
 <label class="check"><input type="checkbox" id="enabled" ${r.Enabled?'checked':''}>Активно в игре</label>
 <div class="top"><h3 id="count"></h3><div class="actions">${btn('load','import','Файл .md')}${btn('line','plus','Фраза')}</div></div>
 <input hidden type="file" id="source" accept=".md">
 <p class="soft" id="rule"></p><div class="items" id="items"></div></section>
 <section class="editPreview"><canvas width="640" height="640" id="draft" class="dial"></canvas><p class="hint" id="testHint">Наведи курсор на сектор для проверки</p><p class="warn" id="collision"></p></section></div>`,(fresh?'':btn('remove','del','Удалить','danger'))+btn('save','','Сохранить','primary'),true)
 const canvas=$('#draft'),source=$('#source')
 let loading=false
 const redial=()=>{
 dial(canvas,r)
 const moves=transfers(index,r)
 const duplicate=r.Key&&r.Key===r.Random
 const noKey=r.Enabled&&!r.Key&&!r.Random
 const notes=[]
 if(duplicate)notes.push('Для двух действий нужны разные клавиши.')
 if(noKey)notes.push('Назначь клавишу вызова или случайного выбора.')
 if(moves.length)notes.push('После сохранения будут перенесены '+moves.map(m=>m.key+' из «'+m.name+'»').join(', ')+'.')
 if(hotConflict(r.Key)||hotConflict(r.Random))notes.push('Возможен конфликт с настройками Dota 2.')
 $('#collision').textContent=notes.join(' ')
 $('#save').disabled=loading||!r.Items.length||!!duplicate||noKey
 }
 canvas.onpointermove=e=>{
  const sector=locate(canvas,r.Items.length,e,canvas.painted)
  if(sector!==canvas.painted)dial(canvas,r,sector)
 }
 canvas.onpointerleave=()=>redial()
 canvas.onpointerup=e=>{const it=r.Items[locate(canvas,r.Items.length,e,canvas.painted)];if(it){$('#testHint').textContent=it.Text||it.Label;listen(it)}}
 $('#name').oninput=e=>r.Name=e.target.value
 $('#collision').setAttribute('aria-live','polite')
 $('#kind').value=r.Kind
 $('#kind').onchange=async e=>{
 if((r.Kind==='sound')!==(e.target.value==='sound')){
 if(r.Items.length&&!await confirmAction('При смене типа элементы черновика очистятся. Продолжить?')){e.target.value=r.Kind;return}
 r.Items=[]
 }
 r.Kind=e.target.value;rows()
 }
 const buildDraft=bindEditor(index,r,redial)
 hit('load',()=>source.click())
 hit('line',()=>{if(r.Items.length>=10)return;r.Items.push({Text:'',Label:'',Gain:100});rows();all('.phrase').at(-1)?.focus()})
 source.onchange=async()=>{
 const sound=r.Kind==='sound'
 let files=[...source.files];source.value=''
 if(!files.length)return
 loading=true;$('#load').disabled=true;$('#kind').disabled=true;$('#err').textContent='Проверяем файлы…';redial()
 const current=()=>modal.open&&$('#draft')===canvas&&token===loadID
 try{
 let next=[]
 if(!sound){
 if(!files[0].name.toLowerCase().endsWith('.md'))throw Error('Выбери файл Markdown .md')
 const lines=await api('decode?ext=.md',files[0])
 next=lines.map(t=>({Text:t,Label:'',Gain:100}))
 }else{
 files=files.filter(f=>/\.(mp3|wav)$/i.test(f.name)&&(!f.webkitRelativePath||f.webkitRelativePath.split('/').length===2)).sort((a,b)=>a.name.localeCompare(b.name,'ru',{numeric:true}))
 if(!files.length||files.length>10)throw Error('Выбери папку с 1–10 файлами WAV или MP3')
 for(const f of files){
 if(!current())return
 let wav
 try{wav=await api('decode?ext=.'+f.name.slice(-3).toLowerCase(),f)}catch(e){throw Error(f.name+' · '+e.message)}
 next.push({Text:'',Label:f.name.slice(0,-4).slice(0,64),Sound:wav,Gain:100})
 }
 }
 if(!current())return
 if(r.Items.length&&!await confirmAction('Заменить элементы текущего черновика?'))return
 if(!current())return
 r.Items=next
 if(!r.Name){r.Name=(sound?files[0].webkitRelativePath.split('/')[0]:files[0].name.slice(0,-3)).slice(0,58);$('#name').value=r.Name}
 rows()
 }catch(e){if(current())error(e)}
 finally{if(current()){if($('#err').textContent==='Проверяем файлы…')$('#err').textContent='';loading=false;$('#load').disabled=false;$('#kind').disabled=false;redial()}}
 }
 function rows(){
 const sound=r.Kind==='sound'
 source.toggleAttribute('webkitdirectory',sound);source.multiple=sound;source.accept=sound?'.wav,.mp3':'.md'
 $('#count').textContent='Секторы · '+r.Items.length+'/10'
 $('#rule').textContent=sound?'Выбери папку. WAV PCM16 или MP3, до 10 секунд каждый.':'Одна фраза на строку. Можно вводить вручную и менять порядок.'
 $('#load').innerHTML=icon('import')+(sound?'Папка звуков':'Файл .md')
 $('#line').hidden=sound;$('#line').disabled=r.Items.length>=10
 $('#items').innerHTML=r.Items.map((it,i)=>`<div class="item" style="--accent:${colors[r.Kind]}"><span class="mono">${String(i+1).padStart(2,'0')}</span>
 <div class="stack">${sound?'':`<input class="phrase" maxlength="512" aria-label="Фраза ${i+1}" placeholder="Текст сообщения" value="${esc(it.Text)}">`}
 <input ${sound?'':'hidden'} class="${sound?'':'short'} label" maxlength="64" placeholder="${sound?'Название звука':'Короткая подпись · необязательно'}" value="${esc(it.Label)}">
 ${sound?`<div class="inline">${btn('listen'+i,'play','Прослушать','icon')}<small>${clipSeconds(it).toFixed(1)} с</small><input type="range" style="--pct:${it.Gain}%" value="${it.Gain}" aria-label="Громкость"><small class="pc">${it.Gain}%</small></div>`:''}</div>
 <div class="actions">${btn('up'+i,'up','Выше','icon')}${btn('down'+i,'down','Ниже','icon')}${btn('drop'+i,'close','Убрать','icon')}</div></div>`).join('')
 all('#items .item').forEach((el,i)=>{
 const it=r.Items[i]
 el.querySelector('.label').oninput=e=>{it.Label=e.target.value;redial()}
 if(!sound)el.querySelector('.phrase').oninput=e=>{it.Text=e.target.value;redial()}
 else{
 hit('listen'+i,()=>listen(it))
 el.querySelector('[type=range]').oninput=e=>{it.Gain=+e.target.value;el.querySelector('.pc').textContent=it.Gain+'%'}
 }
 $('#up'+i).disabled=i===0;$('#down'+i).disabled=i===r.Items.length-1
 for(const [op,d] of [['up',-1],['down',1],['drop',0]])hit(op+i,()=>{stopLocal();r.Items.splice(i,1);if(d)r.Items.splice(i+d,0,it);rows()})
 })
 redial()
 }
 rows()
 if(!fresh)hit('remove',async()=>{if(!await confirmAction('Удалить колесо из пака?'))return;let next=editableLibrary();next.Packs[next.Active].Wheels.splice(index,1);await save(next,'Колесо удалено')})
 hit('save',async()=>{
 r.Name=r.Name.trim();if(!r.Name)throw Error('Укажи название колеса')
 if(r.Enabled&&!r.Key&&!r.Random)throw Error('Назначь клавишу')
 const n=buildDraft()
 const prior=idx;idx=fresh?n.Packs[n.Active].Wheels.length-1:index
 try{await save(n)}catch(e){idx=prior;throw e}
 })
}

function check(id,label,value){
 return `<label class="check"><input id="${id}" type="checkbox" ${value?'checked':''}>${esc(label)}</label>`
}
function options(id,title,values,v){
 return `<label>${esc(title)}<select id="${id}">${values.map(([k,x])=>`<option value="${esc(k)}" ${v===k?'selected':''}>${esc(x)}</option>`).join('')}</select></label>`
}
function numeric(id,title,val,max){return `<label>${title}<input type="number" id="${id}" step="10" min="0" max="${max}" value="${val}"></label>`}
function wire(o){
 for(const k of Object.keys(o)){
 const el=$('#'+k);if(!el||el.tagName==='BUTTON')continue
 el.addEventListener('input',()=>{o[k]=el.type==='checkbox'?el.checked:el.type==='number'||el.type==='range'?+el.value:el.value;changed=true})
 }
 hit('apply',async()=>{
 if(tab==='settings'&&o.Pepper!==lib.Options.Pepper&&Object.keys(o).every(k=>k==='Pepper'||o[k]===lib.Options[k])){
  await save({...lib,Options:o},'Настройки сохранены');return
 }
 const onlySize=tab==='settings'&&o.WheelSize!==lib.Options.WheelSize&&Object.keys(o).every(k=>k==='WheelSize'||o[k]===lib.Options[k])
 if(onlySize){await save({...lib,Options:o},'Размер колеса сохранён');return}
 if(tab==='settings'){
 o.GameSetup=true
 if(o.TeamKey)o.DefaultTeam=false
 if(o.AllKey)o.DefaultAll=false
 }
 if(o.Direct){
  if((!lib.Options.Direct||o.CaptureID!==lib.Options.CaptureID) && statusInfo.OS==='windows' && !await confirmAction('Во время клипа его могут слышать все приложения, использующие этот микрофон. Включить прямой режим?'))return
  o.Output='';o.Mic='';o.Monitor='';o.Virtual=false
 }else o.CaptureID=''
 if(!await prepareInput(o))return

 const restart=o.Virtual!==lib.Options.Virtual
 await save({...lib,Options:o},restart?'Закрой и заново запусти MorphWheels для изменения PipeWire':'Настройки сохранены')
 })
}
function paintQuad(s){
 const button=$('#quadAction')
 if(!button)return
 const state=s.Quad||0, active=state===2
 const key=s.TeamVoice||'не назначена'
 const action=s.QuadRunning?'stop':'start'
 const title={start:'Подключить микрофон',stop:'Отключить микрофон'}[action]
 button.dataset.action=action
 button.textContent=title
 button.setAttribute('aria-label',title)
 button.title=title
 button.classList.toggle('primary',action!=='stop')
 button.disabled=[1,3,4,5].includes(state)||!s.SessionInput
 if(action==='start'&&!lib.Options.AutoPTT){
  button.disabled=true
  button.title='Включи авто-PTT в разделе «Чат и PTT»'
 }
 const usbStart=$('#usbStart')
 if(usbStart&&!usbStart.hidden)usbStart.disabled=!!(s.Game||s.Playing||!active)
 const checkMic=$('#checkMic')
 if(checkMic)checkMic.disabled=!!(s.Game||s.Playing||!s.SessionInput||(state!==0&&!active)||checkMic.hasAttribute('aria-busy'))
 $('#activeInput').textContent=s.SessionInput||'Эффект не установлен'
 $('#quadKey').textContent=action==='start'&&!lib.Options.AutoPTT?button.title:'PTT команды · '+key
 const badge=$('#quadBadge')
 badge.textContent=['Выключен','Подключение…','Подключён','Отключение…','Завершён','Проверь сеанс','Ждём микрофон','Восстановление'][state]
 badge.classList.toggle('on',active)
 const info=$('#quadInfo')
 info.textContent=state===1?'Подключаем установленный эффект…':
  state===2?'В Dota 2 выбери этот же микрофон. Фраза добавится к голосу, а PTT останется нажатой до конца. Для отмены нажми Esc.':
  state===3?'Останавливаем передачу фраз…':
  state===6?'Подключи выбранный микрофон. MorphWheels ждёт тот же вход Windows.':
  state===7?'Ждём минимум 5 секунд и проверяем формат входа. Когда появится «Подключён», выбери фразу заново.':
  'Автоподключение использует установленный эффект без запроса прав администратора.'
 const discord=$('#discordPhase')
 const phases=[
  '',
  'Автоматическая проверка общего микрофона включена',
  'Проверяем микрофон Dota…',
  'Микрофон Dota готов. Можно подключать другие приложения.',
  'Проверяем потоки Dota и других приложений…',
  'Маршрут не подтверждён. Дождись проверки микрофона Dota.',
  'Проверяем, можно ли дважды переподключить микрофон Dota.',
  'Проверь микрофон, другие приложения записи и доступность эффекта.',
  'Для совместного режима нужен поток эффекта на 48 кГц.',
  'Проверяем другие приложения…',
  'Другие приложения подключены. Ждём микрофон Dota.',
  'Маршрут не подтверждён. Дождись проверки микрофона Dota.',
  'Повторно проверяем потоки общего микрофона…',
  'Передача приостановлена. Проверь Mute и дождись повторной проверки.',
  'Маршрут не подтверждён. Дождись проверки микрофона Dota.',
  'Ждём два переподключения микрофона Dota.',
  'Первое переподключение замечено. Через 5 секунд верни исходный вход Dota.',
  'Оба переподключения замечены. Проверяем поток…',
  'Готово · микрофон Dota переподключён'
 ]
 const auto=s.AutoCycle||{}, cycling=auto.step==='running', explicit=auto.savedDotaInput==='explicit'
 const note=$('#autoCycle')
 const outcomes={
  running:auto.recovery?'Возвращаем вход Dota в микшере Windows.':'Автоматически переподключаем микрофон Dota. Подожди до 15 секунд.',
  ready:'Два перезапуска подтверждены. Вход в микшере возвращён.',
  no_restart:'Вход в микшере возвращён. Перезапуск Dota не подтверждён.',
  one_restart:'Вход в микшере возвращён. Подтверждён только один перезапуск.',
  not_ready:'Вход в микшере возвращён. После двух перезапусков маршрут не подтверждён.',
  custom_input:'В микшере Windows у Dota свой вход. Настройка сохранена.',
  defaults_differ:'Входы по умолчанию не подтверждены. Автопереподключение пропущено.',
  different_input:'В настройках Dota сохранён другой вход. Автопереподключение пропущено.',
  user_changed:'Выбор в микшере изменился. Новый вход сохранён.',
  restore_pending:'Возврат входа не подтверждён. Фразы заблокированы. Оставь Dota и MorphWheels открытыми. Если предупреждение осталось, проверь микшер Windows и перезапусти MorphWheels с запущенной игрой.',
  recovered:'Прежнее назначение в микшере Windows отменено.',
  input_unverified:'Вход Dota пока не подтверждён. Проверь микрофон в игре.',
  observer_unavailable:'Проверка потока не запустилась. Микрофон не переключали.',
  game_unavailable:'Не удалось проверить процесс Dota.',
  cancelled:'Автопереподключение отменено.'
 }
 const viaGame=auto.method==='dota', pending=auto.step==='restore_pending'||auto.step==='dota_check_input'
 const wait=active&&!pending&&!cycling&&s.DiscordPhase===15&&s.CycleWait
 if(viaGame)Object.assign(outcomes,{
  running:'Переподключаем через Dota. Оставь игру в фокусе до окончания проверки.',
  no_restart:'Команды отправлены. Игра не подтвердила перезапуск микрофона. Проверь вход Dota.',
  one_restart:'Замечен один перезапуск. Проверь, вернулся ли исходный вход в Dota.',
  not_ready:'Два перезапуска замечены. Ждём подтверждения маршрута.',
  dota_unavailable:'Доступ к командам Dota не подтверждён. Проверь параметр переподключения в установщике и перезапусти игру.',
  dota_conflict:'Клавиша Insert уже используется. Проверь клавиши в игре и в MorphWheels.',
  dota_check_input:'Возврат входа не подтверждён. Проверь микрофон в настройках Dota.'
 })
 $('#copyAudioReport').disabled=cycling
 note.hidden=!auto.step||auto.step==='clean'||auto.step==='ready'||(!pending&&!cycling&&s.DiscordPhase!==15)||(!active&&!pending&&!(cycling&&auto.recovery))
 note.textContent=note.hidden?'':(outcomes[auto.step]||'Автопереподключение не выполнено. Подробности в диагностике.')+(explicit&&!viaGame&&!wait&&auto.step!=='ready'?' '+ 'В Dota сохранён конкретный микрофон. Игра может игнорировать микшер Windows.':'')
 if(!note.hidden&&!wait&&s.DiscordPhase===15&&auto.attempt===1&&auto.restored&&['no_restart','one_restart','not_ready'].includes(auto.step))note.textContent+=' '+'Возможен один повтор не раньше чем через 30 секунд.'
 if(!note.hidden&&s.DiscordPhase===15&&!viaGame&&auto.attempt===2&&!auto.recovery&&
  ((auto.restored&&['no_restart','one_restart','not_ready'].includes(auto.step))||
   ((!auto.writes||auto.restored)&&['input_unverified','game_unavailable','cancelled'].includes(auto.step))))note.textContent+=' '+'Возможна ещё одна проверка. Через 30 секунд выбери фразу заново. Пропущенная фраза не отправится.'
 if(wait){
  const messages={
   focus:'Вернись в Dota и оставь игру в фокусе для проверки микрофона.',
   ptt:'Отпусти кнопку голосового чата для проверки микрофона.',
   modifier:'Отпусти клавиши Ctrl, Alt, Shift и Win.',
   insert:'Отпусти Insert для проверки микрофона.',
   paused:'Сними паузу в MorphWheels.',
   auto_ptt_off:'Включи автоматическое нажатие кнопки голосового чата.',
   cooldown:'До следующей проверки осталось',
   playing:'Ждём окончания фразы.',
   configuration:'Ждём окончания настройки.',
   input:'Ждём готовности микрофона.'
  }
  note.hidden=false
  note.textContent=(messages[wait.reason]||'Готовимся к проверке микрофона…')+(wait.seconds?' '+wait.seconds+' s':'')
 }
 $('#restartGuide').hidden=!(active&&s.DiscordPhase===15&&!cycling&&!wait&&auto.step!=='restore_pending')
 $('#copyRestart').hidden=explicit||['defaults_differ','different_input','custom_input'].includes(auto.step)
 $('#defaultGuide').hidden=$('#copyRestart').hidden
 $('#explicitGuide').hidden=!$('#copyRestart').hidden
 discord.hidden=!active||cycling||auto.step==='restore_pending'
 discord.textContent=active?(s.DiscordPhase===18&&s.SharedRouteReady===false?phases[12]:(phases[s.DiscordPhase]||phases[1])):''
 $('#micMessage').textContent=!s.QuadRunning&&s.QuadMessage?s.QuadMessage:''
 $('#quadNote').textContent='Чтобы выбрать другой вход, закрой игру и MorphWheels. В меню «Пуск» открой «Настройка микрофона MorphWheels».'
}
// Reopening the dialog shows the latest report. Closing cancels only this run.
function usbDialog(){
 const prompts={
  before:['Контрольная фраза','Пока оставь микрофон подключённым.'],
  unplug:['Отключи микрофон от USB','Дождись следующей подсказки перед подключением.'],
  plug:['Подключи микрофон обратно','Используй тот же USB-порт. Ждём выбранный вход Windows.'],
  warming:['Микрофон запускается','Ждём минимум 5 секунд и проверяем формат входа.'],
  after:['Первая фраза после USB','Проверяем передачу сразу после восстановления.'],
  repeat:['Повторная передача','Проверяем ещё одну фразу в том же сеансе.']
 }
 show('Проверка USB · A3.4',
  '<small id="usbInput"></small><section id="usbStep" aria-live="polite"><small id="usbCounter"></small><h3 id="usbTitle"></h3><p id="usbHint"></p></section>'+
  '<small id="usbHelp">Закрой Dota 2 и другие приложения с микрофоном. Оставь это окно активным. Микрофон откроется только для проверки фраз. Говорить не нужно. Звука в наушниках не будет. Сохраняется только текстовый отчёт.</small>'+
  '<textarea id="usbReport" readonly hidden spellcheck="false" aria-label="Текст отчёта"></textarea><small id="usbPath" hidden></small>',
  btn('usbCopy','','Скопировать отчёт')+btn('usbCancel','','Остановить')+btn('usbStart','','Запустить тест','primary'))
 const panel=$('#usbStep'),start=$('#usbStart'),cancel=$('#usbCancel'),copy=$('#usbCopy'),report=$('#usbReport'),path=$('#usbPath')
 const live=()=>modal.open&&panel.isConnected
 const heading=$('#usbTitle'),hint=$('#usbHint'),counter=$('#usbCounter')
 $('#usbInput').textContent=statusInfo.SessionInput||'Микрофон не подключён'
 let timer,run=0
 start.disabled=true
 cancel.hidden=copy.hidden=true
 function update(s){
  if(!live())return
  const active=!s.Done,step=prompts[s.Step]
  run=active?s.Run:0
  panel.dataset.step=s.Step||'intro'
  start.hidden=active
  start.disabled=!!(statusInfo.Game||statusInfo.Playing||statusInfo.Quad!==2)
  cancel.hidden=!active
  copy.hidden=active||!s.Report
  report.hidden=copy.hidden
  path.hidden=!s.File
  path.textContent=s.File||''
  $('#usbHelp').hidden=active||!!s.Report
  counter.textContent=active?(Object.keys(prompts).indexOf(s.Step)+1)+' / 6':''
  if(active&&step){
   heading.textContent=step[0];hint.textContent=step[1]
   timer=setTimeout(()=>query('status'),300)
  }else if(s.Report){
   heading.textContent=s.Passed?'Восстановление подтверждено':'Проверка не завершена'
   hint.textContent='Скопируй отчёт или отправь файл. Приём в игре не проверялся.'
   report.value=s.Report
   report.scrollTop=report.scrollHeight
  }else{
   heading.textContent='Три фразы через микрофон'
   hint.textContent='Дождись подсказки об отключении USB. Программа проверит одну фразу до отключения и две после.'
  }
 }
 async function query(Action){
  clearTimeout(timer)
  try{
   const s=await api('usb-test',{Action,Run:run})
   if(!live()){
    if(Action==='start'&&!s.Done)api('usb-test',{Action:'cancel',Run:s.Run}).catch(()=>{})
    return
   }
   update(s)
  }catch(e){
   if(!live())return
   error(e)
   if(run)timer=setTimeout(()=>query('status'),1200)
   else start.disabled=false
  }
 }
 modal.addEventListener('close',()=>{
  clearTimeout(timer)
  if(run)api('usb-test',{Action:'cancel',Run:run}).catch(()=>{})
 },{once:true})
 hit('usbStart',()=>{ $('#err').textContent='';return query('start') })
 hit('usbCancel',()=>query('cancel'))
 hit('usbCopy',async()=>{
  report.focus();report.select()
  try{await navigator.clipboard.writeText(report.value)}
  catch{if(!document.execCommand('copy'))throw Error('Нажми Ctrl+C, чтобы скопировать отчёт')}
  $('#err').textContent='Отчёт скопирован'
 })
 query('status')
}

function wireQuad(o){
 const sync=()=>{
  o.ManualSession=!$('#autoMic').checked
  o.MuteHeadphones=!$('#hearClips').checked
  $('#Headphones').disabled=o.MuteHeadphones
 }
 for(const id of ['autoMic','hearClips'])$('#'+id).addEventListener('change',()=>{sync();changed=true})
 sync()
 paintQuad(statusInfo)
 hit('copyAudioReport',async()=>{
  const state=await api('status'), result=state.AutoCycle
  const report=['MorphWheels 0.22.0.35 · Windows x64',
   'Dota '+Number(!!state.Game)+' · Mic '+(state.Quad||0)+' · Route '+(state.DiscordPhase||0),
   'Active sessions '+(state.CaptureRoute?.sessions??0)+' · SFX '+(state.CaptureRoute?.effects??0)+' · Targeted '+(state.CaptureRoute?.targeted??0),
   'Live shared route · Ready '+Number(state.Quad===2&&state.DiscordPhase===18&&state.SharedRouteReady!==false&&result?.step!=='restore_pending')]
  const ms=n=>Number.isSafeInteger(n)&&n>=0?n+' ms':'—'
  const stages=state.MatchStages
  if(stages)report.push('From playable GSI · mic '+ms(stages.mic)+' · shared '+ms(stages.pair)+' · watch '+ms(stages.watch)+' · cycle '+ms(stages.cycle)+' · first '+ms(stages.first)+' · second '+ms(stages.second))
  if(Number.isSafeInteger(state.MatchSharedMs))report.push('First shared ready after playable GSI · '+state.MatchSharedMs+' ms')
  if(result){
   const method=result.method==='dota'?'Dota':'Windows'
   report.push('Last automatic attempt · '+method+' · '+result.step+' · Saved input '+(result.savedDotaInput||'unknown'),
    'Attempt '+(result.attempt||0)+' · Recovery '+Number(!!result.recovery))
   if(method==='Dota')report.push('Insert taps '+(result.taps||0)+' / 2 · Return requested '+Number(result.taps===2))
   else report.push('Set '+(result.writes||0)+' · Restore '+Number(!!result.restored)+' · HRESULT 0x'+(result.hresult||0).toString(16).padStart(8,'0'))
   report.push('During attempt · D10 '+Number(!!result.first)+' / '+Number(!!result.second)+' · Ready then '+Number(!!result.ready))
   for(const [i,edge] of (result.observer||[]).entries()){
    report.push('Observer '+(i===0?'switch':'return')+' · '+edge.result+' · lag '+edge.lag+' ms · max gap '+edge.gap+' ms · checks '+edge.checks)
   }
   const steps=result.steps
   if(steps)report.push('Cycle steps · observer '+ms(steps.arm)+' · to switch '+ms(steps.toSwitch)+' · between '+ms(steps.between)+' · after return '+ms(steps.afterReturn))
   if(result.elapsedMs)report.push('Cycle · '+(result.recheck?'recheck':'initial')+' · '+result.elapsedMs+' ms')
  }
  const next=state.CycleWait
  if(next&&state.DiscordPhase===15&&result?.step!=='running')report.push('Next · '+next.method+' · '+next.reason+(next.seconds?' · '+next.seconds+' s':'')+(next.recheck?' · recheck':''))
  const blocked=state.VoiceResult?.match(/MW12 · .*? · (Route [0-9]+ · Sessions [0-9]+ · SFX [0-9]+ · Reconnect [a-z_]+ #[0-9]+)$/)
  if(blocked&&state.DiscordPhase!==18)report.push('Last MW12 · '+blocked[1])
  const last=state.LastClip
  if(last)report.push('Last clip '+last.result+' · '+last.route+' · '+(last.code||'—')+' · '+last.clipMs+' ms · PTT '+last.pttHeldMs+' ms')
  if(last?.cancelReason||last?.stage)report.push('Stop · '+(last.cancelReason||last.code||'error')+' · '+(last.stage||'unknown'))
  try{await navigator.clipboard.writeText(report.join('\n'))}
  catch{throw Error('Скопировать не удалось. Открой «Помощь → Диагностика».')}
  toast('Отчёт скопирован')
 })
 hit('copyRestart',async()=>{
  const command=await api('restart-command')
  if(!command||$('#restartGuide').hidden||$('#copyRestart').hidden)throw Error('Проверь вход Dota и устройства по умолчанию в Windows. Команда недоступна.')
  try{await navigator.clipboard.writeText(command)}
  catch{throw Error('Нет доступа к буферу обмена. Выбери тот же микрофон в меню Dota.')}
  toast('Команда скопирована. Выполни её в консоли Dota.')
 })
 hit('usbCheck',()=>{if(changed)throw Error('Сначала сохрани изменения звука');usbDialog()})
 hit('checkMic',async()=>{
  const result=$('#micCheckResult'),button=$('#checkMic')
  button.disabled=true
  result.textContent='Проверяем эффект…'
  try{
   await api('quad',{Action:'check'})
   result.textContent='Эффект обрабатывает звук. Приём в игре не проверялся.'
  }catch(e){result.textContent=e.message}
  finally{button.disabled=!!(statusInfo.Game||statusInfo.Playing||!statusInfo.SessionInput)}
 })
 hit('quadAction',async()=>{
  const action=$('#quadAction').dataset.action
  if(action!=='stop'&&changed)throw Error('Сначала сохрани изменения звука')
  await api('quad',{Action:action})
  await status()
 })
}

function audioPage(list,msg){
 const o={...lib.Options},win=statusInfo.OS==='windows'
 const preferMic=win&&statusInfo.SessionInput&&!o.ManualSession&&o.AutoPTT&&!o.Direct&&!o.Virtual
 function devices(id,title,input,zero){
 const a=[['',zero],...list.filter(v=>v.Input===input).map(v=>[v.ID,list.some(x=>x!==v&&x.Input===input&&x.Name===v.Name)?v.Name+' · '+v.ID.slice(-9,-1):v.Name])]
 if(!a.some(v=>v[0]===o[id]))a.push([o[id],'Сохранённое устройство недоступно'])
 return options(id,title,a,o[id])
 }
 page.innerHTML=heading('Звук','Микрофон и громкость',btn('refresh','','Обновить')+btn('apply','','Сохранить','primary'))+
 `<div class="form">${msg?'<p class="callout alert">Аудиосервер недоступен · '+esc(msg)+'</p>':''}
 <section class="box"><div class="row"><h3>Микрофон игры</h3><small>${win?'Windows APO':'PipeWire'} · эксперимент</small></div>
 ${win?`<div class="quadTop"><b id="activeInput"></b><span id="quadBadge" role="status"></span></div>
 ${check('autoMic','Подключать микрофон при запуске MorphWheels',!o.ManualSession)}
 <p id="quadInfo" class="soft"></p><small id="micMessage" role="status"></small>
 <div class="actions">${btn('quadAction','','Подключить микрофон','primary')}${btn('usbCheck','audio','Проверить USB')}<small id="quadKey"></small></div>
 <small id="quadNote"></small>
 <small id="discordPhase" role="status"></small>
 <small id="autoCycle" role="status" hidden></small>
 <div class="actions">${btn('copyAudioReport','','Скопировать отчёт')}</div>
 <div id="restartGuide" hidden>
 <p id="explicitGuide" class="soft" hidden>Если вход по умолчанию совпадает с этим микрофоном, выбери его в Dota на 5 секунд и верни исходный микрофон.</p>
 <p id="defaultGuide" class="soft">Если в Dota выбран вход «По умолчанию», выполни команду в консоли игры. Через 5 секунд верни «По умолчанию» в настройках звука Dota, даже если статус не изменился.</p>
 ${btn('copyRestart','','Скопировать команду для Dota')}
 </div>
 <div class="listenOptions">
 ${check('hearClips','Воспроизводить фразы в наушниках',!o.MuteHeadphones)}
 ${devices('Headphones','Куда выводить фразы',false,'По умолчанию в Windows')}
 <small>Ты услышишь только фразу, без своего голоса. Громкость можно изменить в разделе «Воспроизведение».</small>
 </div>`:''}
 <div id="lastVoice" class="callout" style="user-select:text" role="status"></div>
 ${win?'<details class="legacyRoute"><summary>Дополнительная диагностика</summary>':''}
 ${win?'<div class="actions">'+btn('checkMic','','Проверить эффект без Dota')+'<small id="micCheckResult" role="status"></small></div><small>Закрой игру. Проверка ненадолго откроет микрофон без записи в файл и нажатия PTT.</small>':''}
 ${check('Direct','Передавать клипы в голосовой чат',o.Direct)}
 ${win?devices('CaptureID','Вход Dota 2',true,'Определять автоматически'):''}
 ${o.Output||o.Mic||o.Virtual||o.Monitor?`<div class="callout">${preferMic?'Микрофон из установщика имеет приоритет над прежним выходом.':'Сохранён прежний маршрут звука.'} ${btn('resetRoute','',preferMic?'Забыть прежний выход':'Перейти на локальный звук')}</div>`:''}
 <div id="directState" class="callout" role="status">Проверяем доступные устройства…</div>
 <small>${win?'Здесь проверяется отдельный пакет драйвера MorphAudio. Для эффекта из установщика он не нужен.':'MorphWheels ищет поток записи Dota 2. Вход игры и системные устройства не меняются. Для колёс в Steam добавь -gamestateintegration в параметры запуска Dota 2.'}</small>
 ${win?'</details>':''}
 </section>
 <section class="box"><h3>Воспроизведение</h3>
 <label>Громкость клипов <b id="loud">${o.Volume}%</b><input type="range" id="Volume" value="${o.Volume}"></label>
 <p class="soft">Проверка воспроизведёт сигнал на выбранном выходе без микрофона и PTT.</p>
 <div class="actions">${btn('test','play','Проверить звук')}${btn('stopTest','stop','Стоп')}</div><small id="testState" role="status"></small>
 </section>${win&&statusInfo.ManagedVoice?`<section class="box"><h3>Восстановление</h3>
 <p class="soft">Закрой Dota 2, чтобы вернуть прежний вход игры.</p>
 ${btn('undoDota','','Вернуть микрофон')}<small id="voiceState" role="status"></small></section>`:''}</div>`
 wire(o)
 if(win)wireQuad(o)
 if($('#resetRoute'))hit('resetRoute',async()=>{
  if(changed)throw Error('Сначала сохрани изменения звука')
  if(statusInfo.ManagedVoice)throw Error('Сначала верни микрофон в разделе «Звук»')
  if(!await confirmAction(preferMic?'Удалить прежний маршрут? Микрофон и наушники сохранятся.':'Сбросить прежний маршрут? Клип будет слышен только у тебя. Авто-PTT откроет твой микрофон, если эта настройка включена.'))return
  const next={...lib.Options,Virtual:false,Direct:false,Mic:'',Output:'',Monitor:'',CaptureID:''}
  if(await prepareInput(next))await save({...lib,Options:next},lib.Options.Virtual?'Закрой и заново запусти MorphWheels для изменения PipeWire':'Настройки сохранены')
 })
 let probeID=0
 const inspect=async()=>{
  const request=++probeID
  const item=$('#directState'),id=$('#CaptureID')?.value||''
  item.textContent='Проверяем вход…'
  if(win)$('#Direct').disabled=!o.Direct
  try{
   const info=await api('direct-status',{ID:id})
   if(request!==probeID||!item.isConnected||id!==($('#CaptureID')?.value||''))return
   if(win){
    if(!info.Authorized&&(!lib.Options.Direct||id!==lib.Options.CaptureID)){
     o.Direct=false
     $('#Direct').checked=false
    }
    $('#Direct').disabled=!o.Direct&&!info.Authorized
   }
   const installed=preferMic&&!info.Authorized&&info.ProfileMatch&&!o.Direct
   item.textContent=installed?info.Name:[info.Name,info.Detail].filter(Boolean).join(' · ')
   if(win&&info.ProfileMatch){
    const line=document.createElement('small')
    line.textContent=installed?'Профиль QuadCast S совпал. Отдельный драйвер здесь не используется. Состояние эффекта смотри в разделе «Микрофон игры».':info.PackageStaged?'Профиль QuadCast S совпал. Пакет включён в сборку.':'Профиль QuadCast S совпал. Подписанный пакет ожидается.'
    item.append(line)
   }
   if(info.Hardware){
    const details=document.createElement('details'),heading=document.createElement('summary'),code=document.createElement('code')
    heading.textContent='ИД оборудования';code.style.userSelect='all';code.textContent=info.Hardware;details.append(heading,code);item.append(details)
   }
   item.classList.toggle('alert',!info.Ready&&o.Direct)
  }catch(e){if(request===probeID&&item.isConnected)item.textContent=e.message}
 }
 $('#CaptureID')?.addEventListener('change',inspect)
 inspect()
 if($('#undoDota'))hit('undoDota',async()=>{
  if(changed)throw Error('Сначала сохрани изменения звука')
  if(!await confirmAction('Восстановить прежний вход Dota 2?'))return
  $('#voiceState').textContent=await api('dota-restore')
  await status()
 })
 $('#Volume').oninput=e=>{$('#loud').textContent=e.target.value+'%';e.target.style.setProperty('--pct',e.target.value+'%')}
 $('#Volume').style.setProperty('--pct',o.Volume+'%')
 hit('refresh',async()=>{if(await switchable())return render()})
 hit('test',async()=>{
 const state=$('#testState')
 await api('test',{Output:win?o.Headphones:'',Mic:''})
 if(state.isConnected)state.textContent='Проверка запущена. Результат появится внизу страницы.'
 })
 showResults(statusInfo)
 hit('stopTest',()=>api('stop'))
}
function settings(){
 const o={...lib.Options},win=statusInfo.OS==='windows',k=statusInfo.Keys||{}
 o.WheelSize=o.WheelSize||576
 const manual=(id,title,saved)=>`<div class="stack"><small>${title}</small><div class="inline"><button class="capture full" id="${id}"></button>${btn('reset'+id,'close','Вернуть автоопределение','icon')}</div><small>В игре · ${esc(saved||'не найдено')}</small></div>`
 page.innerHTML=heading('Настройки','Параметры действуют для всех паков',btn('apply','','Сохранить','primary'))+`<div class="form">
 <section class="box"><h3>Игровое колесо</h3>
 <div class="sizing"><div class="stack">
 <label for="WheelSize" class="row">Диаметр <b id="wheelPixels"></b></label>
 <input type="range" id="WheelSize" min="480" max="800" step="16" value="${o.WheelSize}">
 <div class="row"><small>480</small><small>800</small></div>
 <small>Размер в игре для всех колёс. Фразы занимают до пяти строк. В буфер копируется полный текст.</small>
 ${btn('sizeReset','','Вернуть 576 пикселей')}
 </div><div class="ratio"><canvas width="640" height="640" id="sampleWheel" aria-label="Масштаб колеса на экране Full HD"></canvas><small>1920 × 1080</small></div></div>
 </section>
 ${modePanel()}
 <section class="box"><h3>Запуск</h3>
 ${check('Autostart',win?'Запускать вместе с Dota 2':'Запускать в фоне при входе в систему',o.Autostart)}
 ${win?`<small>Наблюдатель запускается при входе в Windows. Steam запускает Dota напрямую. При прямой передаче менять микрофон игры не требуется.</small>
 <small id="steamState">Проверяем параметры…</small>
 ${statusInfo.ManagedVoice?btn('steamDetach','','Отключить автовыбор'):''}
 <div class="row"><span class="soft" id="matchState">${esc(statusInfo.Match||'Ожидание игры')}</span>${btn('steamSetup','','Настроить Steam')}</div>
 <small>При установке MorphWheels добавляет -gamestateintegration. Повтори настройку, если параметр пропал. Для записи понадобится закрыть Steam.</small>`:`<small>Добавь -gamestateintegration в параметры запуска Dota 2 в Steam. Для текста нужен wl-copy, для автоввода — sendshortcut и sendkeystate в Hyprland.</small><b id="matchState">${esc(statusInfo.Match||"Ожидание игры")}</b>`}
 </section><section class="box"><h3>Клавиши Dota 2</h3>
 <div class="row"><span class="soft" id="liveState"></span>${btn('rescan','','Обновить бинды Dota')}</div>
 <div class="grid">${manual('VoiceKey','PTT команды',k.TeamPTT)}<div class="stack"><small>PTT группы</small><b>${esc(k.PartyPTT||'Не найдено')}</b><small>Отдельный канал для группы.</small></div>${manual('TeamKey','Чат союзников',k.TeamChat)}${manual('AllKey','Общий чат',k.AllChat)}</div>
 <small>Крестик возвращает определение из конфига игры. Для PTT доступны Mouse4 и Mouse5.</small>
 ${k.Conflicts?.length?'<p class="callout alert">Возможные конфликты · '+esc(k.Conflicts.join(', '))+'</p>':''}
 </section>
<section class="box"><h3>Стандартные паки</h3>
 ${check('Pepper','Добавить перца',o.Pepper)}
 <p class="soft">Показать «Чёрного Мастера» и «Белого Мастера» с английскими фразами и шутками для взрослых. При выключении их горячие клавиши отключатся. Личные копии останутся.</p>
 </section>
<section class="box"><h3>Восстановление</h3><p class="soft">Добавятся недостающие стандартные паки. Твои колёса сохранятся.</p>${btn('restore','','Добавить исходные паки')}</section>
 </div>`
 const size=$('#WheelSize'),sample=$('#sampleWheel')
 let pendingFrame=0
 const refreshSize=()=>{
  const d=Number(size.value)
  size.style.setProperty('--pct',(d-480)/3.2+'%')
  $('#wheelPixels').textContent=d+' пикс.'
  sample.style.width=(100*d/1920)+'%'
  const current=ring()||{Kind:'team',Items:Array.from({length:8},(_,i)=>({Text:String(i+1)}))}
  cancelAnimationFrame(pendingFrame);pendingFrame=requestAnimationFrame(()=>{if(sample.isConnected)dial(sample,current,1%current.Items.length,d)})
 }
 size.oninput=refreshSize;refreshSize()
 hit('sizeReset',()=>{size.value=576;size.dispatchEvent(new Event('input',{bubbles:true}))})
 const updateMode=()=>describeMode(o)
 hit('autoBoth',()=>{
   $('#TextMode').value='send'
   $('#AutoPTT').checked=true
   for(const id of ['TextMode','AutoPTT']){
     const el=$('#'+id)
     el.dispatchEvent(new Event('input',{bubbles:true}))
     el.dispatchEvent(new Event('change',{bubbles:true}))
   }
 })
 for(const id of ['TextMode','AutoPTT'])$('#'+id).addEventListener('change',updateMode)
 for(const id of ['TeamKey','AllKey','VoiceKey'])$('#'+id).addEventListener('bound',updateMode)
 updateMode()
 showResults(statusInfo)
 if(win){
  const indicator=$('#steamState');steamAt=Date.now()
  api('steam-mode').then(v=>indicator.textContent=v).catch(()=>indicator.textContent='Проверь настройки Steam')
  if($('#steamDetach'))hit('steamDetach',async()=>{
   if(changed)throw Error('Сначала сохрани изменения')
   if(await confirmAction('Отключить прежний автовыбор микрофона?'))indicator.textContent=await api('steam-detach')
  })
  hit('steamSetup',async()=>{const b=$('#steamSetup');b.disabled=true;try{const msg=await api('steam-setup');indicator.textContent=msg;toast(msg)}finally{b.disabled=false}})
 }
 for(const id of ['VoiceKey' ,'TeamKey','AllKey']){
 capture(id,o,id,'Автоматически')
 hit('reset'+id,()=>{o[id]='';changed=true;capture(id,o,id,'Автоматически');updateMode()})
 }
 hit('rescan',async()=>{if(!await switchable())return;statusInfo=await api('rescan');await render()})
 hit('restore',async()=>{
  if(busy||!await switchable())return
  busy=true
  try{
   lib=await api('restore-defaults',{Revision:lib.Revision})
   changed=false;await render();toast('Стандартные паки доступны')
  }finally{busy=false}
 })
 wire(o)
}
function help(){
 page.innerHTML=heading('Помощь','MorphWheels 0.22.0.35 · RC2',btn('diagnostic','export','Диагностика'))+`<div class="form"><section class="box">
 <h3>Первый запуск</h3><p>Выбери пак слева. Удерживай клавишу выбранного колеса, наведи на сектор и отпусти. Центр, внешняя область и Esc отменяют выбор. В предпросмотре клип звучит только в приложении. Для случайной фразы союзникам назначь клавишу в настройках колеса. F12 может также делать снимок экрана в Steam.</p>
 <p>${statusInfo.OS==='windows'?'Колёса работают в активной Dota на карте с выбранным героем. Если на карте остаётся надпись «Ожидание матча», перезапусти игру через «Dota 2 + MorphWheels». Окно настроек поверх матча игра может не сообщать.':'Запусти MorphWheels перед игрой. Для определения матча добавь -gamestateintegration в параметры запуска Dota 2.'} Программа не блокирует игровые бинды и движение камеры. Используй оконный режим без рамки. Настройки можно закрыть и вернуться двойным кликом по приложению.</p>
 <details><summary>Колёса и паки</summary><p>Добавить колесо → тип → файл .md или папка WAV/MP3 → клавиша → Сохранить. Для звуков до 10 секунд, для фраз от 1 до 10 строк UTF-8. Черновик сохранится только после подтверждения. Меню рядом с названием пака открывает экспорт, удаление и переименование.</p></details>
 <details><summary>Как отправить сообщение?</summary><p>По умолчанию включена отправка в чат. Изменить режим можно в «Дополнительно → Чат и PTT». Выбор при отпускании открывает нужный чат, вставляет фразу и нажимает Enter. В режиме копирования вставляй текст вручную.</p></details>
 <details><summary>Как передать звук?</summary><p>Открой «Дополнительно → Звук». Вверху показан найденный вход игры. На NixOS включи прямую передачу через PipeWire. В Windows выбери микрофон при установке и укажи тот же вход в Dota 2. В разделе «Звук» можно выбрать наушники или отключить локальное воспроизведение. Авто-PTT включён по умолчанию. Проверь длительность и маршрут в «Чат и PTT → Последние действия». Само нажатие не передаёт локальный клип. Для остановки нажми Esc или кнопку «Стоп».</p></details>
 <details><summary>Hyprland и Wayland</summary><p>Проверь XDG Portal GlobalShortcuts, затем hyprctl globalshortcuts. Настрой привязки с фактическими ID, включая события отпускания. Запрошенные клавиши могут отличаться от назначения композитора. Отмена через центр или действие cancel.</p></details>
 </section></div>`
 hit('diagnostic',async()=>{
 const file=await api('diagnostic')
 show('Отчёт сохранён',`<p>Файл находится в домашней папке. Он содержит состояние игры, число колёс и расход ресурсов основного процесса за последний час. Фразы, аудио, имена устройств и ключи исключены. Отчёт никуда не отправлен.</p><p style="overflow-wrap:anywhere;user-select:all">${esc(file)}</p>`)
 })
}
function onboard(){
 show('Добро пожаловать в MorphWheels',`<p class="soft">Выбери стартовый пак. Можно переключаться между ними в любое время.</p>
 <div class="grid">${lib.Packs.map((p,i)=>btn('starter'+i,i%2?'sound':'team',p.Name)).join('')}</div>
 <div class="callout">1. Проверь колесо в предпросмотре.<br>2. Назначь клавиши в редакторе.<br>3. Проверь микрофон в разделе «Звук».</div>
 <p class="soft">После выбора текст отправится в чат. При выборе клипа откроется командный микрофон. Режимы можно изменить в «Чат и PTT».</p>`,btn('begin','','Начать','primary'))
 let a=lib.Active
 function choose(i){a=i;lib.Packs.forEach((_,j)=>$('#starter'+j).classList.toggle('activeKey',i===j))}
 choose(a);lib.Packs.forEach((_,i)=>hit('starter'+i,()=>choose(i)));hit('begin',async()=>{await changeActive(a)})
}
async function exitStudio(force){
 const result=await api(force?'exit-now':'exit')
 changed=false;stopLocal();closeModal()
 if(result==='waiting'){await status();return}
 ended=true
 const note=result==='deferred'?'Для восстановления микрофона закрой Dota и снова запусти MorphWheels с открытым Steam.':'Эту панель можно закрыть.'
 document.body.innerHTML='<main><h1>MorphWheels завершает работу</h1><p>'+note+'</p></main>'
}
function showWaiting(s){
 const box=$('#waiting')
 if(!box)return
 const on=!!s.Waiting
 const exit=$('#exit')
 if(exit.waiting!==on){exit.waiting=on;exit.innerHTML=icon('exit')+(on?'Отменить выход':'Завершить')}
 if($('#micRestore'))$('#micRestore').textContent=s.ManagedVoice?'При выходе приложение вернёт прежний вход. Если игра открыта, возврат отложится до её закрытия.':'Сейчас нет запланированного возврата микрофона.'
 if(on&&$('#waitMic'))$('#waitMic').textContent=s.Relay&&!s.Paused?'Настроенный ручной PTT остаётся доступен в игре.':'Передача речи через MorphWheels сейчас не подтверждена.'
 if(on===!box.hidden)return
 box.hidden=!on
 $('#page').inert=on
 if(!on){box.innerHTML='';return}
 closeModal()
 stopLocal()
 box.innerHTML='<h2>Ждём закрытия Dota 2</h2><p>Колёса выключены. После закрытия игры MorphWheels вернёт прежний вход и завершит работу.</p><p class="soft" id="waitMic"></p><div class="actions">'+btn('continueGame','','Отменить выход','primary')+btn('exitNow','','Выйти сейчас')+'</div>'
 $('#waitMic').textContent=s.Relay&&!s.Paused?'Настроенный ручной PTT остаётся доступен в игре.':'Передача речи через MorphWheels сейчас не подтверждена.'
 hit('continueGame',async()=>{await api('resume-session');await status()})
 hit('exitNow',()=>ask('Выйти сейчас?','<p>Передача речи прекратится. Если Dota ещё открыта, для возврата закрой игру и повторно запусти MorphWheels в том же профиле Steam.</p>','Выйти сейчас',()=>exitStudio(true),true))
}
async function start(){
 const fonts=Promise.all([document.fonts.load('700 16px Manrope'),document.fonts.load('400 14px Manrope')]).catch(()=>{})
 if(!tok)throw Error('Запусти MorphWheels с рабочего стола для доступа к панели.')
 $('#language').insertAdjacentHTML('afterbegin',icon('language'))
 hit('language',async()=>{
  if(busy||editing||!await switchable())return
  const Language=document.documentElement.lang==='en'?'ru':'en'
  await adjust({Options:{...lib.Options,Language}})
  changed=false
  location.reload()
 })
 $('#exit').innerHTML=icon('exit')+'Завершить'
 $('#extras summary').innerHTML=icon('settings',21)
 $('#playGame').innerHTML=icon('play',16)+'<span>Запустить </span>Dota 2'
 hit('home',()=>$('#tabrings')?.click())
 hit('playGame',async()=>{if(changed)throw Error('Сохрани изменения перед запуском');toast(await api('play'))})
 document.addEventListener('click',e=>all('.menu[open]').forEach(m=>{if(!m.querySelector('summary').contains(e.target))m.open=false}))
 document.addEventListener('keydown',e=>{
  const m=e.target.closest('.menu[open]')
  if(!m)return
  if(e.key==='Escape'){m.open=false;m.querySelector('summary').focus();return}
  const keys=['ArrowUp','ArrowDown','Home','End']
  if(!keys.includes(e.key))return
  e.preventDefault()
  const targets=[...m.querySelectorAll('button:not(:disabled)')]
  const i=targets.indexOf(e.target),n=targets.length
  if(n)targets[e.key==='Home'?0:e.key==='End'?n-1:e.key==='ArrowDown'?(i+1)%n:i<1?n-1:i-1].focus()
 })
 document.addEventListener('focusin',e=>all('.menu[open]').forEach(m=>{if(!m.contains(e.target))m.open=false}))
 $('#stop').innerHTML=icon('stop',15);$('#stop').setAttribute('aria-label','Остановить звук')
 hit('exit',async()=>{
  await status()
  if(offline)throw Error('Нет связи с приложением')
  if(statusInfo.Waiting){await api('resume-session');await status();return}
  const auto=statusInfo.ManagedVoice
  const game=auto&&statusInfo.Game
  const detail=game?'Пока игра открыта, приложение останется в трее. Колёса отключатся. После закрытия Dota вернётся прежняя настройка микрофона и MorphWheels завершится.':auto?'Приложение вернёт прежний вход, если он не был изменён вручную. Если Dota открыта, выход отложится до её закрытия.':'Колёса и звук остановятся.'
  ask(game?'Выйти после Dota 2?':'Завершить MorphWheels?',`<p>${detail}</p><small>Несохранённые изменения будут потеряны. Закрытие окна оставляет приложение в трее.</small>`,game?'Выйти после Dota':'Завершить',()=>exitStudio(false),true)
 })
 hit('stop',async()=>{stopLocal();await api('stop');toast('Остановлено')})
 hit('pause',async()=>{await api('pause');await status()})

 const [state]=await Promise.all([api('state'),status(),fonts])
 lib=state
 await render();if(statusInfo.OS!=='windows'&&!statusInfo.Waiting&&lib.Revision===1)onboard()
 let timer
 function schedule(refresh){
  clearInterval(timer)
  if(document.hidden||ended)return
  if(refresh)status()
  timer=setInterval(()=>{if(!document.hidden&&!ended)status()},2500)
 }
 schedule(false)
 document.addEventListener('visibilitychange',()=>{
  clearTimeout(resizeDialTimer)
  redrawDials()
  schedule(true)
 })
 window.addEventListener('pagehide',()=>{clearInterval(timer);stopLocal()})
 window.addEventListener('pageshow',e=>{if(e.persisted)schedule(true)})
}
document.addEventListener('input',e=>{if(e.target.type==='range'&&e.target.id!=='WheelSize')e.target.style.setProperty('--pct',e.target.value+'%')})
window.onbeforeunload=e=>{if(changed||editing){e.preventDefault();e.returnValue=''}}
function nativeState(name){try{window.chrome?.webview?.postMessage(name)}catch{}}
start().then(()=>{
 // A hidden WebView may stop scheduling frames between the two callbacks.
 let ready=false
 const done=()=>{
  if(ready)return
  ready=true
  document.removeEventListener('visibilitychange',done)
  nativeState('mw-ui-ready')
 }
 if(document.hidden)done()
 else{
  document.addEventListener('visibilitychange',done)
  requestAnimationFrame(()=>requestAnimationFrame(done))
 }
}).catch(e=>{
 page.textContent='Не удалось открыть библиотеку. '+e.message
 nativeState('mw-ui-failed')
})
