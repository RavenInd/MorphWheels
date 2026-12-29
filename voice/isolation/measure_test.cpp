#include "measure.hpp"
#include <cassert>
#include "../session/morphaudio/producer.hpp"
#include <random>
#include <cstdio>
using namespace iso;
// Exercise the real producer, rate conversion and mixer with an observer
// joining mid-clip. Copying just one callback to B must dominate a bad clock.
void twoReceivers(unsigned hz,bool leak){
 ma::Shared queue{};
 queue.rate=hz;queue.signature=ma::magic;
 std::atomic_bool run{true},begin{false},shared{false};
 sig::Audio a,b;
 std::thread consumer([&]{
  ma::Mixer mixer;
  unsigned block=hz/100;
  sig::Audio dry(block,.0002f),out(block);
  bool joined=false;
  while(run.load()){
   bool mixed=false;
   mixer.process(&queue,dry.data(),out.data(),block,1,false,mixed);
   a.insert(a.end(),out.begin(),out.end());
   if(!joined&&mixed&&queue.consumed.load()>=hz/4){
    joined=true;shared=true;
    auto& source=leak?out:dry;
    b.insert(b.end(),source.begin(),source.end());
   }else if(joined)b.insert(b.end(),dry.begin(),dry.end());
   std::this_thread::sleep_for(std::chrono::milliseconds(4));
  }
  b.resize(b.size()+block*12);
 });
 int rc=ma::publish(queue,marker(),[&]{return !shared.load();},[&]{begin=true;});
 run=false;consumer.join();
 assert(rc&&shared.load()&&begin.load()&&!queue.epoch.load());
 Observation v{detect(a,hz),detect(b,hz),!leak,true,true,3};
 assert(assess(Test::Overlap,v)==(leak?Verdict::Leak:Verdict::Clear));
}
// Exercise the actual PCM producer and APO mixer. The stream can have
// well-formed packets even if the physical input never leaves digital zero.
void silentInput(bool flagged){
 ma::Shared queue{};
 queue.rate=48000;queue.signature=ma::magic;
 std::atomic_bool running{true};
 sig::Audio received;
 std::thread consumer([&]{
  ma::Mixer mixer;
  float dry[960]{},out[960]{};
  while(running.load()){
   bool added=false;
   mixer.process(&queue,flagged?nullptr:dry,out,480,2,flagged,added);
   for(int j=0;j<480;++j){
    assert(out[2*j]==out[2*j+1]);
    received.push_back(out[2*j]);
   }
   std::this_thread::sleep_for(std::chrono::milliseconds(4));
  }
 });
 bool started=false;
 int rc=ma::publish(queue,marker(),[]{return true;},[&]{started=true;});
 running=false;consumer.join();
 assert(!rc&&started&&!queue.epoch.load());
 auto hit=detect(received,48000);
 Observation a{hit,{},true,true,false,0};
 Observation b{{},hit,true,true,false,0};
 assert(assess(Test::Recovery,a)==Verdict::Clear);
 assert(assess(Test::Observer,b)==Verdict::Clear);
 printf("PASS 48 kHz stereo, %s input, marker %d/1000\n",flagged?"silent flag":"zero",hit.peak);
}
void schedules(){
 assert(schedule(22,false).size()==16);
 for(unsigned seed=0;seed<500;seed++){
  auto steps=schedule(seed,true),next=schedule(seed,true);
  assert(steps.size()==116&&steps.back().kind==Test::Recovery);
  int count=0,comm=0;
  std::array<bool,100> seen{};
  for(unsigned i=0;i<steps.size();i++){
   auto p=steps[i];
   assert(p.trigger==next[i].trigger&&p.comm==next[i].comm);
   if(!p.random)continue;
   assert(p.kind==Test::Overlap&&p.trigger>=100&&p.trigger<800);
   unsigned bucket=(p.trigger-100)/7;
   assert(!seen[bucket]);seen[bucket]=true;
   ++count;comm+=p.comm;
  }
  assert(count==100&&comm==50);
 }
 puts("PASS 500 schedules, 100 time strata each, 50 normal / 50 communication");
}
void shortSignals(){
 std::mt19937 rng(9371);
 std::normal_distribution<float> noise(0,.003f);
 auto probe=marker(true),clip=marker();
 for(unsigned hz:{32000u,44100u,48000u,96000u,192000u}){
  sig::Audio src(probe.size()+4800);
  for(auto& sample:src)sample=noise(rng);
  for(unsigned j=0;j<probe.size();++j)src[1837+j]+=probe[j]/32768.f;
  Observation v;
  v.b=detect(sig::convert(src,48000,hz),hz,true);
  v.reliable=true;v.result=0;v.started=true;
  assert(assess(Test::Pulses,v)==Verdict::Clear);
  v.b.pulse[0]=0;assert(assess(Test::Pulses,v)==Verdict::Uncertain);
  v.b.pulse[0]=990;v.b.gap=980;assert(assess(Test::Pulses,v)==Verdict::Uncertain);
  for(int ms=1;ms<=5;++ms)for(int pad:{0,761,1440}){
   sig::Audio samples(1440+ms*48);
   for(auto& v:samples)v=noise(rng);
   for(int i=0;i<ms*48;i++)samples[pad+i]+=clip[i+48]/32768.f;
   v.b=detect(sig::convert(samples,48000,hz),hz);
   v.reliable=false;
   if(!v.b.seen())printf("miss: %u Hz, %d ms, pad %d, peaks %d/%d\n",hz,ms,pad,v.b.peak,v.b.brief);
   assert(assess(Test::Overlap,v)==Verdict::Leak);
  }
  printf("PASS %u Hz: 1-5 ms at start, middle, end, pilot and gaps\n",hz);
 }
 sig::Audio a(24000);
 for(auto& x:a)x=noise(rng);
 assert(!detect(a,48000).suspect());
 auto r=detect(a,48000,true);
 assert(!r.calibrated());
 Observation v;
 v.b.brief=shortStrong-1;v.reliable=true;v.result=3;
 assert(assess(Test::Before,v)==Verdict::Uncertain);
 v.b.brief=shortStrong;
 assert(assess(Test::Before,v)==Verdict::Leak);
}
int main(){
 silentInput(false);silentInput(true);
 schedules();shortSignals();
 for(unsigned rate:{44100u,48000u,96000u})for(bool leak:{false,true})twoReceivers(rate,leak);
 const auto clip=marker();
 std::mt19937 rng(901);
 std::normal_distribution<float> noise(0,.004f);
 for(unsigned rate:{32000u,44100u,48000u,96000u,192000u}){
  for(int length:{0,6,10,21,850}){
   sig::Audio input(4800+length*48);
   for(auto& v:input)v=noise(rng)+.003f;
   for(int i=0;i<length*48;++i)input[1837+i]+=clip[(i+77)%480]/32768.f;
   auto h=detect(sig::convert(input,48000,rate),rate);
   printf("%u Hz  %d ms  peak %d  coverage %d\n",rate,length,h.peak,h.covered);
   if(length)assert(std::abs(h.covered-length)<=5&&h.peak>=760);
   else assert(h.peak<580&&!h.covered);
  }
 }
 sig::Audio background(48000);
 for(unsigned i=0;i<background.size();++i)background[i]=.14f*std::sin(i*.085)+noise(rng);
 assert(detect(background,48000).peak<580);
 assert(!detect(sig::Audio(10000),48000).peak);
 Observation v;
 v.reliable=true;v.result=3;
 assert(assess(Test::Before,v)==Verdict::Clear);
 v.result=0;v.started=true;
 assert(assess(Test::Before,v)==Verdict::Blocked);
 assert(assess(Test::Observer,v)==Verdict::Uncertain);
 v.b={970,0,850,850};
 assert(assess(Test::Observer,v)==Verdict::Clear);
 v.reliable=false;
 assert(assess(Test::Overlap,v)==Verdict::Leak);
 v.a={920,0,220,220};v.b={};v.result=8;v.fired=true;
 assert(assess(Test::Overlap,v)==Verdict::Uncertain);
 v.reliable=true;
 assert(assess(Test::Overlap,v)==Verdict::Clear);
 v.b.peak=612;
 assert(assess(Test::Overlap,v)==Verdict::Uncertain);
 v.b={};v.result=0;v.fired=false;
 assert(assess(Test::Overlap,v)==Verdict::Uncertain);
 v.fired=true;
 assert(assess(Test::Overlap,v)==Verdict::Blocked);
 puts("PASS marker, noise, short fragments, controls, incomplete runs and leak precedence");
}
