// SPDX-License-Identifier: MIT
#pragma once
#include <atomic>
#include <cstdint>

namespace voice {
// A reservation vetoes transmission immediately. Only a nonzero slot is a
// published notification. A callback never waits, even on another callback.
class RestartEvents {
 std::atomic<unsigned> reserved{0};
 std::atomic<std::uint64_t> slots[4]{};
public:
 unsigned count()const noexcept{return reserved.load();}
 template<class Clock>
 void push(unsigned kind,Clock clock)noexcept{
  const auto index=reserved.fetch_add(1);
  if(index<4)slots[index].store((clock()<<3)|kind);
 }
 std::uint64_t read(unsigned index)const noexcept{
  return index<4?slots[index].load():0;
 }
};

// Low byte is the reason, then elapsed milliseconds, largest sampling gap
// and count of verified reduced-graph observations. No process IDs or PCM.
enum class EdgeResult:unsigned {
 None,Accepted,Publication,Order,Late,Gap,Timeout,Peer,Busy,Graph,
 MissingDrop,TooShort,Format,State,Timer,Continuity,Observer,Extra
};
inline unsigned edgeReport(EdgeResult reason,std::uint64_t lag=0,std::uint64_t gap=0,unsigned checks=0){
 auto byte=[](std::uint64_t n){return unsigned(n<255?n:255);};
 return unsigned(reason)|(byte(lag)<<8)|(byte(gap)<<16)|(byte(checks)<<24);
}
}
