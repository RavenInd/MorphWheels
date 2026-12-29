// SPDX-License-Identifier: MIT
#pragma once
#include <cstdint>
namespace ma {
// An endpoint effect is shared. Reject any active capture session of unknown
// or different ownership on this endpoint. This is not OS-level isolation.
struct Owners {
 std::uint32_t expected;
 bool found=false, conflict=false;
 void active(std::uint32_t owner,bool single){
  if(!single || !expected || expected!=owner) conflict=true;
  else found=true;
 }
 bool allowed()const{return found && !conflict;}
};
}
