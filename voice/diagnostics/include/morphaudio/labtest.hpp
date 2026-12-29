// SPDX-License-Identifier: MIT
#pragma once
#include "mixer.hpp"
namespace ma {
// Two seconds of synthetic mono PCM over stereo input, in 10 ms periods.
// Use an indexed pattern to detect dropped, repeated and out-of-order frames.
template<class Render> int exercise(Shared& block, Render render){
 constexpr u32 frames=480;
 float input[2*frames],output[2*frames]{};
 for(u32 i=0;i<frames;++i){input[i*2]=.25f;input[i*2+1]=-.125f;}
 auto sample=[](u32 i){return s16(int((i*313u+1u)%16381u)-8190);};
 block.epoch.store(1);
 for(u32 pos=0;pos<96000;pos+=frames){
  for(u32 i=0;i<frames;++i)block.data[(pos+i)%capacity]=sample(pos+i);
  block.written.store(pos+frames);
  if(!render(input,output,frames)||block.consumed.load()!=pos+frames||block.acknowledged.load()!=1)return 23;
  for(u32 i=0;i<frames;++i)for(u32 c=0;c<2;c++)
   if(output[i*2+c]!=input[i*2+c]+float(sample(pos+i))/32768.f)return 24;
 }
 // Reset, then verify a one-frame clip followed by dry input.
 block.epoch.store(0);
 block.written.store(0);
 if(!render(input,output,frames))return 25;
 for(u32 i=0;i<2*frames;++i)if(output[i]!=input[i])return 26;
 block.epoch.store(2);block.data[0]=8192;block.written.store(1);
 if(!render(input,output,frames)||output[0]!=.50f||output[1]!=.125f)return 27;
 for(u32 i=2;i<2*frames;++i)if(output[i]!=input[i])return 28;
 if(!render(input,output,frames))return 29;
 for(u32 i=0;i<2*frames;++i)if(output[i]!=input[i])return 30;
 return 0;
}
}
