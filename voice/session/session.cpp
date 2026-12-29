// SPDX-License-Identifier: MIT
#include "fxdiag.hpp"
#include <commctrl.h>
#include "game_logic.hpp"
#include "box.hpp"
using namespace setup;
#include "watch.hpp"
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
struct StreamLink {
 Handle section;
 trial::Link* link=nullptr;
 GUID expected{};
 wstring name;
 explicit StreamLink(const wstring& id){
  wchar_t token[40]{};DWORD bytes=sizeof(token);
  expect(trial::guidString(id.c_str())&&SUCCEEDED(CLSIDFromString(id.c_str(),&expected))&&
   RegGetValueW(HKEY_LOCAL_MACHINE,journal,L"Token",RRF_RT_REG_SZ|RRF_SUBKEY_WOW6464KEY,nullptr,token,&bytes)==ERROR_SUCCESS&&
   trial::guidString(token),L"Повреждён профиль микрофона. Проверь установку эффекта.");
  name=wstring(trial::prefix)+token;
 }
 void reset(){
  if(link){UnmapViewOfFile(link);link=nullptr;}
  if(section.h){CloseHandle(section.h);section.h=nullptr;}
 }
 ~StreamLink(){reset();}
 trial::Link* current(){
  if(!section.h)section.h=OpenFileMappingW(FILE_MAP_READ|FILE_MAP_WRITE,FALSE,name.c_str());
  if(!section.h)return nullptr;
  if(!link)link=static_cast<trial::Link*>(MapViewOfFile(section.h,FILE_MAP_READ|FILE_MAP_WRITE,0,0,sizeof(trial::Link)));
  // Do not pin a retired mapping while Windows recreates the capture graph.
  if(!link || link->version.load()!=trial::abi || link->endpoint!=expected || !link->instances.load()){
   reset();return nullptr;
  }
  return link;
 }
};
unsigned send(Bridge& bridge,const Device& device,trial::Link& link,unsigned seq){
 using S=voice::Status;
 auto& b=*bridge.box;
 auto valid=[&]{return bridge.alive()&&seq==b.sequence.load()&&seq!=b.cancel.load();};
 const unsigned bytes=b.bytes.load();
 if(!validSize(bytes)||!valid())return 9;
 vector<ma::s16> clip(bytes/2);
 memcpy(clip.data(),b.data,bytes);
 const auto pid=foregroundPid();
 if(!namedProcess(pid,L"dota2.exe"))return unsigned(S::NoFocus);
 SessionWatch watch(device);
 auto reason=S::NoMic;
 voice::State s{};
 const auto deadline=GetTickCount64()+1400;
 bool ready=false;
 while(valid()&&GetTickCount64()<deadline){
  s=watch.read(link);reason=voice::evaluate(s,pid,foregroundPid());
  if(!voice::canWait(reason))break;
  if(reason==S::Ready){
   const auto prior=s;Sleep(45);s=watch.read(link);
   reason=voice::evaluate(s,pid,foregroundPid(),prior.locks);
   if(reason==S::Ready&&s.blocks!=prior.blocks){ready=true;break;}
   // The first capture callback can take longer than one sample interval.
   // Retry only before the cue, under the same deadline and session checks.
   if(reason==S::Ready){reason=S::Stale;continue;}
   if(!voice::canWait(reason))break;
  }else Sleep(35);
 }
 if(!valid())return 9;
 if(!ready)return reason==S::Ready?8u:unsigned(reason);
 auto until=GetTickCount64()+bytes/96u+1500;
 ULONGLONG next=0;
 const auto rc=ma::publish(link.ring,clip,[&]{
  if(!valid()||GetTickCount64()>until)return false;
  if(foregroundPid()!=pid){reason=S::NoFocus;return false;}
  if(link.locks.load()!=s.locks||link.instances.load()!=1||link.fail.load()){
   reason=S::Stale;return false;
  }
  if(GetTickCount64()>=next){
   reason=voice::evaluate(watch.read(link),pid,foregroundPid(),s.locks);
   if(reason!=S::Ready)return false;
   next=GetTickCount64()+15;
  }
  return true;
 },[&]{
  // Consumption belongs to this epoch, not an earlier capture callback.
  if(valid()&&link.instances.load()==1&&link.locks.load()==s.locks&&foregroundPid()==pid)
   b.started.store(seq);
 });
 auto delta=link.blocks.load()-s.blocks;b.blocks.store(delta);
 if(!valid())return 9;
 if(reason!=S::Ready)return unsigned(reason);
 return !rc&&delta&&link.locks.load()==s.locks&&!link.fail.load()&&link.instances.load()==1?0u:8u;
}
void run(Bridge& br,const Device& d){
 auto& b=*br.box;
 unsigned last=0;b.state.store(Active);
 while(br.alive()){
  const auto seq=b.sequence.load();
  if(seq==last){Sleep(10);continue;}
  unsigned result=9;
  b.blocks.store(0);
  try{
   StreamLink slot(endpoint(d));
   const auto until=GetTickCount64()+1400;
   auto pid=foregroundPid();
   if(!namedProcess(pid,L"dota2.exe"))result=1;
   else while(br.alive()&&b.cancel.load()!=seq){
    if(foregroundPid()!=pid){result=1;break;}
    if(auto link=slot.current()){
     result=send(br,d,*link,seq);
     link->ring.epoch.store(0);
     break;
    }
    if(GetTickCount64()>=until){result=7;break;}
    Sleep(15);
   }
  }catch(...){result=10;}
  SecureZeroMemory(b.data,sizeof(b.data));
  last=seq;b.result.store(result);b.ack.store(seq);
 }
}
bool ask(const wstring& question){
 return MessageBoxW(nullptr,question.c_str(),title,MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2|MB_SETFOREGROUND)==IDYES;
}
// No capture data is read, saved or sent during this check. Demand real
// processing callbacks on the selected endpoint, not just a registry entry.
void verifyEffect(const Device& d,wstring& log){
 for(bool comm:{false,true}){
  try{
   auto en=enumerator();
   Stream stream(en.Get(),d,log,comm);
   StreamLink queue(endpoint(d));
   stream.start();
   unsigned generation=0,initial=0;
   for(int i=0;i<40;i++){
    Sleep(25);
    auto ptr=queue.current();if(!ptr){generation=0;continue;}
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
 cfg.pszContent=L"Эффект останется на выбранном входе Windows до удаления. При обычном запуске MorphWheels права администратора больше не нужны.\n\nЗакрой другие приложения записи. В Dota 2 выбери этот же микрофон.";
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
// Called only by the installer, without opening a live capture stream.
void inspectInstall(Bridge& br){
 Key saved;expect(!saved.open(backupKey)||!saved.has(L"Ready"),L"Заверши восстановление микрофона.");
 Key j,proc,meta,fx;
 expect(j.open(journal)&&committed(j)&&j.eq(L"Owner",classId)&&j.eq(L"Account",br.account),L"Профиль требует настройки.");
 auto id=value(L"Endpoint");
 expect(trial::guidString(id.c_str())&&trial::guidString(value(L"Token").c_str()),L"Профиль повреждён.");
 expect(!j.has(L"EffectABI")||j.get(L"EffectABI")==trial::abi,L"Требуется обновление эффекта.");
 expect(filePresent(directory())&&filePresent(library()),L"Файл эффекта отсутствует.");
 checkImage(j,library());
 expect(Embedded().matches(library()),L"Требуется обновить эффект.");
 checkRegistration();
 expect(proc.open(factory)&&proc.eq(L"",library())&&meta.open(apo)&&meta.has(L"APOInterface0")&&
        fx.open(cap+id+L"\\FxProperties")&&fx.eq(effect,classId),L"Требуется восстановить регистрацию.");
}
Device installedInput(Bridge& br){
 Key k;
 expect(k.open(journal)&&k.eq(L"Owner",classId)&&k.has(L"Installed")&&k.get(L"Installed")==1&&
  k.eq(L"Account",br.account),L"Настрой эффект микрофона через меню «Пуск» для этой учётной записи.");
 auto id=value(L"Endpoint");
 const auto d=chosenInput(id);
 wstring log;
 expect(fxSummary(id,log,true),L"Эффект отключён. Проверь микрофон и улучшения звука в Windows.");
 return d;
}
void playback(Bridge& br){
 Apartment apartment;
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
  verifyEffect(d,log);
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
  before(d,log);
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
   mw::inspectInstall(bridge);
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
 }catch(const Problem& e){failure=e.message;}catch(...){failure=L"Сбой модуля микрофона.";}
 if(bridge.box)bridge.box->state.store(mw::Failed);
 if(interactive)MessageBoxW(nullptr,failure.c_str(),mw::title,MB_ICONWARNING|MB_SETFOREGROUND);
 return 1;
}
