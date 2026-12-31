// SPDX-License-Identifier: MIT
#pragma once
#include "restart_events.hpp"
#include "restart.hpp"
#include "topology.hpp"
#include "box.hpp"
#include <thread>

namespace mw::restart {
using Reason=voice::EdgeResult;

// Single writer, immutable after release. The sampler never touches
// RestartProof, DiscordTracker or the main thread's StreamEdges.
struct Observation {
 voice::RestartEdge edge{};
 trial::StreamEdges streams{};
 std::uint64_t lag=0;
 Reason reason=Reason::None;
 unsigned tick=0;
};

// The main thread is the only writer of the two diagnostics slots. Preserve
// chronological order even when a failed transition discards the monitor.
inline void record(Box& box,unsigned ticket,unsigned report,unsigned tick){
 if(!ticket||ticket!=box.arm.load()||ticket!=box.armed.load())return;
 for(unsigned i=0;i<2;i++){
  if(!box.observations[i].load()){box.observedAt[i].store(tick);box.observations[i].store(report);break;}
 }
}

// Source owns all subscriptions, the pre-created timer and the live link.
// It must outlive the thread. All COM clients run in the same MTA.
template<class Source> class Sampler {
 Source& source;
 Box& box;
 std::atomic<bool> stop{false},failed{false};
 std::atomic<unsigned> published{0},requested{0};
 Observation samples[2];
 std::thread worker;
 void run(unsigned generation,trial::StreamEdges baseline)noexcept{
  if(!source.enter()){failed.store(true);return;}
  unsigned ticket=0;
  std::uint64_t until=0;
  for(unsigned i=0;i<2&&!stop.load();){
   const auto request=requested.load();
   if(request!=ticket){
    ticket=request;
    until=ticket?source.clock()+14000:0;
    if(ticket){
     // Timer and subscriptions are already available. Acknowledge only
     // after a successful timed wake, before the caller starts the worker.
     if(!source.tick()){failed.store(true);break;}
     if(stop.load()||ticket!=box.arm.load())continue;
     box.armed.store(ticket);
    }
   }
   if(source.game.sink->count()==2*i){
    if(ticket&&source.clock()<until){
     if(!source.tick()){failed.store(true);break;}
    }else source.wait();
    continue;
   }
   auto& result=samples[i];
   result.tick=source.uptime();
   result.streams=baseline;
   result.edge.before=generation;
   result.reason=source.burst(result,2*i,stop);
   if(result.reason==Reason::Accepted){
    generation=result.edge.after;
    baseline=result.streams;
   }
   published.store(++i);
   if(result.reason!=Reason::Accepted)break;
  }
  source.leave();
 }
public:
 Sampler(Source& s,Box& b,unsigned generation,const trial::StreamEdges& streams)
  :source(s),box(b),worker(&Sampler::run,this,generation,streams){}
 ~Sampler(){
  stop.store(true);
  source.wake();
  worker.join();
 }
 void arm(unsigned ticket){requested.store(ticket);}
 bool broken()const{return failed.load();}
 const Observation* read(unsigned i)const{
  return i<published.load()?&samples[i]:nullptr;
 }
};
}
