// SPDX-License-Identifier: MIT
#include "morphaudio/labtest.hpp"
#include <cassert>
int main(){
 ma::Shared s{};ma::Mixer mixer;
 auto cb=[&](float* in,float* out,ma::u32 n){
  bool added=false;mixer.process(&s,in,out,n,2,false,added);return true;
 };
 assert(ma::exercise(s,cb)==0);
 mixer={};
 assert(ma::exercise(s,[&](float* in,float* out,ma::u32 n){cb(in,out,n);out[1]=out[0];return true;})==24);
}
