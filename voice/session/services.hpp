// SPDX-License-Identifier: MIT
#pragma once
// Inside namespace setup. Only the two hard-coded SCM names below can be
// controlled. The recovery journal contains booleans, never service names.
struct Svc {
 static constexpr LPCWSTR rgbName=L"LightingService";
 static constexpr LPCWSTR rgbDisplay=L"ASUS AURA SYNC lighting service";
 static constexpr DWORD rights=SERVICE_QUERY_STATUS|SERVICE_QUERY_CONFIG|SERVICE_ENUMERATE_DEPENDENTS|SERVICE_START|SERVICE_STOP;
 SC_HANDLE scm=nullptr,audio=nullptr,rgb=nullptr;
 bool approved=false;
 explicit Svc(bool consent=false):approved(consent){
  scm=OpenSCManagerW(nullptr,nullptr,SC_MANAGER_CONNECT);
  if(scm)audio=OpenServiceW(scm,L"Audiosrv",rights);
 }
 Svc(const Svc&)=delete;
 ~Svc(){if(rgb)CloseServiceHandle(rgb);if(audio)CloseServiceHandle(audio);if(scm)CloseServiceHandle(scm);}
 struct Dependency{wstring name,display;bool isAura()const{
  return !_wcsicmp(name.c_str(),rgbName)&&!_wcsicmp(display.c_str(),rgbDisplay);
 }};
 static vector<Dependency> active(SC_HANDLE h){
  expect(h!=nullptr,L"Нет доступа к диспетчеру служб Windows.");
  vector<BYTE> buf;DWORD bytes=0,n=0;
  for(int attempt=0;attempt<4;attempt++){
   auto rows=buf.empty()?nullptr:reinterpret_cast<ENUM_SERVICE_STATUSW*>(buf.data());
   if(EnumDependentServicesW(h,SERVICE_ACTIVE,rows,DWORD(buf.size()),&bytes,&n)){
    vector<Dependency> result;
    for(DWORD i=0;i<n;i++)result.push_back({rows[i].lpServiceName,rows[i].lpDisplayName});
    return result;
   }
   DWORD e=GetLastError();
   if(e!=ERROR_MORE_DATA||bytes==0||bytes>512*1024)error(L"Список зависимых служб",e);
   buf.resize(bytes);
  }
  throw Problem{L"Состояние служб меняется. Повтори тест через несколько секунд."};
 }
 static SERVICE_STATUS query(SC_HANDLE h,const wstring& name){
  SERVICE_STATUS status{};
  if(!h||!QueryServiceStatus(h,&status))error(L"Проверка службы "+name);
  return status;
 }
 static void canCycle(SC_HANDLE h,const wstring& title){
  auto state=query(h,title);
  expect(state.dwCurrentState==SERVICE_RUNNING,L"Служба не в состоянии Running · "+title);
  expect((state.dwControlsAccepted&SERVICE_ACCEPT_STOP)!=0,L"Служба не разрешает остановку · "+title);
  DWORD len=0;
  if(QueryServiceConfigW(h,nullptr,0,&len)||GetLastError()!=ERROR_INSUFFICIENT_BUFFER||!len||len>65536)
    error(L"Параметры службы "+title);
  vector<BYTE> bytes(len);
  auto cfg=reinterpret_cast<QUERY_SERVICE_CONFIGW*>(bytes.data());
  if(!QueryServiceConfigW(h,cfg,DWORD(bytes.size()),&len))error(L"Настройки запуска "+title);
  expect(cfg->dwStartType!=SERVICE_DISABLED,L"Повторный запуск запрещён · "+title);
 }
 void openAura(){
  if(rgb)return;
  if(!scm)throw Problem{L"Диспетчер служб Windows недоступен."};
  rgb=OpenServiceW(scm,rgbName,rights);
  if(!rgb)error(L"Доступ к службе ASUS AURA SYNC");
  wchar_t display[512]={};DWORD size=512;
  if(!GetServiceDisplayNameW(scm,rgbName,display,&size)||_wcsicmp(display,rgbDisplay)){
   CloseServiceHandle(rgb);rgb=nullptr;
   throw Problem{L"Название LightingService не совпадает с ASUS AURA SYNC. Управление отменено."};
  }
 }
 static void wait(SC_HANDLE h,DWORD want,const wstring& name){
  auto start=GetTickCount64();
  for(;;){
   auto s=query(h,name);if(s.dwCurrentState==want)return;
   if(want==SERVICE_RUNNING&&s.dwCurrentState==SERVICE_STOPPED&&s.dwWin32ExitCode!=0)
    error(L"Сбой запуска "+name,s.dwWin32ExitCode);
   if(GetTickCount64()-start>=20000)throw Problem{L"Истекло время ожидания · "+name};
   Sleep(140);
  }
 }
 static void stop(SC_HANDLE h,const wstring& name){
  SERVICE_STATUS state{};
  if(!ControlService(h,SERVICE_CONTROL_STOP,&state)){
   auto e=GetLastError();
   if(e!=ERROR_SERVICE_NOT_ACTIVE)error(L"Остановка "+name,e);
  }
  wait(h,SERVICE_STOPPED,name);
 }
 static void start(SC_HANDLE h,const wstring& name){
  auto state=query(h,name).dwCurrentState;
  if(state==SERVICE_STOP_PENDING){wait(h,SERVICE_STOPPED,name);state=SERVICE_STOPPED;}
  if(state==SERVICE_STOPPED&&!StartServiceW(h,0,nullptr)){
   auto e=GetLastError();
   if(e!=ERROR_SERVICE_ALREADY_RUNNING)error(L"Запуск "+name,e);
  }
  wait(h,SERVICE_RUNNING,name);
 }
 bool needsAura()const{
  for(const auto& d:active(audio))if(d.isAura())return true;
  return false;
 }
 bool inspect(bool allowed){
  wstring unknown;bool found=false;
  for(const auto& d:active(audio)){
   if(d.isAura())found=true;
   else unknown+=L" «"+d.display+L"» ("+d.name+L")";
  }
  expect(unknown.empty(),L"Обнаружены другие зависимости Windows Audio. Они не остановлены."+unknown);
  if(!found)return false;
  expect(allowed&&approved,L"Для временной остановки ASUS AURA SYNC нужно подтверждение. Повтори тест.");
  openAura();
  canCycle(rgb,L"ASUS AURA SYNC");
  expect(active(rgb).empty(),L"От ASUS AURA SYNC зависят другие активные службы. Остановка отменена.");
  return true;
 }
 void pre(){
  canCycle(audio,L"Windows Audio");
  inspect(approved);
 }
 template<class Journal> void pauseAura(Journal& j,wstring& log){
  if(!inspect(approved))return;
  // Persist the original running state before the stop request.
  j.num(L"ResumeAura",1);j.flush();
  stop(rgb,L"ASUS AURA SYNC");
  log+=L"ASUS AURA SYNC · временно остановлена по подтверждению.\r\n";
 }
 void resume(){start(audio,L"Windows Audio");}
 template<class Journal> void prepareRollback(Journal& j,wstring& log){
  // Only an in-progress operation can reach here with Windows Audio stopped.
  if(query(audio,L"Windows Audio").dwCurrentState!=SERVICE_RUNNING)resume();
  pre();
  pauseAura(j,log);
 }
 template<class Journal> void cycle(Journal& j,wstring& log){
  auto state=query(audio,L"Windows Audio").dwCurrentState;
  if(state==SERVICE_START_PENDING){wait(audio,SERVICE_RUNNING,L"Windows Audio");state=SERVICE_RUNNING;}
  if(state==SERVICE_RUNNING){
   // A vendor utility may have restarted the lighting service meanwhile.
   if(inspect(j.has(L"ResumeAura")&&j.get(L"ResumeAura")==1)){
    stop(rgb,L"ASUS AURA SYNC");log+=L"ASUS AURA SYNC · повторная остановка после автозапуска.\r\n";
   }
   stop(audio,L"Windows Audio");
  }
  resume();Sleep(420);
 }
 template<class Journal> void restore(Journal& j,wstring& log){
  const bool needed=j.has(L"ResumeAura")&&j.get(L"ResumeAura")==1;
  if(j.get(L"Cycle")||needed)resume();
  if(!needed)return;
  openAura();start(rgb,L"ASUS AURA SYNC");
  log+=L"ASUS AURA SYNC · работа службы подтверждена.\r\n";
  // The short-lived service obligation ends here, independently of the SFX.
  j.num(L"ResumeAura",0);j.flush();
 }
};
