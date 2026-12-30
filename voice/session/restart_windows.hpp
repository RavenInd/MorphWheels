// SPDX-License-Identifier: MIT
#pragma once
#include "restart.hpp"
#include "topology.hpp"
namespace mw {
namespace restart {
inline std::uint64_t ms() noexcept {
 LARGE_INTEGER f{},t{};
 if(!QueryPerformanceFrequency(&f)||!QueryPerformanceCounter(&t)||f.QuadPart<=0)return 0;
 return (t.QuadPart/f.QuadPart)*1000+(t.QuadPart%f.QuadPart)*1000/f.QuadPart;
}
// The callback only timestamps a bounded sequence and wakes the existing
// helper. Session enumeration and all COM calls stay on the MTA helper.
class Sink final:public IAudioSessionEvents{
 std::atomic<ULONG> refs{1};
 std::atomic<unsigned> n{0};
 std::atomic<std::uint64_t> events[4]{};
 void post(unsigned type)noexcept{
  unsigned i=n.fetch_add(1);
  if(i<4)events[i].store((ms()<<3)|type);
  SetEvent(wake.h);
 }
public:
 Handle wake;
 Sink(){wake.h=CreateEventW(nullptr,FALSE,FALSE,nullptr);}
 unsigned count()const{return n.load();}
 std::uint64_t at(unsigned i,unsigned kind)const{
  if(i>=4)return 0;
  auto v=events[i].load();return (v&7)==kind?v>>3:0;
 }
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
 bool valid()const{
  return link->version.load()==trial::abi&&link->endpoint==endpoint&&!link->fail.load()&&
         link->locks.load()==proof.current()&&
         (streams.multi()?streams.valid(*link):(link->instances.load()==1&&
          link->ring.signature.load()==ma::magic&&link->ring.rate.load()==48000));
 }
 bool zero(unsigned gen,unsigned blocks)const{
  return link->version.load()==trial::abi&&link->endpoint==endpoint&&!link->fail.load()&&
         !link->ring.epoch.load()&&!link->ring.acknowledged.load()&&
         link->instances.load()==0&&link->locks.load()==gen&&
         !link->ring.signature.load()&&link->blocks.load()==blocks;
 }
 // Hold the original section during the two short stops. A longer gap
 // releases the probe and returns to ordinary Discord-first observation.
 bool burst(){
  auto k=proof.edges()*2;
  voice::RestartEdge edge{};edge.before=proof.current();
  edge.down=game.sink->at(k,1);
  if(k>=4||!edge.down||ms()-edge.down>8)return false;
  Handle timer;
  timer.h=CreateWaitableTimerExW(nullptr,nullptr,2,TIMER_MODIFY_STATE|SYNCHRONIZE);
  if(!timer.h)timer.h=CreateWaitableTimerExW(nullptr,nullptr,0,TIMER_MODIFY_STATE|SYNCHRONIZE);
  if(!timer.h)return false;
  auto prev=edge.down;
  unsigned frozen=0;
  const auto total=streams.multi()?streams.full.count:1u;
  while(true){
   const auto now=ms();
   if(now-edge.down>125||now-prev>8||peerEvent()||game.sink->count()>k+2||
      link->version.load()!=trial::abi||link->endpoint!=endpoint||link->fail.load()||
      link->ring.epoch.load()||link->ring.acknowledged.load())return false;
   edge.maxGap=std::max(edge.maxGap,now-prev);prev=now;
   auto gen=link->locks.load(),count=link->instances.load(),blocks=link->blocks.load();
   if(count>total||count+1<total||gen<edge.before||gen-edge.before>2)return false;
   if(count+1==total){
    auto reduced=[&]{return streams.multi()?streams.reduced(*link,gen):zero(gen,blocks);};
    if(gen!=edge.before+1||!reduced())return false;
    if(!edge.mid){edge.mid=gen;frozen=blocks;}
    if(!streams.multi()&&blocks!=frozen)return false;
    if(game.is(AudioSessionStateInactive)&&activePeers()&&activePeers()&&
       game.is(AudioSessionStateInactive)&&reduced()){
     if(!edge.first)edge.first=now;
     ++edge.checked;edge.last=now;
    }
   }else if(gen==edge.before+2&&(streams.multi()||link->ring.signature.load()==ma::magic)){
    if(!edge.first||(!streams.multi()&&link->ring.rate.load()!=48000))return false;
    edge.up=game.sink->at(k+1,2);
    if(edge.up){
     edge.back=ms();edge.after=gen;
     return game.is(AudioSessionStateActive)&&activePeers()&&
            streams.back(*link,gen,edge.back)&&proof.transition(edge)&&unchanged()&&valid();
    }
   }
   LARGE_INTEGER due{};due.QuadPart=-15000;
   if(!SetWaitableTimer(timer.h,&due,0,nullptr,nullptr,FALSE)||
      WaitForSingleObject(timer.h,25)!=WAIT_OBJECT_0)return false;
  }
 }
};
}

class RestartWatch {
 using Phase=voice::DiscordPhase;
 std::unique_ptr<restart::Monitor> m;
public:
 void clear(){m.reset();}
 bool pending()const{return m&&!m->unchanged();}
 void wait()const{if(m)WaitForSingleObject(m->game.sink->wake.h,10);else Sleep(10);}
 unsigned target()const{return m?m->streams.target:0;}
 bool safe()const{return m&&m->proof.edges()==2&&m->unchanged()&&m->valid()&&m->streams.progress(*m->link,restart::ms());}
 Phase phase(Phase normal)const{
  if(!m||normal!=Phase::Ambiguous)return normal;
  return !m->proof.edges()?Phase::RestartWatch:
          m->proof.edges()==1?Phase::RestartReturn:Phase::RestartVerify;
 }
 // Called before opening or releasing the pinned StreamLink.
 bool advance(bool& poll){
  if(!m||m->unchanged())return true;
  poll=true;
  if(m->peerEvent()||!m->burst()){clear();return false;}
  return true;
 }
 bool observe(SessionWatch& watch,trial::Link& link,voice::DiscordTracker& tracker,
              const voice::State& s,const voice::Recorders& r,bool busy){
  if(tracker.status()==Phase::RestartReady)return m&&m->link==&link&&safe();
  if(tracker.status()!=Phase::Ambiguous){clear();return true;}
  if(!m&&tracker.canWatchRestart()){
   auto fresh=std::make_unique<restart::Monitor>();
   if(!fresh->proof.begin(tracker,restart::ms(),s,r,busy))return false;
   fresh->attach(watch.input.Get(),r,link);
   m=std::move(fresh);
  }
  if(m){
   const auto now=restart::ms();
   if(m->link!=&link||!m->unchanged()||!m->valid()||
      !m->streams.progress(link,now)||!m->proof.observe(now,s,r,busy))return false;
   if(m->streams.confirmed(now))m->proof.confirm(tracker,m->streams.target);
  }
  return true;
 }
};
}
