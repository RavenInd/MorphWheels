// SPDX-License-Identifier: MIT
#pragma once
#ifdef _WIN32
#include <tlhelp32.h>
#else
#include <atomic>
#endif

namespace trial {
// One installed capture profile per machine. Hold a non-inherited handle
// from before queue inspection until AFTER Grant has revoked the tag.
// Test object existence, not mutex ownership (which would allow recursion).
class WriterLease {
#ifdef _WIN32
 HANDLE handle=nullptr;
#else
 // Platform-neutral mixer tests run several producers in one process.
 inline static std::atomic_flag taken=ATOMIC_FLAG_INIT;
 bool held=false;
#endif
public:
 WriterLease()=default;
 WriterLease(const WriterLease&)=delete;
 WriterLease& operator=(const WriterLease&)=delete;
 bool acquire(){
#ifdef _WIN32
  if(handle)return false;
  SetLastError(ERROR_SUCCESS);
  auto h=CreateMutexW(nullptr,FALSE,L"Global\\MorphWheels.Mic21.QueueWriter");
  if(!h)return false;
  if(GetLastError()==ERROR_ALREADY_EXISTS){CloseHandle(h);return false;}
  handle=h;
#else
  if(taken.test_and_set())return false;
  held=true;
#endif
  return true;
 }
 // D12-D16 helpers do not participate in the lease. On an unexpected
 // reservation, refuse recovery if another packaged helper may own it.
 // The normal path never enumerates processes. No names or PIDs are logged.
 bool canRecover()const{
#ifdef _WIN32
  if(!handle)return false;
  auto snapshot=CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS,0);
  if(snapshot==INVALID_HANDLE_VALUE)return false;
  PROCESSENTRY32W p{};p.dwSize=sizeof(p);
  bool self=false,other=false;
  for(BOOL ok=Process32FirstW(snapshot,&p);ok;ok=Process32NextW(snapshot,&p)){
   if(p.th32ProcessID==GetCurrentProcessId())self=true;
   else if(!_wcsicmp(p.szExeFile,L"MorphSession.exe")){other=true;break;}
  }
  const bool complete=self&&!other&&GetLastError()==ERROR_NO_MORE_FILES;
  CloseHandle(snapshot);
  return complete;
#else
  return held;
#endif
 }
 ~WriterLease(){
#ifdef _WIN32
  if(handle)CloseHandle(handle);
#else
  if(held)taken.clear();
#endif
 }
};
}
