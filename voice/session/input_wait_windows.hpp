// SPDX-License-Identifier: MIT
#pragma once
#include <exception>
#include <mutex>

namespace mw {
// No COM interfaces cross apartments. Only the UI thread touches the dialog.
// The worker can probe an endpoint, but cannot commit or roll back an install.
class InputWait {
 HANDLE parent;
 const Device& device;
 Handle stop;
 std::mutex mutex;
 wstring update,shown,probeLog;
 std::exception_ptr failure;
 std::atomic<bool> finished{false};
 bool accepted=false;
 void publish(wstring message){
  std::lock_guard<std::mutex> lock(mutex);
  update=std::move(message);
 }
 void poll(){
  Apartment com;
  HANDLE handles[]={stop.h,parent};
  QuietInput quiet;
  for(;;){
   const DWORD state=WaitForMultipleObjects(2,handles,FALSE,0);
   if(state==WAIT_OBJECT_0)return;
   expect(state==WAIT_TIMEOUT,L"Приложение установки закрыто.");
   CaptureUsers users;
   try{
    auto e=enumerator();ComPtr<IMMDevice> dev;
    check(e->GetDevice(device.id.c_str(),&dev),L"Доступ к выбранному микрофону");
    guard(dev.Get(),false,&users);
    if(quiet.sample(false)){
     probeLog.clear();
     before(device,probeLog);
     return;
    }
    publish(L"Проверяем доступ к микрофону…");
   }catch(const Problem& problem){
    if(problem.status!=AUDCLNT_E_DEVICE_IN_USE)throw;
    quiet.sample(true);
    publish(users.describe(processName));
   }
   const DWORD wait=WaitForMultipleObjects(2,handles,FALSE,450);
   if(wait==WAIT_OBJECT_0)return;
   expect(wait==WAIT_TIMEOUT,L"Приложение установки закрыто.");
  }
 }
 static HRESULT CALLBACK callback(HWND window,UINT event,WPARAM,LPARAM,LONG_PTR data) noexcept {
  auto& self=*reinterpret_cast<InputWait*>(data);
  if(event!=TDN_TIMER)return S_OK;
  if(self.finished.load()){
   self.accepted=true;
   SendMessageW(window,TDM_CLICK_BUTTON,IDCANCEL,0);
  }else{
   {
    std::lock_guard<std::mutex> lock(self.mutex);
    if(self.update.empty()||self.update==self.shown)return S_OK;
    self.shown.swap(self.update);
    self.update.clear();
   }
   SendMessageW(window,TDM_SET_ELEMENT_TEXT,TDE_CONTENT,reinterpret_cast<LPARAM>(self.shown.c_str()));
  }
  return S_OK;
 }
public:
 InputWait(HANDLE process,const Device& d):parent(process),device(d){}
 bool run(wstring& log){
  stop.h=CreateEventW(nullptr,TRUE,FALSE,nullptr);
  if(!stop.h)error(L"Не удалось подготовить ожидание микрофона");
  const auto heading=L"Занят микрофон «"+device.name+L"»";
  TASKDIALOGCONFIG cfg{};
  cfg.cbSize=sizeof(cfg);cfg.pszWindowTitle=L"MorphWheels · Настройка микрофона";
  cfg.pszMainInstruction=heading.c_str();
  cfg.pszContent=L"Проверяем приложения записи…";
  cfg.pszFooter=L"Останови запись или выйди из голосового канала. Настройка продолжится автоматически. Отмена оставит прежние настройки микрофона.";
  cfg.dwCommonButtons=TDCBF_CANCEL_BUTTON;
  cfg.dwFlags=TDF_CALLBACK_TIMER|TDF_ALLOW_DIALOG_CANCELLATION;
  cfg.pfCallback=callback;cfg.lpCallbackData=reinterpret_cast<LONG_PTR>(this);
  std::thread worker([this]{
   try{poll();}catch(...){failure=std::current_exception();}
   finished.store(true);
  });
  int button=0;
  auto hr=TaskDialogIndirect(&cfg,&button,nullptr,nullptr);
  SetEvent(stop.h);
  worker.join();
  check(hr,L"Ожидание микрофона");
  if(!accepted)return false;
  if(failure)std::rethrow_exception(failure);
  log+=probeLog;
  return true;
 }
};
inline bool waitForInput(HANDLE parent,const Device& device,wstring& log){
 try{
  before(device,log);
 }catch(const Problem& problem){
  if(problem.status!=AUDCLNT_E_DEVICE_IN_USE)throw;
  if(!InputWait(parent,device).run(log))return false;
 }
 expect(WaitForSingleObject(parent,0)==WAIT_TIMEOUT,L"Приложение установки закрыто.");
 return true;
}
}
