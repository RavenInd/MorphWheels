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
 trial::Link* current(){
  if(!section.h)section.h=OpenFileMappingW(FILE_MAP_READ|FILE_MAP_WRITE,FALSE,name.c_str());
  if(!section.h)return nullptr;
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
                         const sig::PCM& clip,unsigned pid,Valid valid,Focused focused,bool explain=false){
 using S=voice::Status;
 const auto bytes=clip.size()*sizeof(ma::s16);
 SessionWatch watch(device);
 // Diagnostic code 11 only refines a denied transfer. The standalone
 // isolation tool keeps the original status codes and never queries names.
 auto refused=[&](S why){
  if(explain&&(why==S::Shared||why==S::Other)&&watch.discordConflict())return 11u;
  return unsigned(why);
 };
 auto reason=S::NoMic;
 voice::State s{};
 const auto deadline=GetTickCount64()+1400;
 bool ready=false;
 while(valid()&&GetTickCount64()<deadline){
  s=watch.read(link);reason=voice::evaluate(s,pid,focused());
  if(!voice::canWait(reason))break;
  if(reason==S::Ready){
   const auto prior=s;Sleep(45);s=watch.read(link);
   reason=voice::evaluate(s,pid,focused(),prior.locks);
   if(reason==S::Ready&&s.blocks!=prior.blocks){ready=true;break;}
   // The first capture callback can take longer than one sample interval.
   // Retry only before the cue, under the same deadline and session checks.
   if(reason==S::Ready){reason=S::Stale;continue;}
   if(!voice::canWait(reason))break;
  }else Sleep(35);
 }
 if(!valid())return 9;
 if(!ready)return reason==S::Ready?8u:refused(reason);
 auto until=GetTickCount64()+bytes/96u+1500;
 ULONGLONG next=0;
 const auto rc=ma::publish(link.ring,clip,[&]{
  if(!valid()||GetTickCount64()>until)return false;
  if(focused()!=pid){reason=S::NoFocus;return false;}
  if(link.locks.load()!=s.locks||link.instances.load()!=1||link.fail.load()){
   reason=S::Stale;return false;
  }
  if(GetTickCount64()>=next){
   reason=voice::evaluate(watch.read(link),pid,focused(),s.locks);
   if(reason!=S::Ready)return false;
   next=GetTickCount64()+15;
  }
  return true;
 },[&]{
  // Consumption belongs to this epoch, not an earlier capture callback.
  if(valid()&&link.instances.load()==1&&link.locks.load()==s.locks&&focused()==pid)
   b.started.store(seq);
 });
 auto delta=link.blocks.load()-s.blocks;b.blocks.store(delta);
 if(!valid())return 9;
 if(reason!=S::Ready)return refused(reason);
 return !rc&&delta&&link.locks.load()==s.locks&&!link.fail.load()&&link.instances.load()==1?0u:8u;
}
}
