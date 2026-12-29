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
int main(){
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
