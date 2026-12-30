// SPDX-License-Identifier: MIT
#pragma once
#include "morphaudio/mixer.hpp"
#include "capture_limits.hpp"
namespace trial {
constexpr wchar_t classId[]=L"{B13D2B68-3421-477A-B66E-6E5D2D2902F9}";
constexpr wchar_t journal[]=L"SOFTWARE\\MorphWheelsMic21";
constexpr wchar_t prefix[]=L"Global\\MorphWheels.Mic21.";
constexpr unsigned previousABI=0x4D574121,abi=0x4D574122;
// Only control data and producer audio. No samples from the microphone.
// Each LockForProcess gets a distinct tag and a private, initially dry queue.
struct Stream {
 ma::Word tag,blocks;
 ma::Shared queue; // reserved is the permitted graph generation, zero disables
};
// This exact prefix can also be read from a verified D11 backup during
// rollback. Its smaller mapping must never be cast to a D12 Link.
struct PreviousLink {
 ma::Word version,instances,blocks,fail,locks;
 GUID endpoint;
 ma::Shared ring;
};
struct Link {
 ma::Word version,instances,blocks,fail,locks;
 GUID endpoint;
 ma::Shared ring; // original single-instance path
 ma::Word flow;
 Stream streams[voice::maxCaptures];
 Stream* find(unsigned tag){
  if(tag)for(auto& stream:streams)if(stream.tag.load()==tag)return &stream;
  return nullptr;
 }
};
static_assert(sizeof(PreviousLink)==offsetof(Link,flow));
inline bool guidString(const wchar_t* x){
 if(!x||wcslen(x)!=38||x[0]!=L'{'||x[37]!=L'}')return false;
 for(int i=1;i<37;i++)if((i==9||i==14||i==19||i==24)?x[i]!=L'-':!iswxdigit(x[i]))return false;
 return true;
}
}
