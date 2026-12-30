// SPDX-License-Identifier: MIT
#pragma once
#include "system.hpp"
#include <wincrypt.h>
namespace setup {
using trial::journal;
using trial::classId;
const wstring com=wstring(L"SOFTWARE\\Classes\\CLSID\\")+classId;
const wstring factory=com+L"\\InprocServer32";
const wstring apo=wstring(L"SOFTWARE\\Classes\\AudioEngine\\AudioProcessingObjects\\")+classId;
const wstring cap=L"SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\MMDevices\\Audio\\Capture\\";
const wstring fxid=L"{D04E05A6-594B-4FB6-A80D-01AF5EED7D1D},";
const wstring modes=L"{D3993A3F-99C2-4402-B5EC-A92A0367664B},5";
const wstring effect=fxid+L"5",association=fxid+L"0";
const wstring disabled=L"{1DA5D803-D492-4EDD-8C23-E0C0FFEE7F0E},5";
const wchar_t modeText[]=L"{C18E2F7E-933D-4965-B7D1-1EEF228D2AF3}\0{98951333-B9CD-48B1-A0A3-FF40682D73F7}\0";
const wchar_t anyNode[]=L"{00000000-0000-0000-0000-000000000000}";
constexpr DWORD flagsNew=1, flagsAssoc=2, flagsModes=4, flagsBound=8;
struct Key {
 HKEY k=nullptr;
 Key()=default;Key(const Key&)=delete;
 ~Key(){if(k)RegCloseKey(k);}
 bool open(const wstring& path,REGSAM access=KEY_QUERY_VALUE){
  auto r=RegOpenKeyExW(HKEY_LOCAL_MACHINE,path.c_str(),0,access|KEY_WOW64_64KEY,&k);
  if(r==ERROR_FILE_NOT_FOUND||r==ERROR_PATH_NOT_FOUND)return false;
  if(r)error(L"Доступ к разделу "+path.substr(path.find_last_of(L'\\')+1),r);
  return true;
 }
 void create(const wstring& path){
  DWORD kind=0;auto r=RegCreateKeyExW(HKEY_LOCAL_MACHINE,path.c_str(),0,nullptr,0,
    KEY_QUERY_VALUE|KEY_SET_VALUE|KEY_WOW64_64KEY,nullptr,&k,&kind);
  if(r)error(L"Создание "+path.substr(path.find_last_of(L'\\')+1),r);
  expect(kind==REG_CREATED_NEW_KEY,L"Раздел уже занят. Изменения отменены.");
 }
 bool has(const wstring& name){
  auto e=RegQueryValueExW(k,name.c_str(),nullptr,nullptr,nullptr,nullptr);
  if(e==ERROR_FILE_NOT_FOUND)return false;
  if(e)error(L"Чтение свойств эффекта",e);
  return true;
 }
 bool eq(const wstring& name,DWORD kind,const void* ptr,DWORD len){
  vector<BYTE> bytes(len);DWORD n=len,t=0;
  return RegQueryValueExW(k,name.c_str(),nullptr,&t,bytes.data(),&n)==0&&t==kind&&n==len&&!memcmp(bytes.data(),ptr,n);
 }
 bool eq(const wstring& name,const wstring& s){return eq(name,REG_SZ,s.c_str(),DWORD((s.size()+1)*2));}
 void put(const wstring& name,DWORD kind,const void* p,DWORD n){
  auto r=RegSetValueExW(k,name.c_str(),0,kind,(const BYTE*)p,n);
  if(r)error(L"Запись "+name,r);
  expect(eq(name,kind,p,n),L"Не удалось проверить запись "+name);
 }
 void str(const wstring& name,const wstring& s){put(name,REG_SZ,s.c_str(),DWORD((s.size()+1)*2));}
 void num(const wstring& name,DWORD n){put(name,REG_DWORD,&n,4);}
 DWORD get(const wstring& name){
  DWORD n=0,bytes=4;auto r=RegGetValueW(k,nullptr,name.c_str(),RRF_RT_REG_DWORD,nullptr,&n,&bytes);
  if(r)error(L"Чтение "+name,r);
  return n;
 }
 void erase(const wstring& name){
  auto e=RegDeleteValueW(k,name.c_str());if(e&&e!=ERROR_FILE_NOT_FOUND)error(L"Восстановление "+name,e);
 }
 void flush(){auto e=RegFlushKey(k);if(e)error(L"Сохранение журнала",e);}
};
bool exists(const wstring& path){Key k;return k.open(path);}
void drop(const wstring& path){
 auto r=RegDeleteKeyExW(HKEY_LOCAL_MACHINE,path.c_str(),KEY_WOW64_64KEY,0);
 if(r&&r!=ERROR_FILE_NOT_FOUND&&r!=ERROR_PATH_NOT_FOUND)error(L"Удаление раздела теста",r);
}
void checkEmpty(Key& f){
 for(auto suffix:{L"1",L"2",L"5",L"13"})
  expect(!f.has(fxid+suffix),L"У входа есть другой потоковый или устаревший эффект. Он оставлен без изменений.");
 if(f.has(disabled))expect(f.get(disabled)==0,L"Для входа выключены улучшения звука. Параметр оставлен без изменений.");
}
wstring directory(){
 PWSTR raw=nullptr;check(SHGetKnownFolderPath(FOLDERID_ProgramFiles,0,nullptr,&raw),L"Program Files");
 wstring base(raw);CoTaskMemFree(raw);return base+L"\\MorphWheels Microphone 021";
}
wstring library(){return directory()+L"\\MorphWheelsCheck.dll";}
// Only hashes shipped with the helper may authorize a previous binary.
// Never treat a value from the registry as proof of ownership by itself.
constexpr auto legacyDigest=L"ed48f6d35052273def14b49c9124833287bf67e89ca434636f4e8409ccfb8dca";
constexpr auto d11Digest=L"d9dec38c57a285e99c8068fecf95c8d52b9fb8d70597d4b3cc2cceb70974fe04";
bool priorImage(const wstring& hash){return hash==legacyDigest||hash==d11Digest;}
wstring fingerprint(const BYTE* bytes,DWORD len){
 BYTE out[32];DWORD n=sizeof(out);
 if(!CryptHashCertificate2(L"SHA256",0,nullptr,bytes,len,out,&n)||n!=sizeof(out))error(L"Проверка версии DLL");
 wstring result;
 for(auto b:out){result+=L"0123456789abcdef"[b>>4];result+=L"0123456789abcdef"[b&15];}
 return result;
}
vector<BYTE> readImage(const wstring& path){
 Handle h;h.h=CreateFileW(path.c_str(),GENERIC_READ,FILE_SHARE_READ|FILE_SHARE_DELETE,nullptr,OPEN_EXISTING,FILE_FLAG_OPEN_REPARSE_POINT,nullptr);
 if(h.h==INVALID_HANDLE_VALUE)error(L"Чтение DLL");
 DWORD size=GetFileSize(h.h,nullptr),n=0;
 expect(size>4096&&size<=8*1024*1024,L"Неизвестный размер DLL.");
 vector<BYTE> bytes(size);
 expect(ReadFile(h.h,bytes.data(),size,&n,nullptr)&&n==size,L"Не удалось прочитать DLL.");
 return bytes;
}
struct Embedded{
 DWORD size=0;const BYTE* data=nullptr;
 Embedded(){
  auto r=FindResourceW(nullptr,MAKEINTRESOURCEW(30),RT_RCDATA);
  if(r){size=SizeofResource(nullptr,r);data=(const BYTE*)LockResource(LoadResource(nullptr,r));}
  expect(data&&size>4096&&data[0]=='M'&&data[1]=='Z',L"Повреждён встроенный эффект.");
 }
 bool matches(const wstring& path)const{
  Handle h;h.h=CreateFileW(path.c_str(),GENERIC_READ,FILE_SHARE_READ|FILE_SHARE_DELETE,nullptr,OPEN_EXISTING,FILE_FLAG_OPEN_REPARSE_POINT,nullptr);
  if(h.h==INVALID_HANDLE_VALUE)error(L"Чтение DLL");
  DWORD n=0;vector<BYTE> buf(size);
  return GetFileSize(h.h,nullptr)==size&&ReadFile(h.h,buf.data(),size,&n,nullptr)&&n==size&&!memcmp(buf.data(),data,n);
 }
 wstring digest()const{return fingerprint(data,size);}
 void write(const wstring& path)const{
  Handle f;f.h=CreateFileW(path.c_str(),GENERIC_WRITE,0,nullptr,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,nullptr);
  if(f.h==INVALID_HANDLE_VALUE)error(L"Создание DLL");
  DWORD n=0;
  if(!WriteFile(f.h,data,size,&n,nullptr)||n!=size||!FlushFileBuffers(f.h)){
   DWORD e=GetLastError();CloseHandle(f.h);f.h=nullptr;DeleteFileW(path.c_str());error(L"Запись DLL",e);
  }
 }
};
bool filePresent(const wstring& path){
 auto attr=GetFileAttributesW(path.c_str());
 if(attr==INVALID_FILE_ATTRIBUTES){
  auto e=GetLastError();
  if(e==ERROR_FILE_NOT_FOUND||e==ERROR_PATH_NOT_FOUND)return false;
  error(L"Проверка пути эффекта",e);
 }
 expect(!(attr&FILE_ATTRIBUTE_REPARSE_POINT),L"Неожиданная ссылка в пути эффекта.");
 return true;
}
void checkImage(Key& j,const wstring& path){
 auto b=readImage(path);
 auto hash=fingerprint(b.data(),DWORD(b.size()));
 expect(priorImage(hash)||hash==Embedded().digest(),L"Неизвестная DLL. Восстанови файлы через исходный установщик.");
 expect(!j.has(L"ImageSHA256")||j.eq(L"ImageSHA256",hash),L"Файл эффекта отличается от установленной версии.");
}
void registerPlugin(const wstring& file,bool legacy){
 auto label=legacy?L"MorphWheels Microphone 0.21":L"MorphWheels Microphone 0.22";
 Key cls,proc,meta;cls.create(com);
 cls.str(L"",label);proc.create(factory);
 proc.str(L"",file);proc.str(L"ThreadingModel",L"Both");
 meta.create(apo);meta.str(L"FriendlyName",label);
 meta.str(L"Copyright",L"MorphAudio");meta.num(L"MajorVersion",0);meta.num(L"MinorVersion",legacy?21:22);
 meta.num(L"Flags",15);meta.num(L"MaxInstances",0xffffffff);
 for(auto v:{L"MinInputConnections",L"MaxInputConnections",L"MinOutputConnections",L"MaxOutputConnections",L"NumAPOInterfaces"})meta.num(v,1);
 meta.str(L"APOInterface0",L"{FD7F2B29-24D0-4B5C-B177-592C39F9CA10}");
}
bool committed(Key& j){return j.has(L"Installed")&&j.get(L"Installed")==1;}
void checkRegistration(){
 Key cls,proc,meta;
 if(cls.open(com))expect(!cls.has(L"")||cls.eq(L"",L"MorphWheels Microphone 0.21")||cls.eq(L"",L"MorphWheels Microphone 0.22"),L"Регистрация COM изменена.");
 if(proc.open(factory)){
  expect(!proc.has(L"")||proc.eq(L"",library()),L"Изменён путь COM. Чужой файл не удалён.");
  expect(!proc.has(L"ThreadingModel")||proc.eq(L"ThreadingModel",L"Both"),L"Регистрация COM изменена.");
 }
 if(meta.open(apo)){
  expect(!meta.has(L"FriendlyName")||meta.eq(L"FriendlyName",L"MorphWheels Microphone 0.21")||meta.eq(L"FriendlyName",L"MorphWheels Microphone 0.22"),L"Регистрация APO изменена.");
  expect(!meta.has(L"APOInterface0")||meta.eq(L"APOInterface0",L"{FD7F2B29-24D0-4B5C-B177-592C39F9CA10}"),L"Интерфейс APO изменён.");
 }
}
void preflightRemoval(Key& j,const wstring& fx){
 expect(!j.has(L"EffectABI")||j.get(L"EffectABI")==trial::abi||j.get(L"EffectABI")==trial::previousABI,L"Для удаления нужна совместимая версия MorphWheels.");
 if(filePresent(directory())&&filePresent(library()))checkImage(j,library());
 checkRegistration();
 Key k;
 if(k.open(fx,KEY_SET_VALUE|KEY_QUERY_VALUE))
  expect(!k.has(effect)||k.eq(effect,classId),L"Привязка входа изменена. Проверь эффект другого производителя.");
}
struct Install {
 bool ours=false;
 void begin(const wstring& id,const wstring& token,Svc& svc,wstring& log,const wstring& account,const Embedded& res=Embedded()){
  expect(admin()&&trial::guidString(id.c_str())&&trial::guidString(token.c_str()),L"Требуются права администратора.");
  auto base=cap+id,fx=base+L"\\FxProperties",file=library();
  expect(exists(base),L"Вход больше не существует.");
  expect(!exists(journal)&&!exists(com)&&!exists(apo)&&GetFileAttributesW(directory().c_str())==INVALID_FILE_ATTRIBUTES,L"Найдены файлы или ключи предыдущего теста. Проверь восстановление.");
  Key k;bool hasFx=k.open(fx,KEY_QUERY_VALUE|KEY_SET_VALUE);
  DWORD mask=hasFx?0:flagsNew;
  if(hasFx)checkEmpty(k);
  if(!hasFx||!k.has(association))mask|=flagsAssoc;
  if(!hasFx||!k.has(modes))mask|=flagsModes;
  log+=hasFx?L"FxProperties доступен. Слот SFX свободен.\r\n":L"FxProperties отсутствует. Проверка штатного доступа.\r\n";
  svc.pre();
  Key j;j.create(journal);
  try{
   j.str(L"Endpoint",id);j.str(L"Token",token);j.num(L"Plans",mask);j.num(L"Cycle",0);
   j.str(L"Account",account);j.str(L"Owner",classId);
   j.num(L"EffectABI",priorImage(res.digest())?trial::previousABI:trial::abi);j.str(L"ImageSHA256",res.digest());j.flush();
  }catch(...){drop(journal);throw;}
  ours=true;
  if(!hasFx)k.create(fx);
  if(!CreateDirectoryW(directory().c_str(),nullptr))error(L"Папка теста");
  res.write(file);
  expect(res.matches(file),L"Проверка встроенной DLL не пройдена.");
  // Do not load from a user-controlled folder or search user DLL paths.
  HMODULE mod=LoadLibraryExW(file.c_str(),nullptr,LOAD_LIBRARY_SEARCH_SYSTEM32);
  if(!mod)error(L"Windows не загрузила DLL в тестовое приложение");
  using Run=int(WINAPI*)();Run fn=nullptr;auto raw=GetProcAddress(mod,"MorphAudioOfflineTest");
  static_assert(sizeof(raw)==sizeof(fn));memcpy(&fn,&raw,sizeof(fn));
  int rc=fn?fn():-1;FreeLibrary(mod);
  expect(rc==0,L"Самопроверка COM не пройдена · "+to_wstring(rc));
  log+=L"DLL · COM без агрегации и с агрегацией · по 100 проверок пройдено.\r\n";
  svc.pauseAura(j,log);
  registerPlugin(file,res.digest()==legacyDigest);
  checkEmpty(k);
  if(mask&flagsAssoc){expect(!k.has(association),L"Свойства входа изменились.");k.str(association,anyNode);}
  if(mask&flagsModes){expect(!k.has(modes),L"Режимы изменились.");k.put(modes,REG_MULTI_SZ,modeText,sizeof(modeText));}
  expect(!k.has(effect),L"Слот стал занят.");
  j.num(L"Plans",mask|flagsBound);j.num(L"Cycle",1);j.flush();
  k.str(effect,classId);k.flush();
  svc.cycle(j,log);
  Key read;expect(read.open(fx)&&read.eq(effect,classId),L"Windows сбросила привязку SFX.");
  log+=L"Эффект MorphWheels зарегистрирован. Служба Windows Audio запущена.\r\n";
 }
};
void rollback(Key& j,Svc& svc,wstring& log){
 wchar_t id[40]={};DWORD n=sizeof(id);
 expect(!RegGetValueW(j.k,nullptr,L"Endpoint",RRF_RT_REG_SZ,nullptr,id,&n)&&trial::guidString(id),L"Неверная запись микрофона.");
 auto fx=cap+id+L"\\FxProperties";auto mask=j.get(L"Plans");
 auto file=library();bool removeEmpty=false;
 // A completed 0.21.1 journal may still contain ResumeAura=1 from days ago.
 // Failures before this transition must leave both the binding and SCM alone.
 preflightRemoval(j,fx);
 if(committed(j)){
  svc.pre();
  if(j.has(L"ResumeAura"))j.num(L"ResumeAura",0);
  j.num(L"Installed",0);j.flush();
 }
 if(j.get(L"Cycle")){
  // A stopped service may be the result of an interrupted previous cycle.
  svc.prepareRollback(j,log);
 }

 {
  Key f;
  if(f.open(fx,KEY_SET_VALUE|KEY_QUERY_VALUE)){
   bool own=f.eq(effect,classId);
   if(own)f.erase(effect);
   if(!f.has(effect)&&!f.has(fxid+L"13")){
    if((mask&flagsModes)&&f.eq(modes,REG_MULTI_SZ,modeText,sizeof(modeText)))f.erase(modes);
    if((mask&flagsAssoc)&&f.eq(association,anyNode)&&!f.has(fxid+L"6")&&!f.has(fxid+L"7")&&!f.has(fxid+L"14")&&!f.has(fxid+L"15"))f.erase(association);
   }
   DWORD sub=0,vals=0;removeEmpty=(mask&flagsNew)&&!RegQueryInfoKeyW(f.k,nullptr,nullptr,nullptr,&sub,nullptr,nullptr,&vals,nullptr,nullptr,nullptr,nullptr)&&!sub&&!vals;
   expect(!f.eq(effect,classId),L"Не снята привязка эффекта.");
  }
 }
 if(removeEmpty){
  // Never delete a key unless it was created by this run and is still empty.
  Key empty;DWORD n=1,v=1;
  if(empty.open(fx)&&!RegQueryInfoKeyW(empty.k,nullptr,nullptr,nullptr,&n,nullptr,nullptr,&v,nullptr,nullptr,nullptr,nullptr)&&!n&&!v)drop(fx);
 }
 if(j.get(L"Cycle")){
  svc.cycle(j,log);
  j.num(L"Cycle",0);j.flush();
 }
 svc.restore(j,log);
 preflightRemoval(j,fx);
 drop(factory);drop(com);drop(apo);
 if(filePresent(directory())){
  if(filePresent(file)){
   checkImage(j,file);
   bool gone=false;
   for(int i=0;i<12&&!gone;i++){gone=DeleteFileW(file.c_str());if(!gone)Sleep(200);}
   if(!gone)error(L"Удаление DLL. Повтори восстановление после перезагрузки.");
  }
  if(!RemoveDirectoryW(directory().c_str()))error(L"Удаление временной папки");
 }
 drop(journal);log+=L"Откат · привязка, регистрация и файлы теста удалены.\r\n";
}
void undo(Svc& svc,wstring& log){
 Key j;if(!j.open(journal,KEY_QUERY_VALUE|KEY_SET_VALUE))return;
 expect(j.eq(L"Owner",classId),L"Журнал не распознан. Восстановление остановлено.");
 try{rollback(j,svc,log);}
 catch(...){
  // A registry or file failure must not prevent a best-effort service restart.
  try{if(!committed(j))svc.restore(j,log);}
  catch(const Problem& e){log+=L"Службы · "+e.message+L"\r\n";}
  catch(...){log+=L"Не удалось проверить состояние служб. Повтори восстановление.\r\n";}
  throw;
 }
}
}
