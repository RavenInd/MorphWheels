// SPDX-License-Identifier: MIT
// Two independent threads use the same mixer and sender as the system test.
#include "signal.hpp"
#include "morphaudio/producer.hpp"
#include <memory>
#include <cassert>
#include <cstdio>
#include <random>
int main(){
 using namespace std::chrono;
 for(unsigned rate:{44100,48000,96000,192000}){
  auto s=std::make_unique<ma::Shared>();
  s->signature=ma::magic;s->rate=rate;
  ma::Mixer mix;sig::Audio phrase(120000),mic(rate*4),recorded(mic.size());
  std::mt19937 random(12);std::normal_distribution<float> voice(.0f,.025f);
  for(auto& x:phrase)x=voice(random);
  for(auto& x:mic)x=voice(random);
  auto packet=sig::phrase(phrase,48000);
  std::atomic_bool alive{true};int senderResult=0;
  std::thread sender([&]{senderResult=ma::publish(*s,packet,[&]{return alive.load();});});
  auto b=rate/100;
  for(size_t i=0;i<mic.size();i+=b){
   bool added=false;
   mix.process(s.get(),mic.data()+i,recorded.data()+i,b,1,false,added);
   std::this_thread::sleep_for(milliseconds(7));
  }
  alive=false;sender.join();
  auto hit=sig::detect(sig::convert(recorded,rate,48000),int(packet.size()));
  printf("live %u Hz | sender %d | markers %.3f, %.3f | dry tail %d\n",rate,senderResult,hit.a.score,hit.b.score,recorded.back()==mic.back());
  assert(senderResult==0&&hit.ok&&recorded.back()==mic.back()&&s->epoch==0);
 }
}
