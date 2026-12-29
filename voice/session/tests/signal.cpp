#include "signal.hpp"
#include <cassert>
#include <cstdio>
#include <random>
int main(){
 std::mt19937 rng(901);std::normal_distribution<float> noise(0,.017);
 for(int r:{16000,44100,48000,96000,192000}){
  sig::Audio phrase(2*r),v(4*48000);
  for(auto& x:phrase)x=noise(rng);
  for(auto& x:v)x=noise(rng);
  auto packet=sig::phrase(phrase,r);
  auto f=sig::simulate(v,packet);assert(v.back()==f.back());
  assert(!sig::detect(v,int(packet.size())).ok);
  auto test=sig::convert(sig::convert(f,48000,r),r,48000);
  test.insert(test.begin(),1273,.002f);
  auto score=sig::detect(test,int(packet.size()));assert(score.ok);
  printf("%d Hz: %.3f, %.3f. Dry + incomplete: rejected\n",r,score.a.score,score.b.score);
  test.resize(packet.size()-sig::mark);assert(!sig::detect(test,int(packet.size())).ok);
 }
 assert(!sig::detect({},2500).ok);
}
