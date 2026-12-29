// SPDX-License-Identifier: MIT
#pragma once
#include "run.hpp"
namespace iso {
enum class UsbStage { Initial,Unplug,Checking,Reconnect,Dry,Repeat };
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
template<class Notify> Verdict usb(Trial& trial,Notify notify){
 trial.active();
 notify(UsbStage::Initial);
 trial.log+=L"Проверка A до отключения\r\n";
 auto control=trial.run({Test::Primary,0,false});
 if(control!=Verdict::Clear)return control;
 Sleep(120);trial.active();
 interrupt(trial,notify);
 waitState(trial,false,4);
 trial.log+=L"Прежний вход исчез из активных устройств.\r\n";
 notify(UsbStage::Reconnect);
 auto then=now();
 waitState(trial,true,60);
 auto id=endpoint(trial.d);
 wstring extra;
 auto current=resolve(extra);
 expect(!_wcsicmp(current.id.c_str(),trial.d.id.c_str()),L"Выбран другой микрофон. Проверка прервана.");
 trial.log+=L"Тот же вход вернулся через "+interval(now()-then)+L" мс от запроса подключения.\r\n";
 notify(UsbStage::Dry);
 {
  trial.active();
  SessionWatch watch(trial.d);
  guard(watch.input.Get(),false);
  Receiver b(id,true,false);
  b.waitFor(b.c->ready);b.start();b.waitFor(b.c->opened);
  Sleep(600);
  auto sole=owners(watch.input.Get(),0,b.pid);
  mw::StreamLink slot(id);
  auto link=slot.current();
  bool idle=link&&link->instances.load()==1&&!link->ring.epoch.load()&&!link->fail.load();
  b.c->stop=1;auto r=b.result();
  trial.log+=L"Поиск остатка в B без новой передачи\r\n"+row(L"B",r);
  if(r.hits.seen())return Verdict::Leak;
  trial.log+=L"Единственный наблюдатель · "+number(sole)+L" · свободная очередь · "+number(idle)+L"\r\n";
  if(!sole||!idle||!r.valid()||r.hits.suspect())return Verdict::Uncertain;
 }
 trial.active();
 notify(UsbStage::Repeat);
 trial.log+=L"Контроль после подключения\r\n";
 for(Plan p: {Plan{Test::Recovery,0,false},Plan{Test::Observer,0,false},Plan{Test::Overlap,430,false}}){
  trial.log+=wstring(name(p.kind))+L"\r\n";
  Sleep(120);
  auto v=trial.run(p);
  if(v!=Verdict::Clear)return v;
 }
 return Verdict::Clear;
}
}
