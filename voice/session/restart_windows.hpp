// SPDX-License-Identifier: MIT
#pragma once
#include "restart_sampler.hpp"
namespace mw {
namespace restart {
inline std::uint64_t ms() noexcept {
 LARGE_INTEGER f{},t{};
 if(!QueryPerformanceFrequency(&f)||!QueryPerformanceCounter(&t)||f.QuadPart<=0)return 0;
 return (t.QuadPart/f.QuadPart)*1000+(t.QuadPart%f.QuadPart)*1000/f.QuadPart;
}
// Publication is bounded and nonblocking. No COM queries on callbacks.
class Sink final:public IAudioSessionEvents,public voice::RestartEvents{
 std::atomic<ULONG> refs{1};
 void post(unsigned type)noexcept{
  push(type,ms);
  SetEvent(wake.h);
 }
public:
 Handle wake;
 Sink(){wake.h=CreateEventW(nullptr,FALSE,FALSE,nullptr);}
 HRESULT STDMETHODCALLTYPE QueryInterface(REFIID iid,void** out)override{
  if(!out)return E_POINTER;
  *out=nullptr;
  if(iid!=__uuidof(IUnknown)&&iid!=__uuidof(IAudioSessionEvents))return E_NOINTERFACE;
  *out=static_cast<IAudioSessionEvents*>(this);AddRef();return S_OK;
 }
 ULONG STDMETHODCALLTYPE AddRef()override{return ++refs;}
 ULONG STDMETHODCALLTYPE Release()override{auto r=--refs;if(!r)delete this;return r;}
 HRESULT STDMETHODCALLTYPE OnDisplayNameChanged(LPCWSTR,LPCGUID)override{return S_OK;}
 HRESULT STDMETHODCALLTYPE OnIconPathChanged(LPCWSTR,LPCGUID)override{return S_OK;}
 HRESULT STDMETHODCALLTYPE OnSimpleVolumeChanged(float,BOOL,LPCGUID)override{return S_OK;}
 HRESULT STDMETHODCALLTYPE OnChannelVolumeChanged(DWORD,float*,DWORD,LPCGUID)override{return S_OK;}
 HRESULT STDMETHODCALLTYPE OnGroupingParamChanged(LPCGUID,LPCGUID)override{return S_OK;}
 HRESULT STDMETHODCALLTYPE OnStateChanged(AudioSessionState state)override{
  post(state==AudioSessionStateInactive?1:state==AudioSessionStateActive?2:3);return S_OK;
 }
 HRESULT STDMETHODCALLTYPE OnSessionDisconnected(AudioSessionDisconnectReason)override{post(4);return S_OK;}
};
struct Subscription{
 ComPtr<IAudioSessionControl> ctl;
 ComPtr<Sink> sink;
 ~Subscription(){if(ctl&&sink)ctl->UnregisterAudioSessionNotification(sink.Get());}
 Subscription()=default;
 Subscription(const Subscription&)=delete;
 bool is(AudioSessionState wanted)const{
  AudioSessionState s{};return ctl&&ctl->GetState(&s)==S_OK&&s==wanted;
 }
 void attach(IAudioSessionControl* c){
  expect(!ctl,L"Неоднозначный сеанс.");
  sink.Attach(new Sink);
  expect(sink->wake.h!=nullptr,L"Событие недоступно.");
  check(c->RegisterAudioSessionNotification(sink.Get()),L"Подписка на сеанс");
  ctl=c;expect(is(AudioSessionStateActive),L"Сеанс изменился.");
 }
};
struct Monitor{
 Subscription game;
 Subscription peers[voice::maxCaptures-1];
 unsigned peerCount=0;
 trial::StreamEdges streams;
 voice::RestartProof proof;
 trial::Link* link=nullptr;
 GUID endpoint{};
 void attach(IMMDevice* input,const voice::Recorders& pair,trial::Link& current){
  link=&current;endpoint=current.endpoint;
  peerCount=pair.peers();
  expect(peerCount&&peerCount<voice::maxCaptures&&
    streams.begin(current,current.instances.load(),proof.current()),L"Не удалось подтвердить потоки.");
  ComPtr<IAudioSessionManager2> mgr;ComPtr<IAudioSessionEnumerator> list;
  check(input->Activate(__uuidof(IAudioSessionManager2),CLSCTX_ALL,nullptr,
        reinterpret_cast<void**>(mgr.GetAddressOf())),L"Диспетчер сеансов");
  check(mgr->GetSessionEnumerator(&list),L"Список сеансов");
  int n=0;check(list->GetCount(&n),L"Число сеансов");
  for(int i=0;i<n;++i){
   ComPtr<IAudioSessionControl> ctl;ComPtr<IAudioSessionControl2> info;
   check(list->GetSession(i,&ctl),L"Сеанс");
   AudioSessionState st{};DWORD pid=0;
   check(ctl->GetState(&st),L"Состояние сеанса");
   if(st!=AudioSessionStateActive)continue;
   expect(SUCCEEDED(ctl.As(&info))&&info->GetProcessId(&pid)==S_OK&&pid,L"Неизвестный сеанс.");
   voice::Recorder who{pid,sessionIdentity(info.Get())};
   if(pair.game==who)game.attach(ctl.Get());
   else{
    unsigned j=0;
    while(j<peerCount&&!(pair.peer(j)==who))++j;
    expect(j<peerCount,L"Изменился список сеансов.");
    peers[j].attach(ctl.Get());
   }
  }
  expect(game.ctl&&activePeers(),L"Не удалось подтвердить сеансы.");
 }
 bool activePeers()const{
  for(unsigned i=0;i<peerCount;++i)if(!peers[i].is(AudioSessionStateActive))return false;
  return peerCount!=0;
 }
 bool peerEvent()const{
  for(unsigned i=0;i<peerCount;++i)if(peers[i].sink->count())return true;
  return false;
 }
 bool unchanged()const{
  return !peerEvent()&&game.sink->count()==2*proof.edges();
 }
 bool valid()const{return matches(streams,proof.current());}
 bool matches(const trial::StreamEdges& graph,unsigned current)const{
  return link->version.load()==trial::abi&&link->endpoint==endpoint&&!link->fail.load()&&
         link->locks.load()==current&&
         (graph.multi()?graph.valid(*link):(link->instances.load()==1&&
          link->ring.signature.load()==ma::magic&&link->ring.rate.load()==48000));
 }
 bool zero(unsigned gen,unsigned blocks)const{
  return link->version.load()==trial::abi&&link->endpoint==endpoint&&!link->fail.load()&&
         !link->ring.epoch.load()&&!link->ring.acknowledged.load()&&
         link->instances.load()==0&&link->locks.load()==gen&&
         !link->ring.signature.load()&&link->blocks.load()==blocks;
 }
 // Only the sampler uses the timer. Timer creation and MTA entry are
 // complete before the first automatic command can be issued.
 Handle timer;
 bool enter(){
  auto hr=CoInitializeEx(nullptr,COINIT_MULTITHREADED);
  if(FAILED(hr))return false;
  timer.h=CreateWaitableTimerExW(nullptr,nullptr,2,TIMER_MODIFY_STATE|SYNCHRONIZE);
  if(!timer.h)timer.h=CreateWaitableTimerExW(nullptr,nullptr,0,TIMER_MODIFY_STATE|SYNCHRONIZE);
  if(!timer.h){CoUninitialize();return false;}
  return true;
 }
 void leave(){CoUninitialize();}
 unsigned uptime()const{return unsigned(GetTickCount64());}
 std::uint64_t clock()const{return ms();}
 void wait(){WaitForSingleObject(game.sink->wake.h,50);}
 void wake(){SetEvent(game.sink->wake.h);}
 bool tick(){
  LARGE_INTEGER due{};due.QuadPart=-15000;
  return SetWaitableTimer(timer.h,&due,0,nullptr,nullptr,FALSE)&&
         WaitForSingleObject(timer.h,25)==WAIT_OBJECT_0;
 }

