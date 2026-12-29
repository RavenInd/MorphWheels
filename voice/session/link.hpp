// SPDX-License-Identifier: MIT
#pragma once
#include "morphaudio/mixer.hpp"
namespace trial {
constexpr wchar_t classId[]=L"{B13D2B68-3421-477A-B66E-6E5D2D2902F9}";
constexpr wchar_t journal[]=L"SOFTWARE\\MorphWheelsMic21";
constexpr wchar_t prefix[]=L"Global\\MorphWheels.Mic21.";
constexpr unsigned abi=0x4D574121;
struct Link {
 ma::Word version,instances,blocks,fail,locks;
 GUID endpoint;
 ma::Shared ring;
};
inline bool guidString(const wchar_t* x){
 if(!x||wcslen(x)!=38||x[0]!=L'{'||x[37]!=L'}')return false;
 for(int i=1;i<37;i++)if((i==9||i==14||i==19||i==24)?x[i]!=L'-':!iswxdigit(x[i]))return false;
 return true;
}
}
