// SPDX-License-Identifier: MIT
// Execute the actual wait worker and dialog callbacks without Windows or audio.
#include "input_wait.hpp"
#include <atomic>
#include <cassert>
#include <chrono>
#include <thread>
using namespace std;
using namespace setup;
using HANDLE=atomic<bool>*;
using HRESULT=int;using DWORD=unsigned long;using UINT=unsigned;using HWND=int;
using LONG_PTR=intptr_t;using WPARAM=intptr_t;using LPARAM=intptr_t;
#define CALLBACK
constexpr int WAIT_OBJECT_0=0,WAIT_TIMEOUT=258,FALSE=0,TRUE=1,S_OK=0;
constexpr int TDN_TIMER=4,TDM_CLICK_BUTTON=5,TDM_SET_ELEMENT_TEXT=6,IDCANCEL=2,TDE_CONTENT=0;
constexpr int TDCBF_CANCEL_BUTTON=8,TDF_CALLBACK_TIMER=16,TDF_ALLOW_DIALOG_CANCELLATION=32;
constexpr int AUDCLNT_E_DEVICE_IN_USE=-1;
struct Problem {wstring message;HRESULT status;};
void check(int hr,wstring msg){if(hr)throw Problem{msg,hr};}
void expect(bool ok,wstring msg){check(ok?0:-3,msg);}
void error(wstring msg){throw Problem{msg,-4};}
struct Handle{HANDLE h=nullptr;};
struct Device{wstring id=L"selected",name=L"HyperX";};
struct Apartment{Apartment(){}};
struct IMMDevice{};
template<class T>struct ComPtr{T dev;T* Get(){return &dev;}};
struct Enumerator{
 Enumerator* operator->(){return this;}
 int GetDevice(const wchar_t* id,ComPtr<IMMDevice>*){assert(wstring(id)==L"selected");return 0;}
};
Enumerator enumerator(){return {};}
enum Mode {Free,Occupied,Hidden,Cancel,Lost,Denied,Changed,CloseParent};
Mode mode;
atomic<bool> stopped,ended;
int probes,polls;
wstring message;
bool clicked;
int dialogs;
HANDLE CreateEventW(void*,int,int,void*){stopped=false;return &stopped;}
void SetEvent(HANDLE h){*h=true;}
DWORD WaitForSingleObject(HANDLE h,int){return h->load()?0:WAIT_TIMEOUT;}
DWORD WaitForMultipleObjects(int,HANDLE* hh,int,int delay){
 if(delay)this_thread::sleep_for(chrono::milliseconds(3));
 return *hh[0]?0:(*hh[1]?1:WAIT_TIMEOUT);
}
wstring processName(DWORD pid){return pid==3?L"Discord.exe":L"obs64.exe";}
void guard(IMMDevice*,bool,CaptureUsers* users){
 ++polls;
 if(mode==Changed && polls==3){users->add(3,99,false);throw Problem{L"new owner",-1};}
 if(mode==Lost)throw Problem{L"gone",-8};
 if(mode==CloseParent){ended=true;return;}
 if(mode==Cancel || (mode==Occupied && (polls<=2||polls==4))){
  users->add(3,99,false);users->add(4,99,false);
  throw Problem{L"busy",AUDCLNT_E_DEVICE_IN_USE};
 }
}
void before(const Device& device,wstring& log){
 assert(device.id==L"selected");
 ++probes;
 if(mode==Denied)throw Problem{L"denied",-7};
 if(mode!=Free && (probes==1||((mode==Hidden||mode==Changed)&&probes==2)))
  throw Problem{L"busy",AUDCLNT_E_DEVICE_IN_USE};
 log+=L"verified";
}
struct TASKDIALOGCONFIG {
 size_t cbSize; const wchar_t *pszWindowTitle,*pszMainInstruction,*pszContent,*pszFooter;
 int dwCommonButtons,dwFlags;
 HRESULT (*pfCallback)(HWND,UINT,WPARAM,LPARAM,LONG_PTR);
 LONG_PTR lpCallbackData;
};
void SendMessageW(HWND,UINT event,WPARAM,LPARAM content){
 if(event==TDM_CLICK_BUTTON)clicked=true;
 if(event==TDM_SET_ELEMENT_TEXT)message+=reinterpret_cast<const wchar_t*>(content);
}
int TaskDialogIndirect(TASKDIALOGCONFIG* cfg,int* result,void*,void*){
 ++dialogs;
 assert(cfg->dwCommonButtons==TDCBF_CANCEL_BUTTON);
 for(int i=0;i<2000&&!clicked;++i){
  this_thread::sleep_for(chrono::milliseconds(1));
  cfg->pfCallback(0,TDN_TIMER,0,0,cfg->lpCallbackData);
  if(mode==Cancel && !message.empty())break;
 }
 *result=IDCANCEL;
 assert(clicked||mode==Cancel);
 return S_OK;
}
#include "input_wait_windows.hpp"
int main(){
 CaptureUsers list;
 list.add(99,99,true);
 assert(list.probe&&list.ids.empty());
 for(auto pid:{99,0,0,3,3,4})list.add(pid,99,true);
 assert(list.ids.size()==4);
 assert(list.describe(processName).find(L"Неизвестное")!=wstring::npos);
 for(int i=5;i<=18;++i)list.add(i,99,false);
 assert(list.describe([](auto){return L"name\nline";}).find(L"name?line")!=wstring::npos);
 assert(list.describe(processName).find(L"Ещё")!=wstring::npos);
 for(auto test:{Free,Occupied,Hidden,Cancel,Lost,Denied,Changed,CloseParent}){
  mode=test;ended=clicked=false;probes=polls=dialogs=0;message.clear();
  wstring log;bool ok=false;int err=0;
  try{ok=mw::waitForInput(&ended,Device{},log);}catch(const Problem& p){err=p.status;}
  assert(dialogs==(mode==Free||mode==Denied?0:1));
  if(mode==Lost||mode==Denied||mode==CloseParent){
   assert(!ok&&err==(mode==Lost?-8:mode==Denied?-7:-3));continue;
  }
  assert(!err);
  if(mode==Cancel){
   assert(!ok&&probes==1&&log.empty());
   assert(message.find(L"Discord.exe")!=wstring::npos&&message.find(L"obs64.exe")!=wstring::npos);
   continue;
  }
  assert(ok&&log==L"verified");
  if(mode==Occupied){
   assert(polls==6&&probes==2);
  }
  if(mode==Hidden)assert(polls==4&&probes==3);
  if(mode==Changed)assert(polls==5&&probes==3);
 }
}
