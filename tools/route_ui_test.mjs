// Run the client status renderer and clipboard handler without an audio device.
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import vm from 'node:vm'
const read = file => readFileSync(new URL('../web/'+file,import.meta.url),'utf8')
const raw=read('app.js')
const catalog=JSON.parse(read('en.json'))
const literal=/[А-ЯЁа-яё](?:[А-ЯЁа-яёA-Za-z0-9 ,.?!:;%·—–…()«»→ /+_‑-]*[А-ЯЁа-яёA-Za-z0-9…!?».)%])?/g
for (const lang of ['ru','en']){
 const code=lang==='ru'?raw:raw.replace(literal,k=>catalog[k]||k)
 const nodes=new Map()
 const $=key=>{
  if(!nodes.has(key))nodes.set(key,{dataset:{},setAttribute(){},hasAttribute(){return false},classList:{toggle(){}}})
  return nodes.get(key)
 }
 let copy,report
 const state={Game:true,Quad:2,QuadRunning:true,SessionInput:'Private name',DiscordPhase:15,
  CaptureRoute:{sessions:2,effects:1,targeted:0},AutoCycle:{step:'no_restart',attempt:3,writes:2,restored:true},
  VoiceResult:'MW12 · Private test · Route 15 · Sessions 2 · SFX 1 · Reconnect no_restart #3'}
 const env=vm.createContext({$,state,lib:{Options:{AutoPTT:true}},hit:(_,f)=>{copy=f},toast(){},
  api:async()=>state,navigator:{clipboard:{writeText:async text=>{report=text}}}})
 const section=(start,end)=>{const a=code.indexOf(start),b=code.indexOf(end,a)
  assert.ok(a>=0&&b>a)
  return code.slice(a,b)}
 vm.runInContext(section('function paintQuad(','function usbDialog(')+
  section(" hit('copyAudioReport',"," hit('copyRestart',"),env)
 async function paint(){
  env.paintQuad(state)
  await copy()
  assert.doesNotMatch(report,/Private|undefined|NaN/)
 }
 await paint()
 assert.match(report,/Live shared route · Ready 0/)
 assert.match(report,/Last MW12 · Route 15/)
 state.DiscordPhase=18
 state.LastClip={result:'complete',route:'microphone',clipMs:2163,pttHeldMs:3047}
 await paint()
 assert.equal($('#autoCycle').hidden,true)
 assert.equal($('#discordPhase').hidden,false)
 assert.match(report,/Live shared route · Ready 1/)
 assert.match(report,/Last automatic attempt · Windows · no_restart/)
 assert.doesNotMatch(report,/Last MW12|· Ready 0/)
 assert.match(report,/Last clip complete · microphone · — · 2163 ms · PTT 3047 ms/)
 state.AutoCycle={step:'ready',method:'dota',taps:2,first:true,second:true,ready:true}
 await paint()
 assert.match(report,/Insert taps 2 \/ 2 · Return requested 1/)
 assert.doesNotMatch(report,/Restore 0/)
 state.DiscordPhase=15
 await paint()
 assert.equal($('#autoCycle').hidden,true)
 state.AutoCycle=null
 state.CycleWait={method:'dota',reason:'focus'}
 await paint()
 assert.equal($('#restartGuide').hidden,true)
 assert.match($('#autoCycle').textContent,lang==='ru'?/фокусе/:/focus/)
 assert.match(report,/Next · dota · focus/)
 state.CycleWait={method:'auto',reason:'cooldown',seconds:12,recheck:true}
 await paint()
 assert.match(report,/Next · auto · cooldown · 12 s · recheck/)
 delete state.CycleWait
 state.LastClip={result:'cancelled',route:'microphone',clipMs:2163,pttHeldMs:2441,cancelReason:'focus_lost',stage:'tail'}
 state.MatchStages={mic:0,pair:123,watch:790,cycle:845,first:1076,second:-1}
 state.MatchSharedMs=0
 state.AutoCycle={method:'dota',step:'ready',first:true,second:true,ready:true,elapsedMs:5998,recheck:true,steps:{arm:32,toSwitch:260,between:2048,afterReturn:3690}}
 await paint()
 assert.match(report,/First shared ready after playable GSI · 0 ms/)
 assert.match(report,/From playable GSI · mic 0 ms · shared 123 ms · watch 790 ms · cycle 845 ms · first 1076 ms · second —/)
 assert.match(report,/Cycle steps · observer 32 ms · to switch 260 ms · between 2048 ms · after return 3690 ms/)
 delete state.MatchStages
 assert.match(report,/Cycle · recheck · 5998 ms/)
 assert.match(report,/Stop · focus_lost · tail/)
 assert.doesNotMatch(report,/Next ·/)
 state.AutoCycle={step:'one_restart',method:'dota',first:true,taps:2,observer:[
  {result:'accepted',lag:9,gap:2,checks:4},{result:'sample_gap',lag:3,gap:12,checks:1}]}
 await paint()
 assert.match(report,/Observer switch · accepted · lag 9 ms · max gap 2 ms · checks 4/)
 assert.match(report,/Observer return · sample_gap · lag 3 ms · max gap 12 ms · checks 1/)
 assert.match(report,/Live shared route · Ready 0/)
 state.AutoCycle={step:'observer_unavailable'}
 await paint()
 assert.match($('#autoCycle').textContent,lang==='ru'?/не запустилась/:/could not start/)
 state.AutoCycle={step:'dota_conflict',method:'dota'}
 await paint()
 assert.match($('#autoCycle').textContent,/Insert/)
 state.DiscordPhase=18
 state.AutoCycle={step:'restore_pending',writes:1}
 await paint()
 assert.equal($('#autoCycle').hidden,false)
 assert.equal($('#discordPhase').hidden,true)
 assert.match(report,/Live shared route · Ready 0/)
 console.log(lang,'PASS Route 15 → 18, historical attempt, cancellation and recheck, conflict, restore')
}
