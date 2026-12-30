"""Exercise the production helper loop, real queue and mixer with simulated WASAPI arrivals."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess
s=Path('session.cpp').read_text()
t=Path('transfer.hpp').read_text()
s=s[s.index('unsigned send('):s.index('bool ask(')]
current=t[t.index(' trial::Link* current('):t.index('template<class Valid')]
t=t[t.index('template<class Valid'):].rstrip()[:-1]
code=r'''
#include "discord.hpp"
#include "box.hpp"
#include "morphaudio/producer.hpp"
#include <cassert>
#include <cstring>
#include <memory>
#include <cwctype>
#include <cstdio>
using GUID=unsigned;
#include "topology.hpp"
using namespace std;
using namespace mw;
using ULONGLONG=unsigned long long;
using P=voice::DiscordPhase;
atomic_bool swapped{false},muted{false},chat{true},offline{false},done{false},denied{false},game{true};
trial::Link l{};
mw::Box b{};
struct Device{};
int endpoint(const Device&){return 0;}
struct Bridge{
 Box* box;
 bool alive(){return !done.load();}
 unsigned localOwner(unsigned){return 0;}
};
// Reuse current() so permission failures never count as a missing section.
constexpr unsigned FILE_MAP_READ=1,FILE_MAP_WRITE=2,ERROR_FILE_NOT_FOUND=2;
constexpr bool FALSE=false;
void* OpenFileMappingW(unsigned,bool,const wchar_t*){return offline||denied?nullptr:&l;}
unsigned GetLastError(){return denied?5:ERROR_FILE_NOT_FOUND;}
void* MapViewOfFile(void* p,unsigned,int,int,size_t){return p;}
struct StreamLink{
 struct {void* h=nullptr;} section;
 trial::Link* link=nullptr;GUID expected{};
 wstring name;
 StreamLink(int){}
 void reset(){link=nullptr;section.h=nullptr;}
'''+current+r'''
struct SessionWatch {
 SessionWatch(const Device&){}
 bool discordConflict(){return chat;}
 voice::State sessions(voice::Recorders* r){
  *r={};
  if(chat)r->chat={25,L"chat"};
  if(game)r->game={11,L"game"};
  return {unsigned(game)+unsigned(chat),game?11u:25u,true};
 }
 voice::State read(trial::Link& l,voice::Recorders* r=nullptr,const voice::Recorder* prior=nullptr){
  const bool changed=swapped.load();
  bool two=chat;
  if(r){
   *r={{11,L"game"},{},false};
   if(two)r->chat={25,changed?L"second":L"chat"};
   r->previousChatInactive=changed&&prior&&prior->id==L"chat"&&prior->pid==25;
  }
  return {two?2u:1u,11,true,muted.load(),1,1,0,ma::magic,48000,l.blocks.load()};
 }
};
bool namedProcess(unsigned p,const wchar_t*){return p==11;}
unsigned foregroundPid(){return 11;}
void Sleep(unsigned n){this_thread::sleep_for(chrono::milliseconds(n));}
// Existing D5 routes with no restart notifications. The live observer
// and its timer path are exercised separately by restart_flow.py.
struct RestartWatch {unsigned target()const{return 0;}
 void clear(){}
 bool pending()const{return false;}
 bool safe()const{return false;}
 P phase(P p)const{return p;}
 bool advance(bool&){return true;}
 void wait(){Sleep(10);}
 bool observe(SessionWatch&,trial::Link&,voice::DiscordTracker&,const voice::State&,const voice::Recorders&,bool){return true;}
};
auto GetTickCount64(){return (ULONGLONG)chrono::duration_cast<chrono::milliseconds>(chrono::steady_clock::now().time_since_epoch()).count();}
void SecureZeroMemory(void* buf,size_t len){memset(buf,0,len);}
'''+t+s+r'''
template<class Predicate> void waitFor(Predicate predicate){auto end=GetTickCount64()+5500;while(!predicate()){assert(GetTickCount64()<end);Sleep(5);}}
void phase(P p){waitFor([&]{return b.discordPhase.load()==unsigned(p);});}
void clip(unsigned seq,unsigned expected){
 b.bytes=19200;memset(b.data,1,b.bytes);b.sequence=seq;
 waitFor([&]{return b.ack==seq;});
 if(b.result!=expected)fprintf(stderr,"clip %u received %u expected %u\n",seq,b.result.load(),expected);
 assert(b.result==expected);
 if(!expected)assert(b.started==seq&&b.blocks>0);
 else assert(b.started!=seq);
}
int main(){
 l.version=trial::abi;l.locks=1;l.instances=1;l.ring.signature=ma::magic;l.ring.rate=48000;
 Bridge br{&b};
 thread mixer([]{
  ma::Mixer engine;float output[960]{};
  while(!done){
   bool added=false;
   if(!offline){engine.process(&l.ring,nullptr,output,480,2,true,added);l.blocks.fetch_add(1);}
   Sleep(10);
  }
 });
 thread helper([&]{run(br,Device{});});
 // Cold start with both apps: no inferred recipient. Dota then Discord.
 b.discord=1;phase(P::Ambiguous);clip(1,12);
 chat=false;phase(P::Solo);phase(P::Join);clip(2,0);
 chat=true;phase(P::Pair);clip(3,13);phase(P::Ready);
 clip(4,0);clip(5,0);
 // Reacquiring a section with the same identifiers must not restore trust.
 offline=true;l.instances=0;phase(P::Ambiguous);
 l.instances=1;offline=false;clip(6,12);
 // Discord first. Access denied cannot establish the no-SFX baseline.
 game=false;offline=true;l.instances=0;denied=true;
 phase(P::Blocked);Sleep(2000);assert(b.discordPhase==unsigned(P::Blocked));
 denied=false;phase(P::ChatSolo);phase(P::ChatFirst);
 l.blocks=0;game=true;l.instances=1;offline=false;
 phase(P::Pair);phase(P::ReadyChatFirst);clip(7,0);clip(8,0);
 // Losing a route blocks PTT in the client. Force direct sends here to
 // check that the helper still refuses requests while waiting for proof.
 b.discord=0;phase(P::Off);clip(9,11);
 b.discord=1;phase(P::Ambiguous);Sleep(2100);clip(10,12);
 swapped=true;phase(P::Recheck);clip(11,13);phase(P::Recovered);clip(12,0);
 muted=true;phase(P::Paused);muted=false;phase(P::Recheck);
 phase(P::Recovered);clip(13,0);
 done=true;helper.join();mixer.join();
 puts("PASS helper loop: both orders, late start, access denied, graph reset, consecutive clips, USB guard, inactive session replacement and unmute");
}
'''
with TemporaryDirectory() as tmp:
    source=Path(tmp)/'discord_flow.cpp'
    source.write_text(code)
    binary=source.with_suffix('')
    subprocess.run(['g++','-O2','-pthread','-std=c++17','-I.','-Wall','-Wextra','-Werror',str(source),'-o',str(binary)],check=True)
    subprocess.run([str(binary)],check=True,timeout=50)
