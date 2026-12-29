// SPDX-License-Identifier: MIT
#include "morphaudio/mixer.hpp"
#include <cassert>
#include <initializer_list>
#include <cstring>
#include <cstdio>
#include <cmath>
using namespace ma;
int main(){
 for (unsigned ch:{1u,2u,6u,8u}){
  Shared s{};Mixer m;
  float in[960*8],out[960*8];bool added=true;
  for(unsigned i=0;i<960*ch;i++) in[i]=i%2?.7f:-.7f;
  m.process(nullptr,in,out,960,ch,false,added);
  assert(!added && !memcmp(in,out,960*ch*sizeof(float)));
  s.epoch=5;m.process(&s,nullptr,out,960,ch,true,added);
  assert(!added && s.acknowledged==5);

  for(unsigned i=0;i<960*ch;i++)assert(out[i]==0);
  for(int k=0;k<500;k++){
   auto w=s.written.load();
   for(unsigned f=0;f<960;f++)s.data[(w+f)%capacity]=f%2?16384:-16384;
   s.written=w+960;
   m.process(&s,in,out,960,ch,false,added);
   assert(added && s.consumed==s.written);
   for(unsigned i=0;i<960*ch;i++)assert(out[i]==limit(in[i]+((i/ch)%2?.5f:-.5f)));
  }
  s.written=s.consumed+capacity+1;
  m.process(&s,in,out,960,ch,false,added);
  assert(!added&&!memcmp(in,out,960*ch*sizeof(float)));
  s.epoch=0;m.process(&s,in,in,960,ch,false,added);
  assert(!added && s.acknowledged==0 && s.consumed==0);
  s.written=0;s.epoch=6;m.process(&s,in,out,1,ch,false,added);
  s.data[0]=8192;s.written=1;m.process(&s,in,in,960,ch,false,added);
  assert(added&&s.consumed==1&&fabsf(in[0]+.45f)<.0001f&&in[ch]==(ch%2?.7f:-.7f));
  s.data[1]=16384;s.written=2;m.process(&s,nullptr,out,960,ch,true,added);
  assert(added&&out[0]==.5f&&out[ch]==0);
 }
 puts("OK: 10s ring wrap, dry bypass, invalid cursor, silence, in-place, saturation, channel counts, reconnect");
}
