// SPDX-License-Identifier: MIT
#pragma once
#include <algorithm>
#include <string>
#include <vector>

namespace setup {
// The probe may own exactly one active stream. Unknown or multi-process
// sessions (PID 0) must still prevent starting a test.
struct CaptureUsers {
 std::vector<unsigned long> ids;
 bool probe=false;
 void add(unsigned long pid,unsigned long self,bool started){
  if(started&&pid&&pid==self&&!probe){probe=true;return;}
  if(std::find(ids.begin(),ids.end(),pid)==ids.end())ids.push_back(pid);
 }
 template<class Lookup> std::wstring describe(Lookup name) const{
  if(ids.empty())return L"Windows сообщает, что микрофон занят. Приложение не определено.";
  auto sorted=ids;
  std::sort(sorted.begin(),sorted.end());
  std::wstring text=L"Используют микрофон:";
  unsigned n=0;
  for(auto pid:sorted){
   if(n==6){text+=L"\nЕщё приложений: "+std::to_wstring(ids.size()-n);break;}
   auto label=pid?name(pid):std::wstring{};
   if(label.size()>64)label=label.substr(0,61)+L"…";
   for(auto& c:label)if(c<32||(c>=0x202a&&c<=0x202e)||(c>=0x2066&&c<=0x2069))c=L'?';
   text+=L"\n• "+(label.empty()?std::wstring(L"Неизвестное приложение"):label);
   if(pid)text+=L" (PID "+std::to_wstring(pid)+L")";
   ++n;
  }
  return text;
 }
};

// Poll passively while busy. Require two consecutive clear observations
// before opening the real stream, including after a racing exclusive owner.
struct QuietInput {
 bool clear=false;
 bool sample(bool occupied){
  const bool ready=!occupied&&clear;
  clear=!occupied&&!ready;
  return ready;
 }
};
}
