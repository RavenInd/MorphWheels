// SPDX-License-Identifier: MIT
#define NOMINMAX
#include <windows.h>
#include <cwchar>
#include <cerrno>
#include "morphaudio/producer.hpp"
#include "session.hpp"
namespace {
DWORD parsePid(const wchar_t* input){
 if(!input || !*input || wcsspn(input, L"0123456789") != wcslen(input))return 0;
 errno=0;
 unsigned long pid=wcstoul(input,nullptr,10);
 return errno==ERANGE ? 0 : pid;
}
}
int wmain(int argc,wchar_t** argv){
 if(argc==2&&!wcscmp(argv[1],L"--offline-test")){
  wchar_t path[32768];
  DWORD size=GetModuleFileNameW(nullptr,path,32768);
  if(!size||size>=32768)return 11;
  wchar_t* sep=wcsrchr(path,L'\\');
  if(!sep||sep-path>32730)return 11;
  wcscpy(sep+1,L"MorphAudioCapture.dll");
  HMODULE dll=LoadLibraryExW(path,nullptr,LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|LOAD_LIBRARY_SEARCH_SYSTEM32);
  if(!dll)return 12;
  using Run=int(__stdcall*)();
  auto fn=GetProcAddress(dll,"MorphAudioOfflineTest");
  Run run=nullptr;static_assert(sizeof(fn)==sizeof(run));memcpy(&run,&fn,sizeof(run));
  int rc=run?run():13;
  FreeLibrary(dll);return rc;
 }
 if(argc==3&&!wcscmp(argv[1],L"--probe")){
  if(FAILED(CoInitializeEx(nullptr,COINIT_MULTITHREADED)))return 2;
  int rc=inspectCapture(parsePid(argv[2]));
  CoUninitialize();return rc;
 }
 if(argc!=3||wcslen(argv[1])!=38)return 2;
 const DWORD pid=parsePid(argv[2]);
 if(!pid)return 2;
 GUID id{};wchar_t guid[40],name[96];
 if(FAILED(CLSIDFromString(argv[1],&id))||!StringFromGUID2(id,guid,40))return 2;
 swprintf(name,96,L"Global\\MorphAudio.Mic.1.%ls",guid);
 // No output or microphone handles are opened by this process.
 std::vector<ma::s16> raw;
 auto h=GetStdHandle(STD_INPUT_HANDLE);
 if(h==INVALID_HANDLE_VALUE||GetFileType(h)!=FILE_TYPE_PIPE)return 2;
 DWORD got=0;
 unsigned char data[4096];int lo=-1;
 for(;;){
  if(!ReadFile(h,data,sizeof(data),&got,nullptr)){
   if(GetLastError()==ERROR_BROKEN_PIPE)break;
   return 2;
  }
  if(!got)break;
  for(DWORD i=0;i<got;i++){
   if(lo<0){lo=data[i];continue;}
   if(raw.size()>=480000)return 2;
   raw.push_back(ma::s16(lo|(int(data[i])<<8)));lo=-1;
  }
 }
 if(lo>=0||raw.empty())return 2;
 if(FAILED(CoInitializeEx(nullptr,COINIT_MULTITHREADED)))return 2;
 struct ComCleanup{~ComCleanup(){CoUninitialize();}} cleanup;
 if(!exclusiveCapture(pid,guid))return 6;
 // Only one sender may change the queue state at a time, across sessions.
 std::wstring lockName=std::wstring(name)+L".Writer";
 HANDLE writer=CreateMutexW(nullptr,FALSE,lockName.c_str());
 if(!writer)return 7;
 DWORD acquired=WaitForSingleObject(writer,0);
 if(acquired!=WAIT_OBJECT_0 && acquired!=WAIT_ABANDONED){CloseHandle(writer);return 7;}
 struct Unlock{HANDLE h;~Unlock(){ReleaseMutex(h);CloseHandle(h);}} unlock{writer};
 HANDLE map=OpenFileMappingW(FILE_MAP_READ|FILE_MAP_WRITE,FALSE,name);
 if(!map)return 3;
 auto ptr=static_cast<ma::Shared*>(MapViewOfFile(map,FILE_MAP_READ|FILE_MAP_WRITE,0,0,sizeof(ma::Shared)));
 ULONGLONG deadline=GetTickCount64()+75;
 bool denied=false;
 auto alive=[&]{
  if(GetTickCount64()>=deadline){
   denied=!exclusiveCapture(pid,guid);
   deadline=GetTickCount64()+75;
  }
  return !denied;
 };
 int code=ptr?ma::publish(*ptr,raw,alive):3;
 if(denied)code=6;
 if(ptr)UnmapViewOfFile(ptr);
 CloseHandle(map);
 return code;
}
