function modePanel(){
 const o=lib.Options
 return `<section class="routing box"><div class="row"><h3>Чат и PTT</h3>${btn('autoBoth','','Включить оба')}</div>
 <div class="stack">
 ${options('TextMode','После выбора текста',[['local','Показать в панели'],['copy','Копировать в буфер обмена'],['send','Отправить в чат']],o.TextMode)}
 <small id="chatModeHint"></small></div>
 <div class="stack">
 ${check('AutoPTT','Удерживать PTT на время клипа',o.AutoPTT)}
 <small id="voiceModeHint"></small></div>
 <small class="callout">Автоввод может нарушать правила Steam. Закрой чат, консоль и другие окна поверх игры перед выбором фразы.</small>
 <details><summary>Задержки и интервал</summary><div class="grid">
 ${numeric('Before','До клипа, мс',o.Before,1500)}${numeric('After','После клипа, мс',o.After,1500)}
 ${numeric('Interval','Между действиями одного типа, мс',o.Interval,30000)}
 </div></details>
 <details open><summary>Последние действия</summary><div class="stack"><small id="lastChat"></small><small id="lastVoice"></small></div></details></section>`
}
function describeMode(o){
 const keys=statusInfo.Keys||{}
 const team=o.TeamKey||keys.TeamChat||'ENTER',all=o.AllKey||keys.AllChat||'SHIFT+ENTER'
 const voice=o.VoiceKey||keys.TeamPTT||'не определена'
 $('#chatModeHint').textContent={local:'Фраза остаётся в панели.',copy:'Буфер заменяется. Вставь и отправь фразу вручную.',send:'Союзники · '+team+'   /   Все · '+all+'. Фраза заменяет содержимое буфера обмена.'}[$('#TextMode').value]
 const enabled=$('#AutoPTT').checked
 $('#autoBoth').hidden=enabled&&$('#TextMode').value==='send' 
 const route=o.Direct?'Прямой режим':(o.Output||o.Virtual)?'Проверь вход игры и выход клипов':'Клип слышишь только ты. Команда может слышать твой микрофон'
 const hint=$('#voiceModeHint')
 if(statusInfo.Quad===2){
  hint.textContent=(statusInfo.SessionInput||'PTT')+' · '+voice+' · '+ 'Сеанс удерживает клавишу автоматически.'
  hint.classList.remove('warn')
  return
 }
 if(statusInfo.OS==='windows'&&enabled&&!o.ManualSession&&!o.Direct&&(!o.Output||statusInfo.SessionInput)&&!o.Virtual){
  hint.textContent='Проверь подключение микрофона в разделе «Звук».'
  hint.classList.add('warn')
  return
 }
 hint.textContent='Кнопка команды · '+voice+'. '+(enabled?route+'.':'PTT вручную.')
 if(enabled&&voice==='не определена')hint.textContent='Авто-PTT ждёт назначения кнопки. Выбери «Клавиши Dota 2 → PTT команды».'
 hint.classList.toggle('warn',enabled&&(!o.Direct&&!o.Output&&!o.Virtual||voice==='не определена'))
}
async function prepareInput(o){
 const prev=lib.Options, k=statusInfo.Keys||{}
 o.DefaultTeam=o.TextMode==='send'&&!o.TeamKey
 o.DefaultAll=o.TextMode==='send'&&!o.AllKey
 o.LocalPTT=!!(o.AutoPTT&&!o.Direct&&!o.Output&&!o.Virtual)

 const chat=o.TextMode==='send'&&(prev.TextMode!=='send'||o.TeamKey!==prev.TeamKey||o.AllKey!==prev.AllKey)
 const voice=o.AutoPTT&&(!prev.AutoPTT||o.LocalPTT!==prev.LocalPTT||o.VoiceKey!==prev.VoiceKey||o.Direct!==prev.Direct||o.Output!==prev.Output||o.Virtual!==prev.Virtual)
 if(chat||voice){
  const lines=['Разрешить действия после выбора в Dota 2?']
  if(chat)lines.push('Отправка в выбранный чат с заменой буфера обмена.')
  if(voice&& !o.VoiceKey && !k.TeamPTT)lines.push('Укажи командный PTT в разделе «Клавиши Dota 2». Пока кнопка неизвестна, авто-PTT недоступен.')
  else if(voice)lines.push('Удержание командной кнопки '+(o.VoiceKey||k.TeamPTT)+' на время клипа.'+(o.LocalPTT&&statusInfo.Quad!==2&&o.ManualSession?' Откроется твой микрофон. Сам клип останется локальным.':''))
  lines.push('Правила Steam ограничивают автоматизацию. Возможны санкции.')
  if(!await confirmAction(lines.join('\n\n')))return false
 }
 if(chat||voice||o.TextMode!==prev.TextMode||o.AutoPTT!==prev.AutoPTT){o.InputPreset=false;o.InputConfirmed=o.TextMode==='send'||o.AutoPTT;o.GameSetup=true}
 return true
}
function showResults(s){
 if($('#lastChat'))$('#lastChat').textContent='Чат · '+(s.ChatResult||'Нет выбора в Dota')
 if($('#lastVoice'))$('#lastVoice').textContent='Звук · '+(s.VoiceResult||'Нет выбора в Dota')
}