 Reason burst(Observation& result,unsigned k,const std::atomic<bool>& stop){
  auto& edge=result.edge;
  auto& graph=result.streams;
  const auto start=ms();
  auto raw=game.sink->read(k);
  // count() includes a reserved slot. Do not consume it before publication,
  // and never block a WASAPI callback waiting for a reader.
  while(!raw){
   if(stop.load()||ms()-start>=8)return Reason::Publication;
   if(!tick())return Reason::Timer;
   raw=game.sink->read(k);
  }
  if((raw&7)!=1||!(raw>>3))return Reason::Order;
  edge.down=raw>>3;
  auto prev=ms();
  result.lag=prev-edge.down;
  // Dispatch latency is distinct from a hole in the sampled transition.
  // A late start is usable only while the entire ORIGINAL graph and
  // inactive Dota session are still observable before the drop.
  if(result.lag>16)return Reason::Late;
  if(result.lag>8&&(!matches(graph,edge.before)||!game.is(AudioSessionStateInactive)||
     !activePeers()||!matches(graph,edge.before)))return Reason::Late;
  unsigned frozen=0;
  const auto total=graph.multi()?graph.full.count:1u;
  while(!stop.load()){
   const auto now=ms();
   edge.maxGap=std::max(edge.maxGap,now-prev);prev=now;
   if(edge.maxGap>8)return Reason::Gap;
   if(now-edge.down>125)return Reason::Timeout;
   if(peerEvent())return Reason::Peer;
   if(game.sink->count()>k+2)return Reason::Extra;
   if(link->version.load()!=trial::abi||link->endpoint!=endpoint||link->fail.load())return Reason::Graph;
   if(link->ring.epoch.load()||link->ring.acknowledged.load())return Reason::Busy;
   auto gen=link->locks.load(),count=link->instances.load(),blocks=link->blocks.load();
   if(count>total||count+1<total||gen<edge.before||gen-edge.before>2)return Reason::Graph;
   if(count+1==total){
    auto reduced=[&]{return graph.multi()?graph.reduced(*link,gen):zero(gen,blocks);};
    if(gen!=edge.before+1||!reduced())return Reason::Graph;
    if(!edge.mid){edge.mid=gen;frozen=blocks;}
    if(!graph.multi()&&blocks!=frozen)return Reason::Graph;
    if(game.is(AudioSessionStateInactive)&&activePeers()&&activePeers()&&
       game.is(AudioSessionStateInactive)&&reduced()){
     if(!edge.first)edge.first=now;
     ++edge.checked;edge.last=now;
    }
   }else if(gen==edge.before+2&&(graph.multi()||link->ring.signature.load()==ma::magic)){
    if(!edge.checked)return Reason::MissingDrop;
    if(edge.checked<2||edge.last<edge.first+2)return Reason::TooShort;
    if(!graph.multi()&&link->ring.rate.load()!=48000)return Reason::Format;
    const auto up=game.sink->read(k+1);
    if(up){
     if((up&7)!=2)return Reason::Order;
     edge.up=up>>3;
     if(!game.is(AudioSessionStateActive)||!activePeers())return Reason::State;
     edge.back=ms();edge.after=gen;
     if(!graph.back(*link,gen,edge.back)||!matches(graph,gen))return Reason::Graph;
     if(peerEvent())return Reason::Peer;
     if(game.sink->count()!=k+2)return Reason::Extra;
     return edge.valid(edge.before)?Reason::Accepted:Reason::Continuity;
    }
   }
   if(!tick())return Reason::Timer;
  }
  return Reason::Observer;
 }
};
}

class RestartWatch {
 using Phase=voice::DiscordPhase;
 using Reason=voice::EdgeResult;
 Box& box;
 std::unique_ptr<restart::Monitor> m;
 // Destroy the worker first, while subscriptions, mapping and box live.
 std::unique_ptr<restart::Sampler<restart::Monitor>> sampler;
 unsigned ticket=0;
 void note(unsigned value,unsigned tick){restart::record(box,ticket,value,tick);}
 bool reject(Reason reason){
  note(voice::edgeReport(reason),unsigned(GetTickCount64()));clear();return false;
 }
public:
 explicit RestartWatch(Box& b):box(b){}
 void clear(){sampler.reset();m.reset();}
 trial::Link* held()const{return m?m->link:nullptr;}
 bool pending()const{return m&&(sampler->broken()||!m->unchanged());}
 void wait()const{Sleep(pending()?2:10);}
 unsigned target()const{return m?m->streams.target:0;}
 bool safe()const{return m&&m->proof.edges()==2&&!pending()&&m->valid()&&m->streams.progress(*m->link,restart::ms());}
 Phase phase(Phase normal)const{
  if(!m||normal!=Phase::Ambiguous)return normal;
  return !m->proof.edges()?Phase::RestartWatch:
          m->proof.edges()==1?Phase::RestartReturn:Phase::RestartVerify;
 }
 bool advance(bool& poll){
  auto request=box.arm.load();
  if(ticket!=request){
   ticket=request;
   if(ticket)for(auto& slot:box.observations)slot.store(0);
  }
  if(!m)return true;
  if(sampler->broken())return reject(Reason::Observer);
  if(m->peerEvent())return reject(Reason::Peer);
  if(m->unchanged()){
   // Reset diagnostics before acknowledging a new attempt, never while
   // the client is copying the previous receipt after disarming.
   sampler->arm(ticket);
   return true;
  }
  const auto index=m->proof.edges();
  if(index>=2)return reject(Reason::Extra);
  // A callback alone vetoes sending. Until the sampler publishes a
  // complete edge, skip enumeration and keep the original view pinned.
  const auto* result=sampler->read(index);
  if(!result)return true;
  poll=true;
  auto reason=result->reason;
  if(reason==Reason::Accepted){
   if(!m->proof.transition(result->edge))reason=Reason::Continuity;
   else{
    m->streams=result->streams;
    if(!m->unchanged()||!m->valid())reason=Reason::Graph;
   }
  }
  const auto& e=result->edge;
  note(voice::edgeReport(reason,result->lag,e.maxGap,e.checked),result->tick);
  if(reason!=Reason::Accepted){clear();return false;}
  return true;
 }
 bool observe(SessionWatch& watch,trial::Link& link,voice::DiscordTracker& tracker,
              const voice::State& s,const voice::Recorders& r,bool busy){
  if(tracker.status()==Phase::RestartReady)return m&&m->link==&link&&safe();
  if(tracker.status()!=Phase::Ambiguous){
   if(m)return reject(Reason::Continuity);
   return true;
  }
  if(!m&&tracker.canWatchRestart()){
   auto fresh=std::make_unique<restart::Monitor>();
   if(!fresh->proof.begin(tracker,restart::ms(),s,r,busy))return false;
   fresh->attach(watch.input.Get(),r,link);
   sampler=std::make_unique<restart::Sampler<restart::Monitor>>(*fresh,box,fresh->proof.current(),fresh->streams);
   m=std::move(fresh);
  }
  if(m){
   const auto now=restart::ms();
   if(!m->unchanged())return true; // a newer event supersedes this poll
   if(m->link!=&link||!m->valid()||!m->streams.progress(link,now)||
      !m->proof.observe(now,s,r,busy))return reject(Reason::Continuity);
   if(m->streams.confirmed(now))m->proof.confirm(tracker,m->streams.target);
  }
  return true;
 }
};
}
