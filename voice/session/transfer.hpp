// SPDX-License-Identifier: MIT
#pragma once
// Both callers verify their own foreground target. This shared path performs
// the real capture session, graph, focus and queue checks on every transfer.
namespace mw {
struct StreamLink {
 Handle section;
 trial::Link* link=nullptr;
 GUID expected{};
 wstring name;
 explicit StreamLink(const wstring& id){
  wchar_t token[40]{};DWORD bytes=sizeof(token);
  expect(trial::guidString(id.c_str())&&SUCCEEDED(CLSIDFromString(id.c_str(),&expected))&&
   RegGetValueW(HKEY_LOCAL_MACHINE,trial::journal,L"Token",RRF_RT_REG_SZ|RRF_SUBKEY_WOW6464KEY,nullptr,token,&bytes)==ERROR_SUCCESS&&
   trial::guidString(token),L"Повреждён профиль микрофона. Проверь установку эффекта.");
  name=wstring(trial::prefix)+token;
 }
 void reset(){
  if(link){UnmapViewOfFile(link);link=nullptr;}
  if(section.h){CloseHandle(section.h);section.h=nullptr;}
 }
 ~StreamLink(){reset();}
 trial::Link* current(bool* absent=nullptr){
  if(absent)*absent=false;
  if(!section.h)section.h=OpenFileMappingW(FILE_MAP_READ|FILE_MAP_WRITE,FALSE,name.c_str());
  if(!section.h){
   if(absent)*absent=GetLastError()==ERROR_FILE_NOT_FOUND;
   return nullptr;
  }
  if(!link)link=static_cast<trial::Link*>(MapViewOfFile(section.h,FILE_MAP_READ|FILE_MAP_WRITE,0,0,sizeof(trial::Link)));
  // Do not pin a retired mapping while Windows recreates the capture graph.
  if(!link || link->version.load()!=trial::abi || link->endpoint!=expected || !link->instances.load()){
   reset();return nullptr;
  }
  return link;
 }
};
template<class Valid,class Focused>
unsigned guardedTransfer(Box& b,const Device& device,trial::Link& link,unsigned seq,
                         const sig::PCM& clip,unsigned pid,Valid valid,Focused focused,bool explain=false,
                         voice::DiscordTracker* route=nullptr,unsigned target=0){
 using S=voice::Status;
 const auto bytes=clip.size()*sizeof(ma::s16);
 SessionWatch watch(device);
 // Only the normal game path can supply an already pinned route. Keep
 // the selected policy fixed until this command has been acknowledged.
 const bool paired=route&&route->ready(pid);
 auto inspect=[&](voice::State& sample,unsigned lock=0){
  if(!route){
   sample=watch.read(link);
   return voice::evaluate(sample,pid,focused(),lock);
  }
  if(b.discord.load()!=1)return S::Stale;
  voice::Recorders clients;
  sample=watch.read(link,&clients);
  return route->check(GetTickCount64(),sample,clients,pid,focused(),lock,paired);
 };
 auto refused=[&](S why){
  if(explain&&(why==S::Shared||why==S::Other)){
   if(!route)return watch.discordConflict()?11u:unsigned(why);
   if(why==S::Other)return unsigned(why);
   switch(route->status()){
    case voice::DiscordPhase::Recheck:
    case voice::DiscordPhase::Pair:return 13u;
    case voice::DiscordPhase::Ambiguous:return 12u;
    default:return 14u;
   }
  }
  return unsigned(why);
 };
 auto reason=S::NoMic;
 voice::State s{};
 trial::Grant grant;
 auto* queue=&link.ring;
 auto busy=[&]{return queue->epoch.load()||queue->acknowledged.load();};
 if(paired&&!target&&busy())return 8;
 const auto deadline=GetTickCount64()+1400;
 bool ready=false;
 while(valid()&&GetTickCount64()<deadline){
  reason=inspect(s);
  if(!voice::canWait(reason))break;
  if(reason==S::Ready){
   if(paired){ready=true;break;} // Longer, continuously checked lead below.
   const auto prior=s;Sleep(45);
   reason=inspect(s,prior.locks);
   if(reason==S::Ready&&s.blocks!=prior.blocks){ready=true;break;}
   // The first capture callback can take longer than one sample interval.
   // Retry only before the cue, under the same deadline and session checks.
   if(reason==S::Ready){reason=S::Stale;continue;}
   if(!voice::canWait(reason))break;
  }else Sleep(35);
 }
 if(!valid())return 9;
 if(!ready)return reason==S::Ready?8u:refused(reason);
 if(s.instances>1){
  if(!paired||!s.perStream||route->status()!=voice::DiscordPhase::RestartReady||route->target()!=target||
     !valid()||!grant.bind(link,target,s.locks))return 8;
  queue=&grant.slot->queue;
 }else if(target)return 8;
 auto intact=[&]{
  return link.locks.load()==s.locks&&link.instances.load()==s.instances&&
         !link.fail.load()&&(!target||grant.active(link));
 };
 auto blocks=[&]{return target?grant.slot->blocks.load():link.blocks.load();};
 const auto initial=blocks();
 auto until=GetTickCount64()+bytes/96u+1500;
 ULONGLONG next=0,lastCheck=GetTickCount64(),motion=lastCheck;
 unsigned lastBlock=initial;
 bool preflight=paired;
 auto live=[&]{
  if(!valid()||GetTickCount64()>until)return false;
  if(focused()!=pid){reason=S::NoFocus;return false;}
  if(!intact()||
     (paired&&(b.discord.load()!=1||queue->rate.load()!=48000||queue->signature.load()!=ma::magic))){
   reason=S::Stale;return false;
  }
  if(paired){
   const auto n=blocks();
   const auto t=GetTickCount64();
   if(n<lastBlock||t-motion>220||t-lastCheck>175||(preflight&&busy())){
    reason=S::Stale;return false;
   }
   if(n!=lastBlock){lastBlock=n;motion=t;}
  }
  if(GetTickCount64()>=next){
   voice::State current;
   reason=inspect(current,s.locks);
   auto t=GetTickCount64();
   if(paired&&t-lastCheck>175)reason=S::Stale;
   if(reason!=S::Ready)return false;
   lastCheck=t;next=t+15;
  }
  return true;
 };
 if(paired){
  // The client already holds PTT for its configured lead (default 250 ms).
  // Check at least ten fresh blocks during the remaining D2.1 warmup.
  const auto lead=lastCheck+130;
  while(GetTickCount64()<lead&&live())Sleep(3);
  if(reason!=S::Ready)return unsigned(reason);
  next=0;
  if(!live()||busy()||blocks()-initial<10)return valid()?8u:9u;
  preflight=false;
 }
 const auto rc=ma::publish(*queue,clip,live,[&]{
  // Consumption belongs to this epoch, not an earlier capture callback.
  if(valid()&&intact()&&focused()==pid)
   b.started.store(seq);
 });
 if(route){
  // The final callback acknowledges epoch=0 after publish returns. After
  // cancellation, live() rightly refuses further PCM. For one shared SFX
  // we can still observe our own reset before the idle poll tests busy().
  // Never write an ACK, extend PTT or turn an interruption into success.
  const auto deadline=GetTickCount64()+(rc?60:160);
  while(!queue->epoch.load()&&queue->acknowledged.load()&&GetTickCount64()<deadline){
   if(rc||!live()){
    if(!paired||target||!intact()||b.discord.load()!=1||
       (reason!=S::Ready&&reason!=S::NoFocus))break;
   }
   Sleep(2);
  }
  if(paired&&!target&&(busy()||!intact()||b.discord.load()!=1))return 8;
  next=0;
  if(!rc&&reason==S::Ready){
   const bool current=live(); // Preserve a specific failure from the last check (e.g. NoFocus).
   if(reason==S::Ready&&(!current||busy()))reason=S::Stale;
  }
 }
 auto delta=blocks()-initial;b.blocks.store(delta);
 if(!valid())return 9;
 if(reason!=S::Ready)return refused(reason);
 return !rc&&delta&&intact()?0u:8u;
}
}
