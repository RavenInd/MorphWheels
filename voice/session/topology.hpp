// SPDX-License-Identifier: MIT
#pragma once
#include "link.hpp"
#include "writer.hpp"
#include <array>
namespace trial {
// Index and incarnation must both match. Never select by enumeration order.
struct Topology{
 std::array<unsigned,voice::maxCaptures> tags{};
 unsigned count=0,gen=0;
 bool read(const Link& link,unsigned expected,unsigned generation){
  if(!generation||generation==~0u||expected>tags.size()||link.fail.load()||
     link.locks.load()!=generation||link.instances.load()!=expected)return false;
  gen=generation;count=0;
  for(unsigned i=0;i<tags.size();++i){
   const auto& s=link.streams[i];
   auto id=s.tag.load();tags[i]=id;
   if(!id)continue;
   if(id>generation||s.queue.signature.load()!=ma::magic||s.queue.rate.load()!=48000||
      s.tag.load()!=id)return false;
   for(unsigned j=0;j<i;++j)if(tags[j]==id)return false;
   ++count;
  }
  return count==expected&&link.instances.load()==count&&link.locks.load()==gen&&!link.fail.load();
 }
 bool matches(const Link& link)const{
  Topology fresh;
  return fresh.read(link,count,gen)&&fresh.tags==tags;
 }
 // A down edge removes exactly one known stream. Every other stream stays put.
 unsigned missing(const Topology& smaller)const{
  if(count!=smaller.count+1)return 0;
  unsigned lost=0;
  for(unsigned i=0;i<tags.size();++i){
   if(tags[i]==smaller.tags[i])continue;
   if(lost||!tags[i]||smaller.tags[i])return 0;
   lost=tags[i];
  }
  return lost;
 }
};
}

namespace trial {
// For several SFX, a Dota inactive/active edge must remove exactly one
// incarnation and replace it with a fresh one. The second stop MUST remove
// the replacement. Both stops must preserve every other slot.
struct StreamEdges {
 Topology full{},down{};
 unsigned target=0,first=0,latest=0;
 std::uint64_t moved=0;
 bool begin(const Link& l,unsigned count,unsigned generation){
  *this=StreamEdges{};
  return count==1||full.read(l,count,generation);
 }
 bool multi()const{return full.count>1;}
 bool valid(const Link& l)const{return !multi()||full.matches(l);}
 bool reduced(const Link& l,unsigned generation){
  Topology x;
  if(!multi()||!x.read(l,full.count-1,generation))return false;
  unsigned lost=full.missing(x);
  if(!lost||(target&&lost!=target)||(down.gen&&down.tags!=x.tags))return false;
  down=x;return true;
 }
 bool back(Link& l,unsigned generation,std::uint64_t now){
  if(!multi())return true;
  Topology x;
  if(!down.gen||!x.read(l,full.count,generation)||x.missing(down)!=generation)return false;
  auto* stream=l.find(generation);
  if(!stream)return false;
  full=x;down={};target=generation;
  first=latest=stream->blocks.load();moved=now;
  return true;
 }
 bool progress(Link& l,std::uint64_t now){
  if(!target)return true;
  auto* stream=l.find(target);
  if(!stream||now<moved||now-moved>220)return false;
  const unsigned n=stream->blocks.load();
  if(n<latest)return false;
  if(n!=latest){latest=n;moved=now;}
  return true;
 }
 bool confirmed(std::uint64_t now)const{
  return !multi()||(target&&latest-first>=180&&now>=moved&&now-moved<=100);
 }
};
}

namespace trial {
// Grant exclusively to an existing incarnation in a pinned, unchanged graph.
// On shutdown or graph churn the callback stops reading that queue. Reuse
// of a slot never reuses the grant or the previous producer's data.
struct Grant {
 WriterLease writer;
 Stream* slot=nullptr;
 unsigned tag=0,gen=0;
 Grant()=default;
 Grant(const Grant&)=delete;
 bool bind(Link& link,unsigned target,unsigned generation){
  if(!target||target!=generation||link.instances.load()<2||link.locks.load()!=generation)return false;
  auto* s=link.find(target);
  if(!s||s->queue.signature.load()!=ma::magic||s->queue.rate.load()!=48000)return false;
  if(!writer.acquire())return false;
  auto& q=s->queue;
  auto prior=q.reserved.load();
  if(prior?(prior!=generation||!writer.canRecover()):q.epoch.load()!=0)return false;
  if(s->tag.load()!=target||link.locks.load()!=generation||link.instances.load()<2||link.fail.load())return false;
  // Never briefly drop an orphaned grant to zero: a second producer could
  // claim it in that gap. An epoch of zero makes the callback go dry. The
  // existing preflight requires ten fresh callbacks before publishing PCM.
  if(!q.reserved.compare_exchange_strong(prior,generation))return false;
  slot=s;tag=target;gen=generation;
  if(!active(link))return false;
  q.epoch.store(0);q.written.store(0);q.acknowledged.store(0);q.consumed.store(0);
  return active(link);
 }
 bool active(const Link& link)const{
  return slot&&slot->tag.load()==tag&&slot->queue.reserved.load()==gen&&
         link.locks.load()==gen&&link.instances.load()>1&&!link.fail.load();
 }
 ~Grant(){
  if(!slot||slot->tag.load()!=tag||slot->queue.reserved.load()!=gen)return;
  slot->queue.epoch.store(0);
  auto expected=gen;
  slot->queue.reserved.compare_exchange_strong(expected,0);
 }
};
}
