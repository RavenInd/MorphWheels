// SPDX-License-Identifier: MIT
// Exercise the real APO mapping against Win32 stand-ins on the build machine.
#include <cassert>
#include <cstdio>
#include <cstring>
#include <cwctype>
#include <set>
#include <string>
#include "../stages.hpp"
using GUID=unsigned;
using HANDLE=void*;
using UINT32=unsigned;
using DWORD=unsigned;
enum{HKEY_LOCAL_MACHINE=1,RRF_RT_REG_SZ=2,RRF_SUBKEY_WOW6464KEY=4,ERROR_SUCCESS=0,
 ERROR_ACCESS_DENIED=5,ERROR_FILE_NOT_FOUND=2,FILE_MAP_READ=4,FILE_MAP_WRITE=2,FALSE=0};
#include "../link.hpp"
#define FAILED(h) ((h)<0)
static const wchar_t guid[]=L"{01234567-89AB-CDEF-0123-456789ABCDEF}";
enum Scenario {Good,NoKey,DeniedKey,Malformed,Denied,BadACL,MalformedSID,NoView,WrongABI,WrongGUID,
 NoLock,Duplicate,Disarmed,Total};
int scenario=0,handles=0,views=0,pinned=0;
trial::Link data{};
stages::Result result{};
void traceStep(stages::Step s){result.flags[s]=true;}
#define _wcsicmp wcscasecmp
using PSECURITY_DESCRIPTOR=void*;
constexpr int SDDL_REVISION_1=1,PAGE_READWRITE=4,ERROR_ALREADY_EXISTS=183;
#define INVALID_HANDLE_VALUE nullptr
struct SECURITY_ATTRIBUTES{size_t size;void* sd;int inherit;};
int RegGetValueW(int,const wchar_t*,const wchar_t* key,int access,void*,wchar_t* token,DWORD* bytes){
 assert(access==(RRF_RT_REG_SZ|RRF_SUBKEY_WOW6464KEY)&&*bytes>=sizeof(guid));
 if(scenario==NoKey)return ERROR_FILE_NOT_FOUND;
 if(scenario==DeniedKey)return ERROR_ACCESS_DENIED;
 if(!wcscmp(key,L"Account"))wcscpy(token,scenario==MalformedSID?L"S-1-5-21-1)(A;;GA;;;WD":L"S-1-5-21-111-222-333-1001");
 else if(!wcscmp(key,L"Endpoint")&&scenario==WrongGUID)wcscpy(token,L"{11234567-89AB-CDEF-0123-456789ABCDEF}");
 else wcscpy(token,scenario==Malformed?L"oops":guid);
 return 0;
}
bool ConvertStringSecurityDescriptorToSecurityDescriptorW(const wchar_t* acl,int,void** sd,void*){
 assert(wcsstr(acl,L"(A;;0x6;;;S-1-5-21-111-222-333-1001)")&&!wcsstr(acl,L";;;WD)")&&!wcsstr(acl,L";;;AU)"));
 *sd=&data;return scenario!=BadACL;
}
void SetLastError(DWORD){}
void LocalFree(void* p){assert(p==&data);}
HANDLE CreateFileMappingW(void*,SECURITY_ATTRIBUTES* a,int mode,int,size_t size,const wchar_t* name){
 assert(a->sd==&data&&!a->inherit&&mode==PAGE_READWRITE&&size==sizeof(data));
 assert(std::wstring(name)==std::wstring(trial::prefix)+guid);
 if(scenario==Denied)return nullptr;
 handles++;return &data;
}
DWORD GetLastError(){return scenario==WrongABI||handles>1?ERROR_ALREADY_EXISTS:0;}
void* MapViewOfFile(HANDLE h,int,int,int,size_t n){
 assert(h==&data&&n==sizeof(data));
 if(scenario==NoView)return nullptr;
 views++;return &data;
}
int CLSIDFromString(const wchar_t*,GUID* p){*p=scenario==WrongGUID?3:2;return 0;}
bool VirtualLock(void*,size_t){if(scenario==NoLock)return false;pinned++;return true;}
void VirtualUnlock(void*,size_t){pinned--;}
void UnmapViewOfFile(void*){views--;}
void CloseHandle(HANDLE){handles--;}
#include "../mapping.hpp"
int main(){
 std::set<std::wstring> names;
 for(unsigned i=0;i<stages::Count;i++){
  wchar_t s[96]{};stages::name(i,s);assert(wcslen(s)<95&&wcslen(s)>45&&names.emplace(s).second);
  stages::Result r{};r.flags[i]=true;
  assert(stages::labels[i]&&r.seen()&&r.canRetry()==(i==stages::Discovery));
 }
 assert(result.canRetry()&&!result.seen());
 {
  stages::Result aggregated{};
  for(auto x:{stages::Factory,stages::FactoryOK,stages::Instance,stages::Aggregated,stages::Created,stages::Init,stages::Discovery})
   aggregated.flags[x]=true;
  assert(aggregated.canRetry());
  aggregated.flags[stages::Stream]=true;assert(!aggregated.canRetry());
  aggregated.flags[stages::Stream]=false;
  aggregated.flags[stages::BadOuterIID]=true;assert(!aggregated.canRetry());
 }
 for(scenario=0;scenario<Total;scenario++){
  result={};
  data.version=scenario==WrongABI?0:trial::abi;data.endpoint=2;
  data.locks=0;data.blocks=0;data.fail=0;data.instances=0;data.ring.signature=0;
  {
   Mapping active;active.open(guid,48000);Mapping second;
   if(scenario==Duplicate)second.open(guid,48000);
   if(scenario==Disarmed)data.version=0;
   if(scenario==Good){
    assert(result.flags[stages::Connected]&&active.ready()==&data.ring&&data.blocks==1&&data.ring.rate==48000);
   }else assert(!active.ready()&&!second.ready()&&!data.blocks);
   if(scenario==Duplicate){
    assert(data.instances==2&&data.locks==2);
    second.close();
    assert(active.ready()==&data.ring&&data.instances==1);
   }
   if(scenario>=NoKey&&scenario<=NoLock)assert(!data.locks&&!data.instances&&!active.p);
  }
  assert(!data.instances&&!pinned&&!views&&!handles&&!data.ring.signature.load());
 }
 std::printf("PASS diagnostics: %u independent marker names and %d simulated APO mapping cases\n",stages::Count,Total);
 return 0;
}
