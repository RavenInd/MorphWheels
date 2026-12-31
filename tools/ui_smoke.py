"""Run against an isolated -web-only binary. Never interact with a real Steam session."""
import argparse, os, tempfile, subprocess, pathlib, re, shutil
from playwright.sync_api import sync_playwright, expect

parser = argparse.ArgumentParser()
parser.add_argument("binary",type=pathlib.Path)
parser.add_argument("--chromium")
parser.add_argument("--screenshots",type=pathlib.Path)
args = parser.parse_args()

def check(page,url):
    errors=[]
    page.set_default_timeout(5500)
    page.on('pageerror',lambda err: errors.append(str(err)))
    page.on('dialog',lambda d:(errors.append(d.message), d.dismiss()))
    q={'state':2,'checks':0}
    def session(route):
        action=route.request.post_data_json['Action']
        if action=='check':
            q['checks']+=1
        else:
            q['state']={'start':2,'stop':0}[action]
        route.fulfill(json=True)
    page.route('**/quad',session)
    usb={'phase':'','passed':False}
    def usb_test(route):
        action=route.request.post_data_json['Action']
        if action=='start':usb.update(phase='before',passed=False)
        elif action=='cancel':usb.update(phase='done',passed=False)
        phase=usb['phase']
        route.fulfill(json=dict(Step=phase,Run=73,Done=phase in ('','done'),Passed=usb['passed'],
                                Report='A3.4 local test' if phase=='done' else '',File=''))
    page.route('**/usb-test',usb_test)
    def status(route):
        reply=route.fetch().json()
        route.fulfill(json={**reply, 'SharedRouteReady':q.get('phase',0)==18,'DiscordPhase':q.get('phase',0),'AutoCycle':q.get('report'),'VoiceResult':'01:02:03 · MW12 · Private test · Route 15 · Sessions 2 · SFX 1 · Reconnect one_restart #2','CaptureRoute':dict(sessions=3,effects=2,targeted=1),'LastClip':dict(result='complete',route='session',clipMs=1050,pttHeldMs=1450), 'OS':'windows','Game':False,'TeamVoice':'MOUSE4','SessionInput':'Microphone USB','Quad':q['state'],'QuadRunning':q['state']!=0})
    page.route('**/status',status)
    mic='{0.0.1.00000000}.{10000000-1111-2222-3333-444444444444}'
    output='{0.0.0.00000000}.{20000000-1111-2222-3333-444444444444}'
    page.route('**/devices',lambda r:r.fulfill(json=[dict(ID=mic,Name='Microphone USB',Input=True),dict(ID=output,Name='INZONE Buds - Game',Input=False)]))
    page.route('**/direct-status',lambda r:r.fulfill(json={'Name':'USB Mic','ProfileMatch':True, 'Authorized':False, 'Ready':False}))
    page.add_init_script("""{
      window.mwSignals=[]
      window.chrome=window.chrome||{}
      window.chrome.webview={postMessage:m=>window.mwSignals.push(m)}
    }""")
    page.goto(url)
    def click(id):
        page.locator('#'+id).click()
    def menu(id):
        page.locator('#extras summary').click()
        click(id)
    def shot(name):
        if args.screenshots:
            args.screenshots.mkdir(exist_ok=True)
            page.wait_for_timeout(180)
            page.screenshot(path=str(args.screenshots/(name+'.png')))
    page.wait_for_selector('#wheel')
    assert page.locator('.brand img').evaluate('el => el.complete && el.naturalWidth > 0 && el.src.endsWith("/mark.svg")')
    expect(page.locator('link[rel=icon]')).to_have_attribute('href', '/icon.svg')
    expect(page.locator('#buildTag')).to_have_text('v0.22.0.35')
    assert 'RC2' in page.title()
    assert page.locator('#packList option').all_text_contents()==['Саппорт','Кор','Комментатор']
    original=page.evaluate("lib.Packs.map(p=>[p.Name,...p.Wheels.map(w=>[w.Name,w.Key,w.Items.map(i=>i.Text||i.Label)])])")
    sizes=[(640,540),(695,525),(820,520),(900,690),(1024,600),(1150,764),(1200,800),(1280,720),(1366,768),(1536,864),(1680,900),(1920,1080)]
    for lang in ('ru','en'):
        page.wait_for_selector(f'html[lang="{lang}"] #wheel')
        assert original==page.evaluate("lib.Packs.map(p=>[p.Name,...p.Wheels.map(w=>[w.Name,w.Key,w.Items.map(i=>i.Text||i.Label)])])")
        shot(lang+'-main')
        page.set_viewport_size(dict(width=1150,height=764))
        page.locator('#extras summary').click()
        expect(page.locator('#language')).to_have_text('English' if lang=='ru' else 'Русский')
        assert page.evaluate("""()=>{
          const a=document.querySelector('#language'),b=document.querySelector('#tabhelp')
          return !!a.querySelector('svg')&&a.querySelector('svg').getBoundingClientRect().x===b.querySelector('svg').getBoundingClientRect().x&&
            ['fontWeight','gap','justifyContent','fontSize','paddingLeft'].every(prop=>getComputedStyle(a)[prop]===getComputedStyle(b)[prop])
        }""")
        shot(lang+'-menu')
        page.locator('#extras summary').click()
        # Simulate extra wheels in this page only. No changes go to disk.
        for count in [4,5]:
            page.evaluate("""count=>{
              const ws=pack().Wheels
              ws.push({...ws[0],Name:'Длинное название колеса '+count,Key:'F'+count,Random:''})
              idx=1
              dashboard()
            }""",count)
            assert page.locator('.wheels .card:visible').count()==count
            assert page.locator('#prevPage,#nextPage,.pager').count()==0
            assert page.locator('#add').count()==int(count<5)
            for w,h in sizes:
                page.set_viewport_size(dict(width=w,height=h))
                bad=page.evaluate("""()=>{
                  const stack=document.querySelector('.wheels').getBoundingClientRect()
                  const last=document.querySelector('.level').getBoundingClientRect()
                  const cards=[...document.querySelectorAll('.card')].map(b=>b.getBoundingClientRect())
                  return cards.some((c,i)=>c.top<stack.top-1||c.bottom>stack.bottom+1||c.bottom>last.top||(i&&cards[i-1].bottom>c.top))||
                    last.bottom>innerHeight+1||document.querySelector('.rings').scrollHeight>document.querySelector('.rings').clientHeight+1
                }""")
                if bad:errors.append([lang,count,w,h,'card overflow'])
                if count==5 and w in (640,1150):shot(lang+'-five-'+str(w))
        click('r4')
        expect(page.locator('#r4')).to_have_attribute('aria-pressed','true')
        page.evaluate("""()=>{pack().Wheels.splice(3);idx=0;dashboard()}""")
        page.set_viewport_size(dict(width=1150,height=764))
        for index in [0,1]:
            click('r'+str(index))
            for w,h in sizes:
                page.set_viewport_size(dict(width=w,height=h))
                bad=page.evaluate("""()=>['html','body','.main','#page','.rings','.preview','.stage','.platter','#hint'].filter(s=>{
                  const q=document.querySelector(s),r=q.getBoundingClientRect()
                  return q.scrollWidth-q.clientWidth>1||q.scrollHeight-q.clientHeight>1||r.bottom>innerHeight+1||r.right>innerWidth+1||r.left<0||r.top<0})""")
                if bad:errors.append([lang,index,w,h,bad])
        page.set_viewport_size(dict(width=1150,height=764))
        assert page.evaluate("""()=>{
          const c={getBoundingClientRect:()=>({top:0,left:0,width:640,height:640})}
          for(let n=1;n<=10;n++)for(let i=0;i<n;i++)for(const dir of [-1,1]){
            const at=offset=>{const a=((i+dir/2)*360/n+dir*offset)*Math.PI/180
            return locate(c,n,{clientX:320+200*Math.sin(a),clientY:320-200*Math.cos(a)},i)}
            if(at(0)!==i||at(2.4)!==i||at(3)!==(n+i+dir)%n||locate(c,n,{clientX:320,clientY:320},i)!==-1)return false
          }return true}""")
        click('r0')
        click('edit')
        orig=page.locator('#kind').input_value()
        page.select_option('#kind','sound' if orig!='sound' else 'team')
        page.wait_for_selector('#confirmAction')
        assert page.evaluate("document.activeElement.id")=='decline'
        shot(lang+'-dialog')
        page.keyboard.press('Escape')
        page.locator('#confirmAction').wait_for(state='detached')
        assert page.locator('#kind').input_value()==orig and page.locator('#modal').is_visible()
        click('remove')
        click('decline')
        click('x')
        page.locator('#modal *').first.wait_for(state='detached')
        menu('tabaudio')
        page.wait_for_selector('#quadAction')
        expect(page.locator('#quadKey')).to_contain_text('MOUSE4')
        expect(page.locator('#autoMic')).to_be_checked()
        expect(page.locator('#hearClips')).to_be_checked()
        expect(page.locator('#discordMic')).to_have_count(0)
        for phase, en, ru in [(10,'Other apps connected','Другие приложения подключены'),(11,'Route unconfirmed','Маршрут не подтверждён'),(5,'Route unconfirmed','Маршрут не подтверждён'),(6,'Checking whether','Проверяем, можно ли'),(12,'Rechecking','Повторно'),(13,'paused','приостановлена'),(14,'Route unconfirmed','Маршрут не подтверждён'),(15,'two Dota','два переподключения'),(16,'First restart','Первое переподключение'),(17,'Both restarts','Оба переподключения'),(18,'reconnected','переподключён')]:
            value, button = page.evaluate('''phase=>{
                paintQuad({...statusInfo,Quad:2,DiscordPhase:phase,SharedRouteReady:phase===18})
                return [$('#discordPhase').textContent,!!$('#copyRestart').offsetWidth]
            }''',phase)
            assert (ru if lang=='ru' else en) in value, value
            assert button==(phase==15)
        page.evaluate('''()=>{Object.defineProperty(navigator, 'clipboard', {configurable:true,value:{writeText:async t=>{
            window.copiedAudioReport=t
            document.documentElement.dataset.copied=t
        }}})}''')
        q['report']={'step':'one_restart','attempt':2,'restored':True,'writes':1,'first':True,'second':False,'ready':False}
        click('copyAudioReport')
        expect(page.locator('#toast')).to_contain_text('Отчёт скопирован' if lang=='ru' else 'Report copied')
        del q['report']
        assert 'Last clip complete · session · — · 1050 ms · PTT 1450 ms' in page.evaluate('window.copiedAudioReport')
        assert 'Active sessions 3 · SFX 2 · Targeted 1' in page.evaluate('window.copiedAudioReport')
        assert 'Attempt 2 · Recovery 0' in page.evaluate('window.copiedAudioReport')
        assert 'Last MW12 · Route 15 · Sessions 2 · SFX 1 · Reconnect one_restart #2' in page.evaluate('window.copiedAudioReport')
        assert 'Private test' not in page.evaluate('window.copiedAudioReport')
        assert 'MorphWheels 0.22.0.35' in page.evaluate('window.copiedAudioReport')
        assert 'Microphone USB' not in page.evaluate('window.copiedAudioReport')
        q['phase']=18
        q['report']=dict(step='no_restart',attempt=3,writes=2,restored=True)
        page.evaluate('window.copiedAudioReport=""')
        click('copyAudioReport')
        expect(page.locator('html')).to_have_attribute('data-copied',re.compile(re.escape('Live shared route · Ready 1')))
        live=page.evaluate("window.copiedAudioReport")
        assert 'Last automatic attempt · Windows · no_restart' in live and 'Last MW12' not in live and '· Ready 0' not in live,live
        q['report']=dict(step='ready',attempt=2,method='dota',taps=2,first=True,second=True,ready=True)
        click('copyAudioReport')
        expect(page.locator('html')).to_have_attribute('data-copied',re.compile(re.escape('Insert taps 2 / 2 · Return requested 1')))
        assert 'Restore 0' not in page.evaluate("window.copiedAudioReport")
        del q['phase'],q['report']
        page.evaluate("delete navigator.clipboard")
        states=page.evaluate('''()=>{
            const paint=(step,phase)=>paintQuad({...statusInfo,Quad:2,DiscordPhase:phase,AutoCycle:{step,savedDotaInput:'explicit'}})
            paint('running',16)
            const running=$('#autoCycle').textContent, hidden=$('#discordPhase').hidden
            paint('no_restart',15)
            const failed=$('#autoCycle').textContent, visible=$('#copyRestart').hidden&&!!$('#explicitGuide').offsetWidth
            paint('no_restart',18)
            if(!$('#autoCycle').hidden||$('#discordPhase').hidden)throw Error('Stale mixer failure')
            paint('ready',15)
            if(!$('#autoCycle').hidden)throw Error('Stale success')
            paintQuad({...statusInfo,Quad:2,DiscordPhase:15,AutoCycle:null,CycleWait:{method:'dota',reason:'focus'}})
            if(!$('#restartGuide').hidden||!$('#autoCycle').textContent.includes('Dota'))throw Error('Pending game switch')
            paintQuad({...statusInfo,Quad:2,DiscordPhase:15,AutoCycle:{step:'dota_conflict',method:'dota'}})
            if(!$('#autoCycle').textContent.includes('Insert'))throw Error('Missing conflict')
            paint('restore_pending',15)
            const blocked=$('#restartGuide').hidden&&$('#discordPhase').hidden
            paintQuad({...statusInfo,Quad:2,DiscordPhase:15,AutoCycle:{step:'no_restart',attempt:1,restored:true}})
            const retry=$('#autoCycle').textContent
            paintQuad({...statusInfo,Quad:0,AutoCycle:{step:'running',recovery:true}})
            const restore=!$('#autoCycle').hidden&&$('#autoCycle').textContent
            paintQuad(statusInfo)
            return {running,failed,hidden,visible,blocked,retry,restore}
        }''')
        assert ('30 секунд' if lang=='ru' else '30 seconds') in states['retry'],states
        assert ('Возвращаем' if lang=='ru' else 'Restoring') in states['restore'],states
        assert states['hidden'] and states['visible'] and states['blocked'],states
        assert ('Автоматически' if lang=='ru' else 'automatically') in states['running'],states
        assert ('конкретный микрофон' if lang=='ru' else 'specific microphone') in states['failed'],states
        if lang=='ru':
            expect(page.locator('#activeInput')).to_have_text('Microphone USB')
            page.locator('#Headphones').select_option(output)
            click('autoMic')
            click('hearClips')
            expect(page.locator('#Headphones')).to_be_disabled()
            old=page.locator('#apply').element_handle()
            click('apply')
            old.wait_for_element_state('hidden')
            page.wait_for_selector('#autoMic')
            assert page.evaluate('lib.Options.MuteHeadphones && lib.Options.ManualSession')
            expect(page.locator('#hearClips')).not_to_be_checked()
            expect(page.locator('#activeInput')).to_have_text('Microphone USB')
            expect(page.locator('#Headphones')).to_have_value(output)
            click('autoMic')
            click('hearClips')
            old=page.locator('#apply').element_handle()
            click('apply')
            old.wait_for_element_state('hidden')
            page.wait_for_selector('#autoMic')
            assert page.evaluate('!lib.Options.MuteHeadphones && !lib.Options.ManualSession')
        if lang=='ru':
            assert q['checks']==0
        expect(page.locator('#quadAction')).to_have_attribute('data-action','stop')
        expect(page.locator('#activeInput')).to_have_text('Microphone USB')
        shot(lang+'-connected')
        usb.update(phase='',passed=False)
        click('usbCheck')
        expect(page.locator('#usbStep')).to_have_attribute('data-step','intro')
        click('usbStart')
        for phase in ('before','unplug','plug','warming','after','repeat','done'):
            usb.update(phase=phase,passed=phase=='done')
            expect(page.locator('#usbStep')).to_have_attribute('data-step',phase)
            if phase in ('unplug','done'):shot(lang+'-usb-'+phase)
        expect(page.locator('#usbReport')).to_have_value('A3.4 local test')
        expect(page.locator('#usbCopy')).to_be_visible()
        click('usbStart')
        expect(page.locator('#usbCancel')).to_be_visible()
        click('usbCancel')
        expect(page.locator('#usbTitle')).to_have_text('Проверка не завершена' if lang=='ru' else 'Test incomplete')
        click('x')
        for state, ru, en in [(6,'Ждём микрофон','Waiting for microphone'),(7,'Восстановление','Recovery'),(2,'Подключён','Connected')]:
            q['state']=state
            expect(page.locator('#quadBadge')).to_have_text(ru if lang=='ru' else en)
            expect(page.locator('#quadAction')).to_be_enabled()
            assert not page.locator('#playGame').evaluate('e=>e.hidden')
            if state==2:expect(page.locator('#checkMic')).to_be_enabled()
            else:expect(page.locator('#checkMic')).to_be_disabled()
            if state==7:
                expect(page.locator('#quadInfo')).to_contain_text('5 секунд' if lang=='ru' else '5 seconds')
        click('quadAction')
        expect(page.locator('#quadAction')).to_have_attribute('data-action','start')
        page.locator('.legacyRoute summary').click()
        page.wait_for_selector('#Direct')
        click('checkMic')
        expect(page.locator('#micCheckResult')).to_contain_text('обрабатывает' if lang=='ru' else 'confirmed')
        expect(page.locator('#quadAction')).to_have_attribute('data-action','start')
        click('quadAction')
        expect(page.locator('#quadAction')).to_have_attribute('data-action','stop')
        expect(page.locator('#directState')).to_contain_text('QuadCast S')
        assert page.locator('#Direct').is_disabled()
        assert not re.search('кабел|CABLE',page.locator('#page').inner_text(),re.I)
        shot(lang+'-audio')
        click('panel1')
        page.locator('#Volume').fill('39')
        click('home')
        click('decline')
        assert page.locator('#Volume').input_value()=='39'
        click('home')
        click('accept')
        page.wait_for_selector('#wheel')
        menu('tabsettings')
        click('stockPanel')
        pepper = page.locator('#Pepper')
        expect(pepper).not_to_be_checked()
        expect(pepper.locator('..')).to_contain_text('Добавить перца' if lang=='ru' else 'Spice it up')
        pepper.check()
        with page.expect_response(lambda r:r.url.endswith('/stock-options')) as saved:
            click('apply')
        assert saved.value.ok
        expect(pepper).to_be_checked()
        click('home')
        expect(page.locator('#packList option')).to_have_count(5)
        assert page.locator('#packList option').all_text_contents()[3:]==['Чёрный Мастер','Белый Мастер']
        with page.expect_response(lambda r:r.url.endswith('/adjust')) as activated:
            page.locator('#packList').select_option('4')
        assert activated.value.ok
        expect(page.locator('#packList')).to_have_value('4')
        page.reload()
        page.wait_for_selector('#wheel')
        expect(page.locator('#packList')).to_have_value('4')
        menu('tabsettings')
        click('stockPanel')
        expect(pepper).to_be_checked()
        pepper.uncheck()
        with page.expect_response(lambda r:r.url.endswith('/stock-options')) as saved:
            click('apply')
        assert saved.value.ok
        expect(page.locator('#toast')).to_contain_text('Саппорт')
        click('home')
        expect(page.locator('#packList option')).to_have_count(3)
        expect(page.locator('#packList')).to_have_value('0')
        menu('gameActions')
        page.wait_for_selector('#TextMode')
        assert page.locator('#TextMode').input_value()=='send' and page.is_checked('#AutoPTT')
        click('home')
        menu('tabhelp')
        click('home')
        with page.expect_navigation():
            menu('language')
    page.wait_for_selector('#wheel')
    assert page.locator('.brand img').evaluate('el => el.complete && el.naturalWidth > 0 && el.src.endsWith("/mark.svg")')
    expect(page.locator('link[rel=icon]')).to_have_attribute('href', '/icon.svg')
    assert page.evaluate('document.documentElement.lang')=='ru'
    assert page.evaluate("""async ()=>{
      const data=await api('state')
      const item=data.Packs[data.Active].Wheels[1].Items[0]
      if(!item.Clip || item.Sound || clipSeconds(item)<=0)return false
      const pending=listen(item)
      stopLocal()
      await pending
      return !player
    }""")
    click('r1')
    click('edit')
    page.evaluate('''()=>{
      const play=HTMLMediaElement.prototype.play
      HTMLMediaElement.prototype.play=function(){
        HTMLMediaElement.prototype.play=play
        const result=play.call(this)
        window.clipReady=result.then(()=>this.src.startsWith('blob:') && this.readyState>=2)
        return result
      }
    }''')
    with page.expect_response(lambda r:r.url.endswith('/clip')) as wav:
        click('listen0')
    assert wav.value.ok and wav.value.body()[:4]==b'RIFF'
    for _ in range(50):
        if page.evaluate('!!window.clipReady'):break
        page.wait_for_timeout(50)
    assert page.evaluate('window.clipReady')
    page.evaluate("stopLocal()")
    click('down0')
    with page.expect_response(lambda r:r.url.endswith('/save-editor')) as saved:
        click('save')
    assert saved.value.ok
    page.wait_for_selector('#modal',state='hidden')
    assert page.evaluate("""async ()=>{
      const blob=await api('pack-file',{Revision:lib.Revision})
      const packFile=JSON.parse(await blob.text())
      const it=packFile.Pack.Wheels[1].Items[1]
      await api('validate',packFile.Pack)
      return packFile.Version===1 && !it.Clip && it.Sound.startsWith('UklGR') &&
        pack().Wheels[1].Items[1].Clip.Item===1 && !pack().Wheels[1].Items[1].Sound
    }""")
    # Shrink the surface while hidden, then redraw the same draft on resume.
    click('r1')
    click('edit')
    page.locator('#items .label').first.fill('test draft')
    assert page.evaluate('''()=>{
      const draft=document.querySelector('#draft')
      const size=draft.width
      Object.defineProperty(document,'hidden',{configurable:true,get:()=>true})
      document.dispatchEvent(new Event('visibilitychange'))
      if(draft.width!==1||document.querySelector('#wheel').width!==1)return false
      delete document.hidden
      document.dispatchEvent(new Event('visibilitychange'))
      return draft.width===size && size>=640 && draft.width===draft.height &&
             draft.getContext('2d').getImageData(size/2,size/2,1,1).data[3]>0
    }''')
    assert page.locator('#items .label').first.input_value()=='test draft'
    page.evaluate('()=>{changed=false;closeModal()}')
    page.wait_for_selector('#modal',state='hidden')
    # Reproduce startup while the native window still covers the browser.
    page.add_init_script("""{Object.defineProperty(document,'hidden',{get:()=>true})}""")
    page.reload()
    page.wait_for_selector('#wheel')
    assert page.evaluate('window.mwSignals')==['mw-ui-ready']
    assert not errors,errors
    print('PASS: RU/EN roundtrip, pepper toggle, restart, 96 layouts, language menu, five wheels, seam/release, native prompt guard, modal focus/Escape, routing, auto defaults, pack integrity, clip playback, reorder, export')

with tempfile.TemporaryDirectory() as home, sync_playwright() as p:
    env={**os.environ,'GD_TEST_DIR':home,'HOME':home,'XDG_CONFIG_HOME':home,'XDG_STATE_HOME':home,'XDG_DATA_HOME':home}
    # A morphvoice helper next to a Linux binary selects PipeWire on first run.
    # Copy the app alone for the local-output Windows fixture.
    binary=shutil.copy2(args.binary,pathlib.Path(home)/"morphwheels")
    app=subprocess.Popen([str(binary),'-web-only'],env=env,stdout=subprocess.PIPE,text=True)
    try:
        url=app.stdout.readline().strip()
        assert url.startswith('http://127.0.0.1:') and '/#' in url
        browser=p.chromium.launch(executable_path=args.chromium,args=['--disable-dev-shm-usage','--disable-gpu'])
        page=browser.new_page(viewport=dict(width=1150,height=764))
        try:check(page,url)
        except Exception:
            print(page.locator('body').inner_text()[:350])
            raise
        finally:browser.close()
    finally:
        app.terminate()
        app.wait(timeout=10)
