// SPDX-License-Identifier: MIT
#pragma once
// Used inside setup. No audio or registry data is exchanged through these events.
inline wstring audioSID(){
 alignas(DWORD) BYTE sid[SECURITY_MAX_SID_SIZE]={};
 wchar_t domain[256]{};DWORD n=sizeof(sid),d=256;SID_NAME_USE type;
 if(!LookupAccountNameW(nullptr,L"NT SERVICE\\Audiosrv",sid,&n,domain,&d,&type))return {};
 LPWSTR text=nullptr;
 if(!ConvertSidToStringSidW(sid,&text))return {};
 wstring value=text;LocalFree(text);
 return value.rfind(L"S-1-5-80-",0)==0?value:L"";
}
inline wstring sessionACL(const wstring& sid,bool event){
 const wstring rights=event?L"0x2":L"0x6";
 wstring result=L"D:P(A;;GA;;;SY)(A;;GA;;;BA)";
 for(auto id:{L"LS",L"S-1-5-33",L"RC",sid.c_str()})
  if(*id)result+=L"(A;;"+rights+L";;;"+id+L")";
 return result;
}
struct Probe{
 Handle markers[stages::Count];
 bool available=false;
 ULONGLONG since=0;
 void arm(const wstring& sid,wstring& log){
  FILETIME tm{};GetSystemTimeAsFileTime(&tm);memcpy(&since,&tm,sizeof(tm));
  PSECURITY_DESCRIPTOR sd=nullptr;
  auto acl=sessionACL(sid,true);
  if(!ConvertStringSecurityDescriptorToSecurityDescriptorW(acl.c_str(),SDDL_REVISION_1,&sd,nullptr)){
   log+=L"Метки audiodg · ошибка создания описателя.\r\n";return;
  }
  SECURITY_ATTRIBUTES sa{sizeof(sa),sd,FALSE};
  DWORD err=0;
  for(unsigned i=0;i<stages::Count;i++){
   wchar_t name[96]{};stages::name(i,name);
   SetLastError(0);
   markers[i].h=CreateEventW(&sa,TRUE,FALSE,name);
   DWORD rc=GetLastError();
   if(!markers[i].h||rc==ERROR_ALREADY_EXISTS){err=rc?rc:ERROR_INVALID_HANDLE;break;}
  }
  LocalFree(sd);available=err==0;
  if(err)log+=L"Метки audiodg недоступны · "+code(HRESULT_FROM_WIN32(err))+L"\r\n";
  log+=sid.empty()?L"Сеанс · SID Audiosrv не определён.\r\n":L"Сеанс · SID Audiosrv определён.\r\n";
 }
 stages::Result snapshot(wstring& log)const{
  stages::Result r{};
  if(!available){log+=L"Диагностика вызовов audiodg недоступна.\r\n";return r;}
  wstring line;
  for(unsigned i=0;i<stages::Count;i++){
   auto wait=WaitForSingleObject(markers[i].h,0);
   if(wait==WAIT_FAILED){log+=L"Не удалось прочитать метки audiodg.\r\n";continue;}
   if(wait!=WAIT_OBJECT_0)continue;
   r.flags[i]=true;
   if(!line.empty())line+=L", ";
   line+=stages::labels[i];
  }
  log+=L"audiodg · "+(line.empty()?wstring(L"меток нет"):line)+L"\r\n";
  return r;
 }
 void reset() {
  if(!available)return;
  for(auto& h:markers)if(!ResetEvent(h.h))available=false;
 }
};
struct EventHandle{
 EVT_HANDLE h;
 ~EventHandle(){if(h)EvtClose(h);}
};
struct Integrity{
 bool denied=false,matched=false,incomplete=false;
 DWORD err=0;
 wstring hits;
 void scan(ULONGLONG since){
  EventHandle q{EvtQuery(nullptr,L"Microsoft-Windows-CodeIntegrity/Operational",
   L"*[System[(EventID=3033 or EventID=3077 or EventID=3004 or EventID=3034 or EventID=3076)]]",
   EvtQueryChannelPath|EvtQueryReverseDirection)};
  if(!q.h){err=GetLastError();return;}
  EventHandle ctx{EvtCreateRenderContext(0,nullptr,EvtRenderContextSystem)};
  if(!ctx.h){err=GetLastError();return;}
  for(unsigned i=0;i<128;i++){
   EventHandle event{nullptr};DWORD read=0;
   if(!EvtNext(q.h,1,&event.h,250,0,&read)){
    auto e=GetLastError();if(e!=ERROR_NO_MORE_ITEMS)err=e;
    return;
   }
   DWORD n=0,count=0;
   EvtRender(ctx.h,event.h,EvtRenderEventValues,0,nullptr,&n,&count);
   if(!n||n>1048576){incomplete=true;continue;}
   vector<EVT_VARIANT> vals(n/sizeof(EVT_VARIANT)+1);
   if(!EvtRender(ctx.h,event.h,EvtRenderEventValues,n,vals.data(),&n,&count)||
      count<=EvtSystemTimeCreated||vals[EvtSystemTimeCreated].Type!=EvtVarTypeFileTime||
      vals[EvtSystemEventID].Type!=EvtVarTypeUInt16){incomplete=true;continue;}
   if(vals[EvtSystemTimeCreated].FileTimeVal<since)return;
   auto id=vals[EvtSystemEventID].UInt16Val;
   n=0;EvtRender(nullptr,event.h,EvtRenderEventXml,0,nullptr,&n,&count);
   if(!n||n>1048576){incomplete=true;continue;}
   vector<wchar_t> xml(n/2+2);
   if(!EvtRender(nullptr,event.h,EvtRenderEventXml,n,xml.data(),&n,&count)){incomplete=true;continue;}
   if(!StrStrIW(xml.data(),L"\\MorphWheels Mic Check 04\\MorphWheelsCheck.dll"))continue;
   bool graph=StrStrIW(xml.data(),L"\\audiodg.exe")!=nullptr;
   bool enforced=id==3033||id==3077;
   matched=true;denied|=graph&&enforced;
   wstring message=to_wstring(id)+(graph?L" audiodg":L" процесс не подтверждён")+
       (enforced?L" · отказ":id==3004?L" · проверка подписи":L" · аудит");
   if(hits.find(message)==wstring::npos){if(!hits.empty())hits+=L", ";hits+=message;}
  }
  incomplete=true;
 }
 void report(wstring& log)const{
  wstring state=hits;
  if(err)state+=L" чтение недоступно "+code(HRESULT_FROM_WIN32(err));
  if(incomplete)state+=L" обзор неполный";
  if(state.empty())state=L"записей о DLL за время теста не найдено";
  log+=L"Code Integrity · "+state+L"\r\n";
 }
};
