// Mock only the Windows SCM APIs. Production service sequencing is compiled into this test.
using LPCWSTR=const wchar_t*;
using SC_HANDLE=const wchar_t*;
using BYTE=unsigned char;
constexpr int SC_MANAGER_CONNECT=1,SERVICE_QUERY_STATUS=2,SERVICE_QUERY_CONFIG=4,
 SERVICE_ENUMERATE_DEPENDENTS=8,SERVICE_START=16,SERVICE_STOP=32,SERVICE_CONTROL_STOP=1,
 SERVICE_STOPPED=1,SERVICE_STOP_PENDING=3,SERVICE_RUNNING=4,SERVICE_START_PENDING=2,
 SERVICE_ACCEPT_STOP=1,SERVICE_DISABLED=4,SERVICE_ACTIVE=1,
 ERROR_INSUFFICIENT_BUFFER=122,ERROR_MORE_DATA=234,ERROR_SERVICE_NOT_ACTIVE=1062,ERROR_SERVICE_ALREADY_RUNNING=1056;
#define _wcsicmp wcscasecmp
struct SERVICE_STATUS {DWORD dwCurrentState,dwControlsAccepted,dwWin32ExitCode;};
struct ENUM_SERVICE_STATUSW {LPCWSTR lpServiceName,lpDisplayName;};
struct QUERY_SERVICE_CONFIGW {DWORD dwStartType;};
struct Problem{wstring message;};
DWORD lastError=0;
int scenario=0,rgbStops=0,rgbStarts=0,audioStops=0;
bool lighting,spontaneous;
unsigned long long clockMs=0;
DWORD GetLastError(){return lastError;}
unsigned long long GetTickCount64(){return clockMs;}
void Sleep(int t){clockMs+=t;}
[[noreturn]] void error(const wstring&,DWORD){throw 3;}
SC_HANDLE OpenSCManagerW(void*,void*,int){return L"scm";}
SC_HANDLE OpenServiceW(SC_HANDLE,LPCWSTR name,DWORD){assert(wstring(name)==L"Audiosrv"||wstring(name)==L"LightingService");return name;}
void CloseServiceHandle(SC_HANDLE){}
bool GetServiceDisplayNameW(SC_HANDLE,LPCWSTR,wchar_t* b,DWORD*){
 wcscpy(b,scenario==12?L"Different":L"ASUS AURA SYNC lighting service");return true;
}
bool sound(SC_HANDLE h){return wstring(h)==L"Audiosrv";}
bool EnumDependentServicesW(SC_HANDLE h,DWORD,ENUM_SERVICE_STATUSW* rows,DWORD size,DWORD* bytes,DWORD* n){
 vector<ENUM_SERVICE_STATUSW> v;
 if(sound(h)&&lighting)v.push_back({scenario==11?L"FakeLighting":L"LightingService",L"ASUS AURA SYNC lighting service"});
 if((sound(h)&&scenario==8)||(!sound(h)&&scenario==9))v.push_back({L"TestOtherService",L"Other"});
 *n=0;*bytes=DWORD(v.size()*sizeof(ENUM_SERVICE_STATUSW));
 if(size<*bytes){lastError=ERROR_MORE_DATA;return false;}
 for(auto& row:v)rows[(*n)++]=row;
 return true;
}
bool QueryServiceStatus(SC_HANDLE h,SERVICE_STATUS* s){
 s->dwCurrentState=(sound(h)?audio:lighting)?SERVICE_RUNNING:SERVICE_STOPPED;
 s->dwControlsAccepted=(!sound(h)&&scenario==10)?0:SERVICE_ACCEPT_STOP;
 s->dwWin32ExitCode=0;return true;
}
bool QueryServiceConfigW(SC_HANDLE h,QUERY_SERVICE_CONFIGW* v,DWORD,DWORD* len){
 *len=sizeof(*v);if(!v){lastError=ERROR_INSUFFICIENT_BUFFER;return false;}
 v->dwStartType=(!sound(h)&&scenario==13)?SERVICE_DISABLED:2;
 return true;
}
bool ControlService(SC_HANDLE h,int code,SERVICE_STATUS*){
 assert(code==SERVICE_CONTROL_STOP);
 point();
 if(sound(h)){assert(!lighting&&audio);audio=false;audioStops++;}
 else{assert(lighting);lighting=false;rgbStops++;}
 point();
 return true;
}
bool StartServiceW(SC_HANDLE h,int,void*){
 point();
 if(sound(h)){audio=true;if(spontaneous&&audioStops==1)lighting=true;}
 else{assert(audio);lighting=true;rgbStarts++;}
 point();
 return true;
}
