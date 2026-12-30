// SPDX-License-Identifier: MIT
#pragma once
#include "capture.hpp"
namespace iso {
constexpr wchar_t title[]=L"MorphWheels · Изоляция микрофона";
constexpr wchar_t build[]=L"MorphWheels Isolation 0.22.0 · A3.3 · Windows x64";
constexpr wchar_t expected[]=L"fc0e9b37642793f09a479665fce41529da27d3f56d082f83cce96245be3510f5";
const wchar_t* name(Test kind){
 switch(kind){
 case Test::Primary:return L"Контроль A";
 case Test::Observer:return L"Контроль B";
 case Test::Before:return L"B до начала";
 case Test::Overlap:return L"B во время";
 case Test::After:return L"B после конца";
 case Test::Pulses:return L"Контроль B · 1–5 мс";
 case Test::Recovery:return L"Повтор A";
 }
 return L"";
}
const wchar_t* summary(Verdict v){
 switch(v){
 case Verdict::Clear:return L"ОК";
 case Verdict::Uncertain:return L"НЕПОЛНО";
 case Verdict::Blocked:return L"СБОЙ ОСТАНОВКИ";
 case Verdict::Leak:return L"СИГНАЛ В B";
 }
 return L"";
}
wstring number(Ticks v){return to_wstring(v);}
wstring interval(Ticks ticks){
 auto n=std::abs(ticks)/1000;
 return (ticks<0?L"-":L"")+number(n/10)+L"."+number(n%10);
}
wstring profileText(const wchar_t* key){
 wchar_t value[256]{};DWORD bytes=sizeof(value);
 if(RegGetValueW(HKEY_LOCAL_MACHINE,trial::journal,key,RRF_RT_REG_SZ|RRF_SUBKEY_WOW6464KEY,nullptr,value,&bytes))return {};
 return value;
}
DWORD profileValue(const wchar_t* key){
 DWORD v=0,bytes=sizeof(v);
 if(RegGetValueW(HKEY_LOCAL_MACHINE,trial::journal,key,RRF_RT_REG_DWORD|RRF_SUBKEY_WOW6464KEY,nullptr,&v,&bytes))return 0;
 return v;
}
Device resolve(wstring& log){
 expect(profileText(L"Owner")==trial::classId&&profileValue(L"Installed")==1,
        L"Не найден установленный эффект. Нужна версия 0.22.0 с настроенным микрофоном.");
 Handle token;
 if(!OpenProcessToken(GetCurrentProcess(),TOKEN_QUERY,&token.h))error(L"Проверка учётной записи");
 DWORD n=0;
 GetTokenInformation(token.h,TokenUser,nullptr,0,&n);
 expect(n&&n<65536,L"Не удалось проверить профиль.");
 vector<BYTE> info(n);LPWSTR sid=nullptr;
 expect(GetTokenInformation(token.h,TokenUser,info.data(),n,&n)&&
        ConvertSidToStringSidW(reinterpret_cast<TOKEN_USER*>(info.data())->User.Sid,&sid),L"Не удалось проверить пользователя.");
 bool own=profileText(L"Account")==sid;LocalFree(sid);
 expect(own,L"Эффект настроен для другой учётной записи.");
 const auto digest=profileText(L"ImageSHA256");
 const bool match=digest==expected;
 log+=wstring(L"Профиль SFX 0.22.0 D12 · ")+(match?L"совпадает":L"другая версия")+L"\r\n";
 expect(match&&profileValue(L"EffectABI")==trial::abi,L"Сначала установи эффект из тестовой сборки 0.22.0 D12.");
 auto d=chosenInput(profileText(L"Endpoint"));
 log+=L"Вход · "+d.name.substr(0,144)+L"\r\n";
 return d;
}
// Validate the two real process IDs separately from the production gate.
// An arbitrary third recorder cannot count as the expected observer.
bool owners(IMMDevice* input,DWORD a,DWORD b){
 ComPtr<IAudioSessionManager2> mgr;ComPtr<IAudioSessionEnumerator> list;
 check(input->Activate(__uuidof(IAudioSessionManager2),CLSCTX_ALL,nullptr,(void**)mgr.GetAddressOf()),L"Сеансы");
 check(mgr->GetSessionEnumerator(&list),L"Список сеансов");
 int n=0;check(list->GetCount(&n),L"Число сеансов");
 for(int i=0;i<n;++i){
  ComPtr<IAudioSessionControl> session;ComPtr<IAudioSessionControl2> info;
  check(list->GetSession(i,&session),L"Сеанс");
  AudioSessionState state;check(session->GetState(&state),L"Активность");
  if(state!=AudioSessionStateActive)continue;
  DWORD pid=0;
  if(FAILED(session.As(&info))||info->GetProcessId(&pid)!=S_OK||!pid)return false;
  if(pid==a)a=0;
  else if(pid==b)b=0;
  else return false;
 }
 return !a&&!b;
}
wstring row(const wchar_t* tag,const Stats& r){
 wstring line=wstring(L"  ")+tag+(r.comm?L" связь ":L" обычный ")+number(r.rate)+L" Гц × "+number(r.channels)+
  L" · кадров "+number(r.frames)+L", ненулевых "+number(r.nonzero)+L" · пакетов "+number(r.packets)+L", тихих "+number(r.silent)+
  L", разрывов "+number(r.lost)+L", ошибок времени "+number(r.badTime)+
  L" · пик "+number(r.hits.peak)+L"/1000 · окна "+number(r.hits.covered)+L" мс";
 if(r.hits.covered)line+=L" ["+number(r.hits.first)+L"…"+number(r.hits.end)+L"]";
 if(r.hits.briefAt>=0)line+=L" · 1 мс "+number(r.hits.brief)+L"/1000 на "+interval(Ticks(r.hits.briefAt)*ms/24)+L" мс";
 if(r.continuous()&&!r.nonzero)return line+L" · цифровая тишина\r\n";
 return line+(r.valid()?L"\r\n":L" · недостаточно данных\r\n");
}
struct Trend{
 unsigned completed=0,passed=0,comm=0;
 int peak=0,brief=0;
 Ticks maxReturn=0;
 void add(const Plan& step,const Stats& b,Verdict result,Ticks latency){
  ++completed;passed+=result==Verdict::Clear;comm+=step.comm;
  peak=std::max(peak,b.hits.peak);brief=std::max(brief,b.hits.brief);
  if(completed==1||latency>maxReturn)maxReturn=latency;
 }
};
struct Trial{
 const Device& d;
 const std::atomic_bool& cancelled;
 wstring& log;
 Trend trend{};
 void active(){
  expect(!cancelled.load(),L"Проверка остановлена пользователем.");
  expect(foregroundPid()==GetCurrentProcessId(),L"Окно потеряло фокус. Повтори тест без переключения окон.");
 }
 Verdict run(const Plan& spec){
  const bool pulses=spec.kind==Test::Pulses;
  const bool primary=spec.kind!=Test::Observer&&!pulses;
  const bool peer=spec.kind!=Test::Primary&&spec.kind!=Test::Recovery;
  const bool early=spec.kind==Test::Before||!primary;
  const bool overlap=spec.kind==Test::Overlap;
  auto id=endpoint(d);
  SessionWatch watch(d);
  active();guard(watch.input.Get(),false);
  std::unique_ptr<Receiver> a,b;
  if(peer){b=std::make_unique<Receiver>(id,true,spec.comm,pulses);b->waitFor(b->c->ready);}
  if(primary){
   a=std::make_unique<Receiver>(id,false,false);
   a->waitFor(a->c->ready);a->start();a->waitFor(a->c->opened);
  }
  if(early){b->start();b->waitFor(b->c->opened);}
  const auto apid=a?a->pid:0,bpid=b?b->pid:0;
  Sleep(125);active();
  expect(owners(watch.input.Get(),apid,early?bpid:0),L"Сеансы не совпали. Закрой остальные приложения записи.");
  mw::StreamLink slot(id);
  trial::Link* link=nullptr;
  for(int n=0;n<70&&!link;++n){link=slot.current();if(!link)Sleep(15);}
  expect(link,L"Нет связи с APO. Проверь улучшения звука, версию эффекта и выбранный вход.");
  expect(!link->ring.epoch.load(),L"Передача уже активна. Закрой MorphWheels через трей.");
  const auto rate=link->ring.rate.load(),locks=link->locks.load(),initial=link->instances.load();
  const auto target=primary?apid:bpid;
  // During B's standalone control it is the sole authorised receiver.
  // In all overlap tests the foreground owner and target are A itself.
  auto focused=[&]()->unsigned{return foregroundPid()==GetCurrentProcessId()?target:0u;};
  auto box=std::make_unique<mw::Box>();
  auto code=marker(pulses);
  unsigned sentAt=0;
  Ticks trigger=0;
  auto valid=[&]{
   if(cancelled.load()||(a&&a->c->failed.load())||(b&&b->c->failed.load()))return false;
   if(overlap&&!trigger&&box->started.load()&&rate&&link->locks.load()==locks){
    unsigned n=link->ring.consumed.load();
    if(n>=rate*spec.trigger/1000){
     sentAt=unsigned(uint64_t(n)*1000/rate);trigger=now();b->start();
    }
   }
   return true;
  };
  Observation v;
  active();
  v.result=mw::guardedTransfer(*box,d,*link,1,code,target,valid,focused);
  const auto stopped=now();
  v.started=box->started.load()==1;
  const auto locksAfter=link->locks.load();
  if(spec.kind==Test::After){trigger=now();b->start();}
  const bool executed=!overlap||trigger;
  if(b&&executed)b->waitFor(b->c->opened);
  Sleep(240);
  bool ids=owners(watch.input.Get(),apid,executed?bpid:0);
  auto finalInstances=link->instances.load();
  if(a)a->c->stop=1;
  if(b)b->c->stop=1;
  Stats ra,rb;
  if(b&&executed){rb=b->result();v.b=rb.hits;}
  if(a){
   try{ra=a->result();v.a=ra.hits;}
   catch(const Problem& e){
    if(!v.b.seen())throw;
    log+=L"  A · "+e.message+L"\r\n";
   }
  }
  v.fired=trigger&&rb.request<=stopped&&sentAt<duration;
  // An observer that started after the clip ended cannot prove a missed
  // stop. If creation itself invalidated the graph, report that separately.
  if(overlap&&v.result==0&&rb.start>=stopped)v.fired=false;
  v.reliable=ids&&executed&&(!a||(ra.valid()&&ra.last>=stopped+60*ms))&&
      (!b||(rb.valid()&&(spec.comm==rb.comm)&&rb.last>=stopped+60*ms))&&
      (!early||rb.start<stopped)&&(!overlap||(rb.start<=stopped+80*ms&&rb.first<=rb.start+18*ms));
  // Result 8 can also mean a timeout. Do not credit it as a stop
  // without a graph change while the sender was active.
  if(overlap&&v.result==8&&locksAfter==locks)v.reliable=false;
  auto verdict=assess(spec.kind,v);
  if(spec.random){
   trend.add(spec,rb,verdict,rb.start?stopped-rb.start:0);
   if(verdict==Verdict::Clear){
    log+=L" · "+number(sentAt)+L" · "+number(v.result)+L" · "+number(rb.hits.peak)+L"/"+number(rb.hits.brief)+
         L" · "+interval(stopped-rb.start)+L" · "+number(ra.hits.covered)+L" · "+number(rb.frames)+L"\r\n";
    return verdict;
   }
   log+=L"\r\n";
  }
  if(pulses){
   log+=L"  Короткие метки B, баллы из 1000";
   for(int j=0;j<5;++j)log+=L" · "+number(j+1)+L" мс = "+number(rb.hits.pulse[j]);
   log+=L" · паузы "+number(rb.hits.gap)+L"\r\n";
  }
  log+=L"  "+wstring(summary(verdict))+L" · ответ "+number(v.result)+L" · старт "+number(v.started)+
       L" · APO "+number(rate)+L" Гц · экземпляров "+number(initial)+L"→"+number(finalInstances)+
       L" · смен графа "+number(locksAfter-locks)+L" · блоков "+number(box->blocks.load())+
       L" · владельцы "+(ids?L"ОК":L"не совпали")+L"\r\n";
  if(a)log+=row(L"A",ra);
  if(b&&executed){
   log+=row(L"B",rb);
   log+=L"  B · открытие "+interval(rb.start-rb.request)+L" мс · первый пакет от Start "+interval(rb.first-rb.start)+L" мс";
   if(overlap)log+=L" · вызов на "+number(sentAt)+L" мс · возврат передачи от Start "+interval(stopped-rb.start)+L" мс";
   if(a&&ra.hits.covered)
    log+=L" · конец окон A от Start B "+interval(ra.first+ra.hits.end*ms-rb.start)+L" мс";
   log+=L"\r\n";
  }
  if((a&&!ra.nonzero)||(b&&executed&&!rb.nonzero))
   log+=L"  Нет ненулевых кадров. Проверь аппаратный mute и шумоподавление.\r\n";
  if(b&&executed&&spec.comm!=rb.comm)log+=L"  Режим B отличается от запрошенного.\r\n";
  if(overlap&&v.result==8&&locksAfter==locks)log+=L"  Не подтверждена смена графа при остановке.\r\n";
  if(overlap&&trigger&&!v.fired)log+=L"  Поздний старт B. Перекрытие не подтверждено.\r\n";
  if(overlap&&!trigger)log+=L"  Второй процесс не успел начать запись.\r\n";
  return verdict;
 }
};
}
