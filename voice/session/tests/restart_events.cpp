// SPDX-License-Identifier: MIT
#include "../restart_events.hpp"
#include <cassert>
#include <thread>
#include <cstdio>
int main(){
 voice::RestartEvents events;
 std::atomic<bool> reserved{false},resume{false};
 std::thread callback([&]{
  events.push(1,[&]{
   reserved.store(true);
   while(!resume.load())std::this_thread::yield();
   return std::uint64_t(100);
  });
 });
 while(!reserved.load())std::this_thread::yield();
 // Immediate veto, but the notification must not be consumed as an
 // invalid timestamp or skipped if the next callback finishes first.
 assert(events.count()==1&&!events.read(0));
 events.push(2,[]{return std::uint64_t(131);});
 assert(events.count()==2&&!events.read(0)&&events.read(1)==((131u<<3)|2));
 resume.store(true);
 callback.join();
 assert(events.read(0)==((100u<<3)|1));
 for(int i=0;i<3;i++)events.push(1,[]{return std::uint64_t(999);});
 assert(events.count()==5&&!events.read(4)&&events.read(0)==((100u<<3)|1));
 assert(voice::edgeReport(voice::EdgeResult::Gap,256,9,2)==0x0209ff05u);
 puts("PASS reserved events, overlapping callbacks, immutable slots, overflow veto");
}
