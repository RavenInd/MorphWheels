// SPDX-License-Identifier: MIT
#pragma once
#include "../session/system.hpp"
#include "../session/game_logic.hpp"
#include "../session/box.hpp"
#include "measure.hpp"
using namespace setup;
#include "../session/watch.hpp"
#include "../session/transfer.hpp"
namespace iso {
using Ticks=long long;
inline Ticks now(){
 LARGE_INTEGER t,f;
 QueryPerformanceCounter(&t);QueryPerformanceFrequency(&f);
 return t.QuadPart/f.QuadPart*10000000+(t.QuadPart%f.QuadPart)*10000000/f.QuadPart;
}
constexpr Ticks ms=10000;
struct ClockResolution{
 bool active=timeBeginPeriod(1)==TIMERR_NOERROR;
 ~ClockResolution(){if(active)timeEndPeriod(1);}
};
struct Stats{
 Matches hits;
 unsigned rate=0,channels=0,frames=0,packets=0,silent=0,nonzero=0,lost=0,badTime=0;
 bool comm=false;
 Ticks request=0,start=0,first=0,last=0;
 bool valid()const{
  return packets>=5&&frames>=rate/10&&silent<packets&&nonzero&&!lost&&!badTime&&first&&last>first&&
         first>=start-100*ms&&first<=start+100*ms;
 }
};
// Only synchronization, endpoint identity and aggregate numbers cross
// the process boundary. PCM stays private to each receiver.
struct Channel{
 ma::Word ready,begin,opened,stop,done,failed;
 wchar_t id[40]{},errorText[256]{};
 bool comm=false,pulses=false;
 Stats stats;
};
struct Samples{
 sig::Audio data;
 ~Samples(){if(!data.empty())SecureZeroMemory(data.data(),data.size()*sizeof(float));}
};
void capture(Channel& c,HANDLE parent){
 try{
  Apartment apartment;
  ClockResolution resolution;
  const auto d=chosenInput(c.id);
  auto en=enumerator();
  auto running=[&]{return !c.stop.load()&&(!parent||WaitForSingleObject(parent,0)==WAIT_TIMEOUT);};
  auto deadline=now()+7000*ms;
  c.ready=1;
  while(running()&&!c.begin.load()&&now()<deadline)Sleep(1);
  if(!running()){c.done=1;return;}
  expect(c.begin.load()!=0,L"Истекло время ожидания второго входа.");
  Samples samples;
  auto& r=c.stats;
  {
   wstring log;
   r.request=now();
   Stream stream(en.Get(),d,log,c.comm);
   const auto fmt=stream.fmt;
   r.rate=fmt.rate;r.channels=fmt.channels;r.comm=stream.voiceMode;
   expect(fmt.rate>=32000&&fmt.rate<=192000,L"Для анализа нужен формат 32–192 кГц.");
   samples.data.reserve(fmt.rate*6);
   ComPtr<IAudioCaptureClient> client;
   check(stream.client->GetService(IID_PPV_ARGS(client.GetAddressOf())),L"Получение пакетов WASAPI");
   stream.start();
   r.start=now();c.opened=1;
   UINT64 expected=0;
   for(;;){
    expect(now()<deadline,L"Превышено время записи теста.");
    UINT32 n=0;
    check(client->GetNextPacketSize(&n),L"Размер пакета");
    if(!n){
     if(!running())break;
     Sleep(2);continue;
    }
    BYTE* raw=nullptr;DWORD flags=0;UINT64 pos=0,stamp=0;
    auto hr=client->GetBuffer(&raw,&n,&flags,&pos,&stamp);
    if(hr==AUDCLNT_S_BUFFER_EMPTY)continue;
    check(hr,L"Чтение пакета");
    bool quiet=(flags&AUDCLNT_BUFFERFLAGS_SILENT)!=0;
    if((!raw&&!quiet)||!n||n>stream.capacity||samples.data.size()+n>fmt.rate*6){
     client->ReleaseBuffer(n);throw Problem{L"Недопустимый размер пакета."};
    }
    if(r.packets&&(pos!=expected||(flags&AUDCLNT_BUFFERFLAGS_DATA_DISCONTINUITY)))++r.lost;
    if(!stamp||(flags&AUDCLNT_BUFFERFLAGS_TIMESTAMP_ERROR))++r.badTime;
    if(!r.packets)r.first=Ticks(stamp);
    else if(std::abs(Ticks(stamp)-r.last)>5*ms)++r.badTime;
    expected=pos+n;r.last=Ticks(stamp)+Ticks(n)*10000000/r.rate;
    ++r.packets;r.frames+=n;r.silent+=quiet;
    for(UINT32 i=0;i<n;++i){
     double sum=0;
     if(!quiet)for(unsigned j=0;j<fmt.channels;++j)sum+=fmt.read(raw+(i*fmt.channels+j)*fmt.bytes);
     if(std::abs(sum)>1e-8)++r.nonzero;
     samples.data.push_back(float(sum/fmt.channels));
    }
    check(client->ReleaseBuffer(n),L"Завершение пакета");
   }
   stream.verifyVolume();
  }
  r.hits=detect(samples.data,r.rate,c.pulses);
 }catch(const Problem& e){
  wcsncpy(c.errorText,e.message.c_str(),255);c.failed=1;
 }catch(...){c.failed=1;}
 c.done=1;
}
wstring imagePath(){
 wchar_t path[32768]{};
 auto len=GetModuleFileNameW(nullptr,path,32768);
 expect(len&&len<32768,L"Путь теста не найден.");
 return path;
}
struct View{
 Channel* c=nullptr;
 void map(HANDLE object){
  c=static_cast<Channel*>(MapViewOfFile(object,FILE_MAP_READ|FILE_MAP_WRITE,0,0,sizeof(Channel)));
  expect(c!=nullptr,L"Буфер результатов недоступен.");
 }
 ~View(){if(c)UnmapViewOfFile(c);}
};
int observer(HANDLE shared,HANDLE parent){
 Handle mapping,owner;mapping.h=shared;owner.h=parent;
 wchar_t file[32768]{};DWORD len=32768;
 if(!QueryFullProcessImageNameW(parent,0,file,&len)||_wcsicmp(file,imagePath().c_str())||
    GetProcessId(parent)!=foregroundPid())return 2;
 View v;v.map(shared);
 v.c->id[39]=0;
 capture(*v.c,parent);
 return 0;
}
struct Receiver{
 Channel local{};
 Channel* c=&local;
 Handle storage,process;
 View view;
 DWORD pid=GetCurrentProcessId();
 std::thread thread;
 Receiver(const wstring& id,bool child,bool comm,bool pulses=false){
  expect(trial::guidString(id.c_str()),L"Некорректный вход.");
  if(!child){
   wcscpy(c->id,id.c_str());
   thread=std::thread(capture,std::ref(*c),nullptr);
   return;
  }
  SECURITY_ATTRIBUTES sa{sizeof(sa),nullptr,TRUE};
  storage.h=CreateFileMappingW(INVALID_HANDLE_VALUE,&sa,PAGE_READWRITE,0,sizeof(Channel),nullptr);
  if(!storage.h)error(L"Создание буфера результатов");
  view.map(storage.h);
  c=new(view.c) Channel{};c->comm=comm;c->pulses=pulses;wcscpy(c->id,id.c_str());
  Handle owner;
  owner.h=OpenProcess(SYNCHRONIZE|PROCESS_QUERY_LIMITED_INFORMATION,TRUE,GetCurrentProcessId());
  if(!owner.h)error(L"Доступ к процессу теста");
  auto path=imagePath();
  auto cmd=L"\""+path+L"\" --observer "+to_wstring(uintptr_t(storage.h))+L" "+to_wstring(uintptr_t(owner.h));
  STARTUPINFOEXW si{};si.StartupInfo.cb=sizeof(si);
  SIZE_T bytes=0;
  InitializeProcThreadAttributeList(nullptr,1,0,&bytes);
  vector<BYTE> params(bytes);
  si.lpAttributeList=reinterpret_cast<PPROC_THREAD_ATTRIBUTE_LIST>(params.data());
  if(!InitializeProcThreadAttributeList(si.lpAttributeList,1,0,&bytes))error(L"Подготовка наблюдателя");
  HANDLE allowed[]={storage.h,owner.h};
  PROCESS_INFORMATION pi{};
  BOOL ok=UpdateProcThreadAttribute(si.lpAttributeList,0,PROC_THREAD_ATTRIBUTE_HANDLE_LIST,allowed,sizeof(allowed),nullptr,nullptr)&&
          CreateProcessW(path.c_str(),cmd.data(),nullptr,nullptr,TRUE,EXTENDED_STARTUPINFO_PRESENT,nullptr,nullptr,&si.StartupInfo,&pi);
  DWORD err=GetLastError();
  DeleteProcThreadAttributeList(si.lpAttributeList);
  if(!ok)error(L"Запуск наблюдателя",err);
  process.h=pi.hProcess;pid=pi.dwProcessId;CloseHandle(pi.hThread);
 }
 void start(){c->begin=1;}
 void verify(){
  if(c->failed.load())throw Problem{*c->errorText?wstring(c->errorText):L"Сбой записи."};
  if(process.h&&!c->done.load()&&WaitForSingleObject(process.h,0)!=WAIT_TIMEOUT)
   throw Problem{L"Второй процесс завершился. Оставь окно теста активным."};
 }
 void waitFor(ma::Word& flag){
  auto until=now()+4000*ms;
  while(!flag.load()&&now()<until){verify();Sleep(2);}
  verify();expect(flag.load()!=0,L"Нет ответа процесса записи.");
 }
 Stats result(){waitFor(c->done);return c->stats;}
 ~Receiver(){
  c->stop=1;
  if(thread.joinable())thread.join();
  if(process.h)WaitForSingleObject(process.h,1800);
 }
};
}
