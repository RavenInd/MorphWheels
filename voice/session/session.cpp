// SPDX-License-Identifier: MIT
#include "fxdiag.hpp"
#include <commctrl.h>
#include "game_logic.hpp"
#include "box.hpp"
using namespace setup;
#include "watch.hpp"
#include "input_wait_windows.hpp"
#include "restart_windows.hpp"
#include "transfer.hpp"
#include "replacement.hpp"
namespace mw {
constexpr auto title=L"MorphWheels · Микрофон";
struct Bridge{
 Handle parent,section;
 wstring account;
 Box* box=nullptr;
 unsigned pulse=0;
 ULONGLONG last=0;
 ~Bridge(){if(box)UnmapViewOfFile(box);}
 void identify(DWORD pid){
  parent.h=OpenProcess(SYNCHRONIZE|PROCESS_QUERY_LIMITED_INFORMATION,FALSE,pid);
  wchar_t target[32768]{},self[32768]{};DWORD n=32768;
  expect(parent.h&&QueryFullProcessImageNameW(parent.h,0,target,&n),L"Нет связи с MorphWheels.");
  auto length=GetModuleFileNameW(nullptr,self,32768);
  expect(length&&length<32768&&wcsrchr(self,L'\\'),L"Не удалось определить путь.");
  wstring app=wstring(self,wcsrchr(self,L'\\')+1)+L"MorphWheels.exe";
  expect(!_wcsicmp(target,app.c_str()),L"Запусти сеанс из MorphWheels.");
  Handle token;expect(OpenProcessToken(parent.h,TOKEN_QUERY,&token.h)!=FALSE,L"Нет токена приложения.");
  DWORD size=0;GetTokenInformation(token.h,TokenUser,nullptr,0,&size);
  expect(size&&size<65536,L"Не удалось проверить пользователя.");
  vector<BYTE> storage(size);LPWSTR sid=nullptr;
  expect(GetTokenInformation(token.h,TokenUser,storage.data(),size,&size)&&
   ConvertSidToStringSidW(reinterpret_cast<TOKEN_USER*>(storage.data())->User.Sid,&sid),L"Не удалось проверить пользователя.");
  account=sid;LocalFree(sid);
 }
 // The client UI is a separate WebView host. Only its sibling backend,
 // already verified by identify(), may receive a local test. No PID from IPC.
 unsigned localOwner(unsigned view){
  if(!view||!parent.h||WaitForSingleObject(parent.h,0)!=WAIT_TIMEOUT)return 0;
  Handle ui;ui.h=OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION,FALSE,view);
  wchar_t target[32768]{},self[32768]{};DWORD n=32768;
  auto len=GetModuleFileNameW(nullptr,self,32768);
  if(!ui.h||!QueryFullProcessImageNameW(ui.h,0,target,&n)||!len||len>=32768||!wcsrchr(self,L'\\'))return 0;
  auto expected=wstring(self,wcsrchr(self,L'\\')+1)+L"MorphWheelsClient.exe";
  return _wcsicmp(target,expected.c_str())?0:GetProcessId(parent.h);
 }
 void open(DWORD pid,const wstring& nonce){
  expect(nonce.size()==32&&nonce.find_first_not_of(L"0123456789abcdef")==wstring::npos,L"Неверный номер сеанса.");
  identify(pid);
  auto acl=wstring(L"D:P(A;;GA;;;SY)(A;;0x6;;;")+account+L")";
  PSECURITY_DESCRIPTOR sd=nullptr;
  if(!ConvertStringSecurityDescriptorToSecurityDescriptorW(acl.c_str(),SDDL_REVISION_1,&sd,nullptr))error(L"Доступ к буферу");
  SECURITY_ATTRIBUTES sa{sizeof(sa),sd,FALSE};
  auto name=L"Local\\MorphWheels.Quad."+nonce;
  SetLastError(0);section.h=CreateFileMappingW(INVALID_HANDLE_VALUE,&sa,PAGE_READWRITE,0,sizeof(Box),name.c_str());
  auto err=GetLastError();LocalFree(sd);
  if(!section.h||err==ERROR_ALREADY_EXISTS)error(L"Создание буфера",err);
  auto ptr=MapViewOfFile(section.h,FILE_MAP_READ|FILE_MAP_WRITE,0,0,sizeof(Box));
  if(!ptr)error(L"Подключение буфера");
  box=new(ptr) Box{};box->state.store(Connecting);box->magic.store(version);
  last=GetTickCount64();
  while(!box->pulse.load()&&alive()&&GetTickCount64()-last<8000)Sleep(20);
  expect(box->pulse.load()!=0&&alive(),L"MorphWheels не подтвердил подключение.");
 }
 bool alive(){
  auto tick=box->pulse.load();
  if(tick!=pulse){pulse=tick;last=GetTickCount64();}
  return !box->stop.load()&&WaitForSingleObject(parent.h,0)==WAIT_TIMEOUT&&GetTickCount64()-last<15000;
 }
};
unsigned send(Bridge& bridge,const Device& device,trial::Link& link,unsigned seq,unsigned view,unsigned probe,voice::DiscordTracker* route=nullptr,const RestartWatch* restarted=nullptr){
 using S=voice::Status;
 auto& b=*bridge.box;
 auto valid=[&]{return (!restarted||restarted->safe())&&bridge.alive()&&seq==b.sequence.load()&&seq!=b.cancel.load()&&probe==b.probe.load();};
 const unsigned bytes=b.bytes.load();
 if(!validSize(bytes)||!valid())return 9;
 vector<ma::s16> clip(bytes/2);
 memcpy(clip.data(),b.data,bytes);
 if(!view||foregroundPid()!=view)return unsigned(S::NoFocus);
 if(probe){
  const auto owner=bridge.localOwner(view);
  if(probe!=seq||!owner)return unsigned(S::NoFocus);
  // The foreground UI and its capture backend have different PIDs.
  auto focused=[&]{return foregroundPid()==view?owner:0u;};
  return guardedTransfer(b,device,link,seq,clip,owner,valid,focused,true);
 }
 if(!namedProcess(view,L"dota2.exe"))return unsigned(S::NoFocus);
 return guardedTransfer(b,device,link,seq,clip,view,valid,foregroundPid,true,route,restarted?restarted->target():0);
}
void run(Bridge& br,const Device& d){
 using Phase=voice::DiscordPhase;
 auto& b=*br.box;
 unsigned last=0;b.state.store(Active);
 voice::DiscordTracker tracker;
 // Keep this handle across both observations and playback. Reopening a new
 // mapping with the same name and L1 would invalidate the observation.
 std::unique_ptr<StreamLink> pinned;
 RestartWatch restart(b);
 auto forget=[&](Phase why){
  restart.clear();pinned.reset();b.captureStats.store(0);tracker.reset(why);b.discordPhase.store(unsigned(why));
 };
 // Enumerate only sessions on the configured capture device. Do not open
 // a capture stream or read microphone samples to identify the route.
 auto poll=[&]{
  if(!pinned)pinned=std::make_unique<StreamLink>(endpoint(d));
  bool absent=false;
  // StreamLink::current unmaps a zero-instance graph. During a monitored
  // stop keep the view alive until the sampler has joined.
  auto* l=restart.held();
  if(!l)l=pinned->current(&absent);
  if(!l&&!absent){forget(Phase::Blocked);return;}
  SessionWatch watch(d);
  voice::Recorders owners;
  if(absent){
   const auto sample=watch.sessions(&owners);
   l=pinned->current(&absent);
   if(absent){
    b.captureStats.store(sample.active);restart.clear();tracker.withoutEffect(GetTickCount64(),sample,owners);
    b.discordPhase.store(unsigned(tracker.status()));
    pinned.reset();return;
   }
   if(!l){forget(Phase::Blocked);return;}
   // The section appeared during enumeration. Take a fresh paired snapshot.
  }
  auto sample=watch.read(*l,&owners);
  if(restart.pending())return; // an event arrived during the session enumeration
  // Anonymous counts only. No session identities or process names leave this helper.
  b.captureStats.store(sample.active|(std::min(255u,sample.instances)<<8));
  bool busy=l->ring.epoch.load()||(sample.instances==1&&l->ring.acknowledged.load());
  tracker.observe(GetTickCount64(),sample,owners,busy);
  if(!restart.observe(watch,*l,tracker,sample,owners,busy)){forget(Phase::Blocked);return;}
  if(tracker.status()==Phase::RestartReady&&restart.target())b.captureStats.fetch_or(1u<<16);
  b.discordPhase.store(unsigned(restart.phase(tracker.status())));
  if(!tracker.pinned())pinned.reset();
 };
 ULONGLONG nextPoll=0;
 while(br.alive()){
  const auto seq=b.sequence.load();
  const bool enabled=b.discord.load()==1;
  if(!enabled&&tracker.status()!=Phase::Off)forget(Phase::Off);
  if(seq==last){
   bool urgent=false;
   if(enabled&&!restart.advance(urgent)){forget(Phase::Blocked);nextPoll=0;}
   if(enabled&&restart.pending()){restart.wait();continue;}
   if(enabled&&(urgent||GetTickCount64()>=nextPoll)){
    try{poll();}catch(...){forget(Phase::Blocked);}
    // Sample the final verification at 40 ms only while settling. No
    // faster polling for idle, blocked or already confirmed routes.
    nextPoll=GetTickCount64()+(restart.phase(tracker.status())==Phase::RestartVerify?40:tracker.pollMs());
   }
   restart.wait();continue;
  }
  unsigned result=9;
  b.blocks.store(0);
  const auto probe=b.probe.load();
  try{
   const auto until=GetTickCount64()+1400;
   const auto pid=foregroundPid();
   if(probe)forget(enabled?Phase::Waiting:Phase::Off);
   if(probe?(probe!=seq||!br.localOwner(pid)):!namedProcess(pid,L"dota2.exe"))result=1;
   else while(br.alive()&&b.cancel.load()!=seq){
    if(foregroundPid()!=pid){result=1;break;}
    if(!pinned)pinned=std::make_unique<StreamLink>(endpoint(d));
    bool absent=false;
    auto* link=restart.held();
    if(!link)link=pinned->current(&absent);
    if(link){
     const bool shortRoute=tracker.status()==Phase::RestartReady;
     if(shortRoute&&!restart.safe())result=8;
     else if(restart.phase(tracker.status())!=tracker.status())result=12;
     else result=send(br,d,*link,seq,pid,probe,enabled&&!probe?&tracker:nullptr,shortRoute?&restart:nullptr);
     if(shortRoute&&(tracker.status()!=Phase::RestartReady||!restart.safe()))result=8;
     break;
    }
    if(!enabled||probe||!absent||tracker.pinned())forget(enabled?Phase::Waiting:Phase::Off);
    if(GetTickCount64()>=until){result=7;break;}
    Sleep(15);
   }
  }catch(...){result=10;}
  if(!enabled||probe||result==10||result==8||!tracker.pinned())
   forget(!enabled?Phase::Off:result==10||result==8?Phase::Blocked:tracker.status());
  else b.discordPhase.store(unsigned(restart.phase(tracker.status())));
  nextPoll=0;
  SecureZeroMemory(b.data,sizeof(b.data));
  last=seq;b.result.store(result);b.ack.store(seq);
 }
}
bool ask(const wstring& question){
 return MessageBoxW(nullptr,question.c_str(),title,MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2|MB_SETFOREGROUND)==IDYES;
}
// No capture data is read, saved or sent during this check. Demand real
// processing callbacks on the selected endpoint, not just a registry entry.
template<class Layout>
void verifyLayout(const Device& d,wstring& log,unsigned abi){
 for(bool comm:{false,true}){
  try{
   auto en=enumerator();
   Stream stream(en.Get(),d,log,comm);
   StreamLink queue(endpoint(d));
   stream.start();
   unsigned generation=0,initial=0;
   for(int i=0;i<40;i++){
    Sleep(25);
    Handle section;
    section.h=OpenFileMappingW(FILE_MAP_READ,FALSE,queue.name.c_str());
    if(!section.h){generation=0;continue;}
    std::unique_ptr<Layout,decltype(&UnmapViewOfFile)> ptr(
     static_cast<Layout*>(MapViewOfFile(section.h,FILE_MAP_READ,0,0,sizeof(Layout))),UnmapViewOfFile);
    if(!ptr||ptr->version.load()!=abi||ptr->endpoint!=queue.expected){generation=0;continue;}
    auto& link=*ptr;
    const auto locks=link.locks.load(),blocks=link.blocks.load();
    if(!locks||link.instances.load()!=1){generation=0;continue;}
    if(locks!=generation){generation=locks;initial=blocks;continue;}
    if(blocks>=initial&&blocks-initial>=3&&link.locks.load()==generation&&
       !link.fail.load()&&link.ring.signature.load()==ma::magic&&
       link.ring.rate.load()>=8000&&link.ring.rate.load()<=192000){
     guard(stream.endpoint.Get(),true);
     return;
    }
   }
  }catch(const Problem&){if(comm)throw;}
 }
 throw Problem{L"На выбранном микрофоне Windows не запустила эффект. Проверь улучшения звука или выбери другой вход."};
}
void verifyEffect(const Device& d,wstring& log,bool previous=false){
 if(previous)verifyLayout<trial::PreviousLink>(d,log,trial::previousABI);
 else verifyLayout<trial::Link>(d,log,trial::abi);
}
Device selectMic(const wstring& previous,const wstring& account){
 auto devices=scan();
 expect(!devices.empty()&&devices.size()<=128,L"Нет доступных микрофонов. Подключи устройство и повтори настройку.");
 LPWSTR raw=nullptr;wstring preferred=previous;
 if(preferred.empty()){
  auto e=enumerator();ComPtr<IMMDevice> def;
  if(SUCCEEDED(e->GetDefaultAudioEndpoint(eCapture,eCommunications,&def))&&def&&SUCCEEDED(def->GetId(&raw))&&raw){
   preferred=raw;CoTaskMemFree(raw);
  }
 }else preferred=L"{0.0.1.00000000}."+preferred;
 vector<TASKDIALOG_BUTTON> options;int selected=100;
 vector<wstring> names;
 for(size_t i=0;i<devices.size();++i){
  const auto& d=devices[i];
  if(!_wcsicmp(d.id.c_str(),preferred.c_str()))selected=100+int(i);
  auto name=d.name;
  if(std::count_if(devices.begin(),devices.end(),[&](const Device& v){return v.name==d.name;})>1&&d.id.size()>9)
   name+=L" · "+d.id.substr(d.id.size()-9,8);
  names.push_back(name);
 }
 for(size_t i=0;i<names.size();++i)options.push_back({100+int(i),names[i].c_str()});
 TASKDIALOG_BUTTON ok[]{ {200,L"Продолжить"} };
 TASKDIALOGCONFIG cfg{};
 cfg.cbSize=sizeof(cfg);cfg.pszWindowTitle=title;
 cfg.dwFlags=TDF_ALLOW_DIALOG_CANCELLATION|TDF_POSITION_RELATIVE_TO_WINDOW;
 cfg.dwCommonButtons=TDCBF_CANCEL_BUTTON;cfg.pszMainInstruction=L"Выбери микрофон для Dota 2";
 cfg.pszContent=L"Эффект останется на выбранном входе Windows до удаления. При обычном запуске MorphWheels права администратора больше не нужны.\n\nЕсли вход занят, мастер дождётся освобождения. В Dota 2 выбери этот же микрофон.";
 wstring footer=L"Учётная запись для передачи фраз · "+account;
 PSID user=nullptr;
 if(ConvertStringSidToSidW(account.c_str(),&user)){
  wchar_t name[256]{},domain[256]{};DWORD n=256,d=256;SID_NAME_USE use{};
  if(LookupAccountSidW(nullptr,user,name,&n,domain,&d,&use))
   footer=wstring(L"Учётная запись для передачи фраз · ")+domain+L"\\"+name;
  LocalFree(user);
 }
 cfg.pszFooter=footer.c_str();cfg.cRadioButtons=UINT(options.size());cfg.pRadioButtons=options.data();
 cfg.nDefaultRadioButton=selected;cfg.cButtons=1;cfg.pButtons=ok;cfg.nDefaultButton=200;
 int button=0,radio=0;
 check(TaskDialogIndirect(&cfg,&button,&radio,nullptr),L"Выбор устройства");
 if(button!=200||radio<100||size_t(radio-100)>=devices.size())return {};
 return chosenInput(endpoint(devices[radio-100]));
}
wstring value(const wchar_t* name){
 wchar_t data[200]{};DWORD size=sizeof(data);
 expect(RegGetValueW(HKEY_LOCAL_MACHINE,journal,name,RRF_RT_REG_SZ|RRF_SUBKEY_WOW6464KEY,nullptr,data,&size)==ERROR_SUCCESS,L"Не удалось прочитать настройку микрофона.");
 return data;
}
// Shared by inspect, check and start. Enumeration reads endpoint properties
// only. No capture stream, service change or registry write on this path.
enum class ProfileIssue:int {Disabled=22,Upgrade=23,Offline=24,Damaged=25};
Device installedInput(Bridge& br){
 try{
  Key saved,j,proc,meta,fx;
  if((saved.open(backupKey)&&saved.has(L"Ready"))||!j.open(journal)||!committed(j)||
     !j.eq(L"Owner",classId)||!j.eq(L"Account",br.account))throw ProfileIssue::Damaged;
  const auto id=value(L"Endpoint");
  if(!trial::guidString(id.c_str())||!trial::guidString(value(L"Token").c_str()))throw ProfileIssue::Damaged;
  Device device;
  try{device=chosenInput(id);}catch(const Problem&){throw ProfileIssue::Offline;}
  if(!fx.open(cap+id+L"\\FxProperties")||!fx.eq(effect,classId))throw ProfileIssue::Damaged;
  if(fx.has(disabled)&&fx.get(disabled)!=0)throw ProfileIssue::Disabled;
  if(!j.has(L"EffectABI")||j.get(L"EffectABI")!=trial::abi)throw ProfileIssue::Upgrade;
  if(!filePresent(directory())||!filePresent(library()))throw ProfileIssue::Damaged;
  checkImage(j,library());
  if(!Embedded().matches(library()))throw ProfileIssue::Upgrade;
  checkRegistration();
  if(!proc.open(factory)||!proc.eq(L"",library())||!proc.eq(L"ThreadingModel",L"Both")||
     !meta.open(apo)||!meta.has(L"APOInterface0"))throw ProfileIssue::Damaged;
  return device;
 }catch(const Problem&){throw ProfileIssue::Damaged;}
}
void playback(Bridge& br){
 // WASAPI notifications must be dispatched while the helper is polling.
 struct PlaybackApartment{
  PlaybackApartment(){check(CoInitializeEx(nullptr,COINIT_MULTITHREADED),L"COM");}
  ~PlaybackApartment(){CoUninitialize();}
 } apartment;
 const auto d=installedInput(br);
 run(br,d);
 br.box->state.store(Closed);
}
void installVerified(Bridge& br,const Device& d,bool aura,wstring& log,const Embedded& image){
 const auto id=endpoint(d);
 expect(returns(d)&&fxSummary(id,log,false),L"Проверь доступность микрофона и улучшения звука.");
 GUID t{};wchar_t token[40]{};
 check(CoCreateGuid(&t),L"Создание идентификатора");
 expect(StringFromGUID2(t,token,40)>0,L"Неверный номер профиля.");
 Install inst;Svc svc(aura);
 wstring problem;
 try{
  inst.begin(id,token,svc,log,br.account,image);
  Key j;expect(j.open(journal,KEY_QUERY_VALUE|KEY_SET_VALUE),L"Нет доступа к записи установки.");
  if(aura)svc.restore(j,log);
  expect(returns(d)&&fxSummary(id,log,true),L"Не удалось подтвердить привязку микрофона.");
  verifyEffect(d,log,priorImage(image.digest()));
  j.str(L"Label",d.name.substr(0,240));j.num(L"Installed",1);j.flush();
  return;
 }catch(const Problem& e){problem=e.message;}catch(...){problem=L"Ошибка проверки микрофона.";}
 if(inst.ours){
  Svc cleanup(aura);
  try{undo(cleanup,log);}
  catch(const Problem& e){throw Problem{e.message+L"\nПовтори настройку из меню «Пуск» или удали программу через параметры Windows."};}
 }
 throw Problem{problem+L"\nНовая привязка не установлена."};
}
// Only an explicitly approved setup or uninstall reaches these routines.
// Neither an endpoint identifier nor a file path is accepted from the caller.
int configure(Bridge& br,bool remove){
 expect(admin(),L"Для настройки микрофона нужны права администратора.");
 Apartment apartment;
 Handle lock;SetLastError(0);
 lock.h=CreateMutexW(nullptr,FALSE,L"Global\\MorphWheels.Mic21.Setup");
 auto ec=GetLastError();
 expect(lock.h&&ec!=ERROR_ALREADY_EXISTS,L"Уже идёт настройка микрофона.");
 wstring log,previous;
 bool present=false,complete=false;
 {
  Key k;present=k.open(journal);
  if(present){
   expect(k.eq(L"Owner",classId)&&k.eq(L"Account",br.account),L"Профиль микрофона принадлежит другой установке или учётной записи.");
   complete=committed(k);
   previous=value(L"Endpoint");
   expect(trial::guidString(previous.c_str()),L"Не удалось проверить профиль микрофона.");
  }
 }
 Previous prior;
 bool saved=prior.load(br.account);
 if(remove&&!present&&!saved)return 0;
 bool restore=saved&&!complete&&!remove;
 Device d{};
 if(!remove){
  if(restore){
   if(!ask(L"Предыдущая замена микрофона прервалась. Восстановить прежний вход и проверить эффект?"))return 2;
   d=chosenInput(prior.endpoint);
  }else d=selectMic(previous,br.account);
  if(d.id.empty())return 2;
 }
 Svc preview;
 const bool aura=preview.needsAura();
 wstring message=remove?L"Удалить эффект микрофона MorphWheels и восстановить настройки входа?":
  L"Установить эффект на вход «"+d.name+L"»? Приложение проверит звук без сохранения записи. Эффект останется установленным после выхода.";
 if(present&&!remove)message+=L" Прежняя привязка будет снята.";
 message+=L"\n\nЗвук Windows ненадолго прервётся.";
 if(aura)message+=L" Потребуется перезапуск ASUS AURA SYNC.";
 if(!ask(message))return 2;
 expect(WaitForSingleObject(br.parent.h,0)==WAIT_TIMEOUT,L"Приложение установки закрыто.");
 if(!remove){
  if(!waitForInput(br.parent.h,d,log))return 2;
  if(previous.empty()||_wcsicmp(previous.c_str(),endpoint(d).c_str())){
   Key fx;
   if(fx.open(cap+endpoint(d)+L"\\FxProperties"))checkEmpty(fx);
  }
 }
 if(remove){
  if(present){Svc cleanup(aura);undo(cleanup,log);}
  if(saved)drop(backupKey);
  return 0;
 }
 // Completed registration wins over leftover backup after a crash at commit.
 if(complete){
  if(saved)drop(backupKey);
  saved=prior.save(previous,br.account);
 }
 if(present){Svc cleanup(aura);undo(cleanup,log);}
 try{
  installVerified(br,d,aura,log,restore?prior.image():Embedded());
 }catch(const Problem& failure){
  if(!saved||restore)throw;
  try{
   const auto old=chosenInput(prior.endpoint);
   before(old,log);
   installVerified(br,old,aura,log,prior.image());
  }catch(const Problem& retry){
   throw Problem{failure.message+L"\nПрежний вход сохранён. Подключи его и повтори настройку.\n"+retry.message};
  }
  drop(backupKey);
  throw Problem{failure.message+L"\nПрежний микрофон восстановлен и проверен."};
 }
 if(saved)drop(backupKey);
 return 0;
}
}
int WINAPI wWinMain(HINSTANCE,HINSTANCE,LPWSTR,int){
 SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_SYSTEM32);
 mw::Bridge bridge;
 wstring failure;
 bool interactive=false;
 try{
  int n=0;auto args=CommandLineToArgvW(GetCommandLineW(),&n);
  expect(args&&(n==3||n==4),L"Запусти модуль из MorphWheels.");
  wstring mode=args[1],pidText=args[2],nonce=n==4?args[3]:L"";LocalFree(args);
  DWORD pid=wcstoul(pidText.c_str(),nullptr,10);
  expect(pid&&pidText==to_wstring(pid),L"Неизвестное приложение.");
  if(n==4&&mode==L"start"){
   bridge.open(pid,nonce);
   mw::playback(bridge);
   return 0;
  }
  if(n==3&&mode==L"inspect"){
   bridge.identify(pid);
   Apartment apartment;
   mw::installedInput(bridge);
   return 0;
  }
  // Explicit, read-only check. Never run it as a side effect of connecting.
  if(n==3&&mode==L"check"){
   bridge.identify(pid);
   Apartment apartment;
   wstring log;
   auto d=mw::installedInput(bridge);
   try{mw::verifyEffect(d,log);}catch(const Problem&){return 21;}
   return 0;
  }
  expect(n==3&&(mode==L"install"||mode==L"remove"),L"Неизвестный режим.");
  interactive=true;
  bridge.identify(pid);
  return mw::configure(bridge,mode==L"remove");
 }catch(mw::ProfileIssue issue){
  if(bridge.box)bridge.box->state.store(mw::Failed);
  return static_cast<int>(issue);
 }catch(const Problem& e){failure=e.message;}catch(...){failure=L"Сбой модуля микрофона.";}
 if(bridge.box)bridge.box->state.store(mw::Failed);
 if(interactive)MessageBoxW(nullptr,failure.c_str(),mw::title,MB_ICONWARNING|MB_SETFOREGROUND);
 return 1;
}
