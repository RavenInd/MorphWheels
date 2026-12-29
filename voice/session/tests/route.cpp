// SPDX-License-Identifier: MIT
#include "../route.hpp"
#include <cassert>
#include <initializer_list>
#include <cstdio>
int main(){
 unsigned cases=0,allowed=0;
 for(int discovery:{0,1})for(int capture:{0,1})
 for(int ep:{0,1,2})for(int init:{0,1,2}){
   bool result=ma::captureRoute(discovery,capture,0,ep,init);
   if(discovery||!capture||!ep||(init&&ep!=init))assert(!result);
   else assert(result);
   cases++;allowed+=result;
 }
 assert(cases==36&&allowed==4);
 std::puts("PASS route: 36 combinations, discovery, render, unverified location or mismatched IDs leave audio dry");
}
