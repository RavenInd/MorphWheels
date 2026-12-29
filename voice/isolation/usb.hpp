// SPDX-License-Identifier: MIT
#pragma once
#include "run.hpp"
namespace iso {
enum class UsbStage { Initial,Unplug,Checking,Reconnect,Dry,Waiting,Analyse,Repeat,Done };
struct UsbReport{
 wstring device=L"не проверен",transport=L"не проверен",sound=L"не проверен",graph=L"не проверен";
 wstring residual=L"не проверен",a=L"—",b=L"—",isolation=L"—";
 bool signal=false,safeToProbe=false;
 wstring text()const{
  return L"Вход Windows · "+device+L"\r\nПоток WASAPI · "+transport+L"\r\nСигнал без метки · "+sound+
   L"\r\nОбработка APO · "+graph+L"\r\nОстаток старой метки · "+residual+
   L"\r\nНовая метка · A "+a+L" · B "+b+L"\r\nИзоляция после USB · "+isolation+L"\r\n\r\n";
 }
 wstring heading(Verdict v)const{
  if(v==Verdict::Clear)return L"USB · восстановление проверено";
  if(v==Verdict::Uncertain&&safeToProbe&&!signal&&a==L"ОК"&&b==L"ОК")
   return L"USB · метка прошла, вход не подтверждён";
  return wstring(L"USB · ")+summary(v);
 }
};
inline void appendVolume(SessionWatch& watch,wstring& log){
 BOOL muted=FALSE;float level=0;
 check(watch.volume->GetMute(&muted),L"Mute Windows");
 check(watch.volume->GetMasterVolumeLevelScalar(&level),L"Уровень входа Windows");
 log+=wstring(L"Windows · mute ")+(muted?L"вкл.":L"выкл.")+L" · уровень "+number(std::lround(level*100))+L"%\r\n";
 expect(!muted&&level>0.0001f,L"Вход отключён в Windows или громкость равна нулю. Метка не отправлена.");
}
// Check the same configured endpoint throughout. Never select a Windows
// default or use a friendly name to substitute a different microphone.
inline bool present(const Device& d){
 auto en=enumerator();
 ComPtr<IMMDevice> endpoint;
 auto hr=en->GetDevice(d.id.c_str(),endpoint.GetAddressOf());
 if(hr==HRESULT_FROM_WIN32(ERROR_NOT_FOUND))return false;
 check(hr,L"Поиск USB-входа");
 DWORD state=0;
 check(endpoint->GetState(&state),L"Состояние USB-входа");
 return state==DEVICE_STATE_ACTIVE;
}
inline void waitState(Trial& trial,bool online,int seconds){
 auto until=now()+seconds*1000*ms;
 int stable=0;
 while(now()<until){
  trial.active();
  if(present(trial.d)==online){
   if(++stable>=(online?8:3))return;
  }else stable=0;
  Sleep(100);
 }
 throw Problem{online?L"За 60 секунд прежний вход не вернулся. Подключи микрофон в тот же порт и проверь профиль.":
                       L"Windows не подтвердила отключение. Дождись подсказки перед повторным подключением."};
}
// Drain WASAPI without retaining any voice. Losing a stream alone is not
// proof of USB removal. The original endpoint must subsequently disappear.
template<class Notify> void interrupt(Trial& trial,Notify notify){
 auto en=enumerator();wstring log;
 const auto& d=trial.d;
 SessionWatch watch(d);
 guard(watch.input.Get(),false);
 Stream stream(en.Get(),d,log);
 ComPtr<IAudioCaptureClient> reader;
 check(stream.client->GetService(IID_PPV_ARGS(reader.GetAddressOf())),L"Поток USB");
 stream.start();
 mw::StreamLink slot(endpoint(d));trial::Link* link=nullptr;
 for(int i=0;i<70&&!link;++i){trial.active();Sleep(15);link=slot.current();}
 expect(link&&!link->ring.epoch.load(),L"Нет свободной очереди эффекта.");
 auto box=std::make_unique<mw::Box>();
 auto clip=marker(false,10000);
 Ticks prompted=0;
 HRESULT audio=S_OK;
 auto live=[&]{
  if(trial.cancelled.load()||FAILED(audio))return false;
  if(box->started.load()&&!prompted){prompted=now();notify(UsbStage::Unplug);}
  for(int i=0;i<16;++i){
   UINT32 n=0;BYTE* buf=nullptr;DWORD flags=0;
   audio=reader->GetNextPacketSize(&n);
   if(FAILED(audio)||!n)break;
   audio=reader->GetBuffer(&buf,&n,&flags,nullptr,nullptr);
   if(FAILED(audio)||audio==AUDCLNT_S_BUFFER_EMPTY)break;
   audio=reader->ReleaseBuffer(n);
   if(FAILED(audio))break;
  }
  return SUCCEEDED(audio);
 };
 unsigned result=10;
 try{result=mw::guardedTransfer(*box,d,*link,1,clip,GetCurrentProcessId(),live,foregroundPid);}
 catch(const Problem& e){trial.log+=L"При прерывании · "+e.message+L"\r\n";}
 const auto stopped=now();
 notify(UsbStage::Checking);
 trial.active();
 auto epoch=link->ring.epoch.load();
 trial.log+=L"Отключение · ответ "+number(result)+L" · WASAPI "+route::code(audio)+
  L" · очередь после остановки "+number(epoch)+L" · прошло от подсказки "+
  (prompted?interval(stopped-prompted):wstring(L"—"))+L" мс\r\n";
 expect(prompted&&box->started.load(),L"Метка не стартовала. Проверь доступ к микрофону.");
 expect(result!=0,L"Метка закончилась до отключения USB. Повтори этот шаг.");
 expect((result==8||result==10||(result==9&&FAILED(audio)))&&!epoch,L"Не удалось подтвердить остановку передачи.");
}
// Monitor one continuous observer from the first available sample. Nothing
// is sent to the endpoint here. Only packet counters are read while live.
template<class Notify> Verdict listenAfterUsb(Trial& trial,Notify notify,UsbReport& report){
 trial.active();
 notify(UsbStage::Dry);
 SessionWatch watch(trial.d);
 guard(watch.input.Get(),false);
 const auto id=endpoint(trial.d);
 report.transport=L"не удалось открыть поток";
 report.sound=L"не проверен";
 appendVolume(watch,trial.log);
 Receiver b(id,true,false,false,true);
 b.waitFor(b.c->ready);trial.active();b.start();b.waitFor(b.c->opened);
 const auto start=now(),deadline=start+usbListenMs*ms;
 mw::StreamLink slot(id);
 unsigned generation=0,previousBlocks=0,checks=0,seconds=0;
 bool moving=false,sole=false,idle=false;
 report.transport=L"поток открыт, пакеты не подтверждены";
 trial.log+=L"Поиск остатка в B до новой передачи · один поток, до 15 с\r\n";
 for(;;){
  trial.active();
  b.verify();
  const auto tick=now();
  if(tick>=deadline&&checks)break;
  const auto remaining=(deadline-tick+ms-1)/ms;
  Sleep(unsigned(std::clamp<Ticks>(remaining,1,100)));
  const auto elapsed=(now()-start)/ms;
  if(elapsed<usbInitialMs)continue;
  ++checks;
  const auto packets=b.c->livePackets.load(),sound=b.c->soundPackets.load();
  sole=owners(watch.input.Get(),0,b.pid);
  auto link=slot.current();
  idle=link&&link->instances.load()==1&&!link->ring.epoch.load()&&!link->fail.load();
  if(idle){
   const auto locks=link->locks.load(),blocks=link->blocks.load();
   moving=generation&&locks==generation&&blocks!=previousBlocks;
   generation=locks;previousBlocks=blocks;
  }else{generation=0;moving=false;}
  if(checks==1||elapsed/1000>seconds){
   seconds=unsigned(elapsed/1000);
   trial.log+=L"  +"+number(elapsed)+L" мс · пакетов "+number(packets)+L", со звуком "+number(sound)+
    L" · единственный B "+number(sole)+L" · очередь свободна "+number(idle)+L" · идут блоки APO "+number(moving)+L"\r\n";
   if(seconds&&seconds<15)notify(UsbStage::Waiting,15-seconds);
  }
  if(!sole||(link&&!idle))break;
  if(idle&&moving&&packets>=10&&sound>=minSoundPackets)break;
 }
 const auto stopped=now();
 b.c->stop=1;
 notify(UsbStage::Analyse);
 const auto r=b.result();
 const bool transport=r.ordered()&&r.last>=stopped-150*ms&&r.last<=stopped+150*ms;
 const bool late=transport&&!r.continuous();
 report.transport=transport?L"пакеты поступают без разрывов":L"нет непрерывного потока";
 if(late)report.transport=L"первый пакет задержался, затем поток непрерывный";
 report.signal=transport&&r.drySignal();
 if(report.signal)report.sound=L"ненулевой сигнал подтверждён";
 else if(!r.frames)report.sound=L"нет кадров";
 else if(!r.nonzero)report.sound=L"все отсчёты нулевые";
 else report.sound=L"недостаточно стабильных данных";
 report.graph=(idle&&moving)?L"блоки поступают":L"работа не подтверждена";
 report.residual=r.hits.seen()?L"обнаружена метка":r.hits.suspect()?L"пограничное совпадение":
    (report.signal&&sole&&idle&&moving&&!late)?L"метка не обнаружена":L"недостаточно данных";
 trial.log+=row(L"B",r);
 trial.log+=L"Проверок готовности "+number(checks)+L" · ожидание "+interval(stopped-start)+
  L" мс · ненулевых кадров за первые 600 мс "+number(r.initialNonzero)+L" · пакетов со звуком "+number(r.activePackets)+L"\r\n";
 if(r.first)trial.log+=L"Первый пакет от Start B · "+interval(r.first-r.start)+L" мс\r\n";
 if(r.nonzero&&r.rate)
  trial.log+=L"Первый ненулевой кадр через "+interval(Ticks(r.firstActiveFrame)*1000*ms/r.rate)+L" мс от первого пакета B.\r\n";
 if(late)trial.log+=L"Начальный интервал не подтверждён. Остаточный сигнал исключить нельзя.\r\n";
 if(!report.signal)trial.log+=L"Звук с микрофона не подтверждён. Возможны задержка готовности, аппаратный mute или шумоподавление.\r\n";
 if(r.hits.seen())return Verdict::Leak;
 trial.active();
 if(!sole||!idle){
  trial.log+=L"Нет единственного наблюдателя или свободной очереди. Передача отменена.\r\n";
  return Verdict::Uncertain;
 }
 // A structurally valid silent stream is useful for an independent APO
 // control. It does not prove that the physical microphone has recovered.
 report.safeToProbe=transport&&!r.hits.suspect();
 return report.signal&&moving&&!late&&report.safeToProbe?Verdict::Clear:Verdict::Uncertain;
}

template<class Notify> Verdict usb(Trial& trial,Notify notify,UsbReport& report){
 trial.active();
 notify(UsbStage::Initial);
 trial.log+=L"Проверка A до отключения\r\n";
 auto control=trial.run({Test::Primary,0,false});
 if(control!=Verdict::Clear)return control;
 Sleep(120);trial.active();
 interrupt(trial,notify);
 waitState(trial,false,4);
 report.device=L"отключён, возврат не подтверждён";
 trial.log+=L"Прежний вход исчез из активных устройств.\r\n";
 notify(UsbStage::Reconnect);
 auto then=now();
 waitState(trial,true,60);
 wstring extra;
 auto current=resolve(extra);
 expect(!_wcsicmp(current.id.c_str(),trial.d.id.c_str()),L"Выбран другой микрофон. Проверка прервана.");
 report.device=L"тот же вход активен";
 trial.log+=L"Тот же вход вернулся через "+interval(now()-then)+L" мс от запроса подключения (включая действия пользователя).\r\n";
 auto dry=listenAfterUsb(trial,notify,report);
 if(dry==Verdict::Leak||!report.safeToProbe)return dry;
 trial.active();
 notify(UsbStage::Repeat);
 trial.log+=L"Контроль после подключения · звук с микрофона и тестовая метка оцениваются отдельно.\r\n";
 for(Plan p:{Plan{Test::Recovery,0,false},Plan{Test::Observer,0,false},Plan{Test::Overlap,430,false}}){
  trial.log+=wstring(name(p.kind))+L"\r\n";
  Sleep(120);trial.active();
  const auto v=trial.run(p);
  if(p.kind==Test::Recovery)report.a=summary(v);
  if(p.kind==Test::Observer)report.b=summary(v);
  if(p.kind==Test::Overlap)report.isolation=summary(v);
  if(v!=Verdict::Clear)return v;
 }
 return dry;
}
}
