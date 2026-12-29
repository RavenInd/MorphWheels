// SPDX-License-Identifier: MIT
#pragma once
#include "system.hpp"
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
struct Embedded{
 DWORD size=0;const BYTE* data=nullptr;
 Embedded(){
  auto r=FindResourceW(nullptr,MAKEINTRESOURCEW(30),RT_RCDATA);
  if(r){size=SizeofResource(nullptr,r);data=(const BYTE*)LockResource(LoadResource(nullptr,r));}
  expect(data&&size>4096&&data[0]=='M'&&data[1]=='Z',L"Повреждён встроенный эффект.");
 }
 bool matches(const wstring& path){
  Handle h;h.h=CreateFileW(path.c_str(),GENERIC_READ,FILE_SHARE_READ|FILE_SHARE_DELETE,nullptr,OPEN_EXISTING,FILE_FLAG_OPEN_REPARSE_POINT,nullptr);
  if(h.h==INVALID_HANDLE_VALUE)error(L"Чтение DLL");
  DWORD n=0;vector<BYTE> buf(size);
  return GetFileSize(h.h,nullptr)==size&&ReadFile(h.h,buf.data(),size,&n,nullptr)&&n==size&&!memcmp(buf.data(),data,n);
 }
 void write(const wstring& path){
  Handle f;f.h=CreateFileW(path.c_str(),GENERIC_WRITE,0,nullptr,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,nullptr);
  if(f.h==INVALID_HANDLE_VALUE)error(L"Создание DLL");
  DWORD n=0;
  if(!WriteFile(f.h,data,size,&n,nullptr)||n!=size||!FlushFileBuffers(f.h)){
   DWORD e=GetLastError();CloseHandle(f.h);f.h=nullptr;DeleteFileW(path.c_str());error(L"Запись DLL",e);
  }
 }
};
void registerPlugin(const wstring& file){
 Key cls,proc,meta;cls.create(com);
 cls.str(L"",L"MorphWheels Microphone 0.21");proc.create(factory);
 proc.str(L"",file);proc.str(L"ThreadingModel",L"Both");
 meta.create(apo);meta.str(L"FriendlyName",L"MorphWheels Microphone 0.21");
 meta.str(L"Copyright",L"MorphAudio");meta.num(L"MajorVersion",0);meta.num(L"MinorVersion",21);
 meta.num(L"Flags",15);meta.num(L"MaxInstances",0xffffffff);
 for(auto v:{L"MinInputConnections",L"MaxInputConnections",L"MinOutputConnections",L"MaxOutputConnections",L"NumAPOInterfaces"})meta.num(v,1);
 meta.str(L"APOInterface0",L"{FD7F2B29-24D0-4B5C-B177-592C39F9CA10}");
}
struct Install {
 bool ours=false;
 void begin(const wstring& id,const wstring& token,Svc& svc,wstring& log,const wstring& account){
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
   j.str(L"Account",account);j.str(L"Owner",classId);j.flush();
  }catch(...){drop(journal);throw;}
  ours=true;
  if(!hasFx)k.create(fx);
  if(!CreateDirectoryW(directory().c_str(),nullptr))error(L"Папка теста");
  Embedded res;res.write(file);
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
  registerPlugin(file);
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
 Key proc;
 if(proc.open(factory))expect(!proc.has(L"")||proc.eq(L"",file),L"Внешнее изменение COM. Чужой файл не удалён.");
 drop(factory);drop(com);drop(apo);
 DWORD attr=GetFileAttributesW(directory().c_str());
 if(attr!=INVALID_FILE_ATTRIBUTES){
  expect(!(attr&FILE_ATTRIBUTE_REPARSE_POINT),L"Неожиданная ссылка в пути DLL.");
  if(GetFileAttributesW(file.c_str())!=INVALID_FILE_ATTRIBUTES){
   expect(Embedded().matches(file),L"Файл отличается от версии теста. Удаление отменено.");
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
  try{svc.restore(j,log);}
  catch(const Problem& e){log+=L"Службы · "+e.message+L"\r\n";}
  catch(...){log+=L"Не удалось проверить состояние служб. Повтори восстановление.\r\n";}
  throw;
 }
}
}
