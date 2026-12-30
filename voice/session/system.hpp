// SPDX-License-Identifier: MIT
#pragma once
#include "windows_audio.hpp"
#include "input_wait.hpp"
#include <cwctype>
#include <cfgmgr32.h>
#include <audiopolicy.h>
#include <shellapi.h>
#include <shlobj.h>
#include <shlwapi.h>
#include <sddl.h>
#include <winevt.h>
#include <mmsystem.h>
#include "link.hpp"
#include "stages.hpp"
#include "signal.hpp"
#include "morphaudio/producer.hpp"
using namespace route;
using std::to_wstring;
namespace setup {
[[noreturn]] inline void error(const wstring& msg,DWORD e=GetLastError()){
 throw Problem{msg+L" · "+code(HRESULT_FROM_WIN32(e))};
}
void expect(bool v,const wstring& s){if(!v)throw Problem{s};}
bool admin(){return IsUserAnAdmin()!=FALSE;}
struct Handle{
 HANDLE h=nullptr;Handle()=default;Handle(const Handle&)=delete;
 ~Handle(){if(h&&h!=INVALID_HANDLE_VALUE)CloseHandle(h);}
};
wstring endpoint(const Device& d){
 auto pos=d.id.rfind(L'{');
 expect(d.capture&&d.live()&&d.id.find(L"{0.0.1.")==0&&pos!=wstring::npos&&
 trial::guidString(d.id.c_str()+pos),L"Windows не подтвердила идентификатор входа.");
 return d.id.substr(pos);
}
// Only an active capture endpoint selected by its exact ID is eligible.
Device chosenInput(const wstring& guid){
 expect(trial::guidString(guid.c_str()),L"Неверный идентификатор входа.");
 const auto exact=L"{0.0.1.00000000}."+guid;
 Device found{};
 for(const auto& m:scan()){
  if(!m.capture||!m.live()||_wcsicmp(m.id.c_str(),exact.c_str()))continue;
  expect(found.id.empty(),L"Идентификатор входа неоднозначен.");
  found=m;
 }
 expect(!found.id.empty(),L"Сохранённый микрофон недоступен. Выбери вход в разделе «Звук».");
 return found;
}
void guard(IMMDevice* device,bool started,CaptureUsers* result=nullptr){
 ComPtr<IAudioSessionManager2> mgr;ComPtr<IAudioSessionEnumerator> all;
 check(device->Activate(__uuidof(IAudioSessionManager2),CLSCTX_ALL,nullptr,(void**)mgr.GetAddressOf()),L"Сеансы записи");
 check(mgr->GetSessionEnumerator(&all),L"Список сеансов");
 CaptureUsers users;int n=0;check(all->GetCount(&n),L"Число сеансов");
 for(int i=0;i<n;++i){
  ComPtr<IAudioSessionControl> ctl;ComPtr<IAudioSessionControl2> ctl2;AudioSessionState s;DWORD pid=0;
  check(all->GetSession(i,&ctl),L"Сеанс записи");check(ctl->GetState(&s),L"Проверка активности");
  if(s!=AudioSessionStateActive)continue;
  if(FAILED(ctl.As(&ctl2))||ctl2->GetProcessId(&pid)!=S_OK)pid=0;
  users.add(pid,GetCurrentProcessId(),started);
 }
 if(result)*result=users;
 if(!users.ids.empty())throw Problem{L"Микрофон занят другим приложением.",AUDCLNT_E_DEVICE_IN_USE};
 if(started&&!users.probe)throw Problem{L"Windows не подтвердила сеанс теста. Подмешивание остановлено."};
}
bool returns(const Device& d){
 auto until=GetTickCount64()+6500;
 do{
  try{
   auto list=scan();
   for(auto& m:list)if(!_wcsicmp(m.id.c_str(),d.id.c_str())&&m.live()&&m.capture)return true;
  }catch(...){}
  Sleep(230);
 }while(GetTickCount64()<until);
 return false;
}
void before(const Device& d,wstring& log){
 log+=L"Открытие входа до регистрации SFX.\r\n";
 auto e=enumerator();ComPtr<IMMDevice> dev;check(e->GetDevice(d.id.c_str(),&dev),L"Доступ к микрофону");
 guard(dev.Get(),false);
 Stream test(e.Get(),d,log);test.start();Sleep(180);guard(test.endpoint.Get(),true);
}
#include "probe.hpp"
#include "services.hpp"
}
