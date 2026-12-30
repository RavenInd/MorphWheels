"""Drive the actual transfer and APO queues with simulated sessions and clock."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess

transfer = Path('transfer.hpp').read_text()
watch = Path('watch.hpp').read_text()
code = r'''
#define main diagnosisTests
#include "tests/diagnosis.cpp"
#undef main
#include "restart.hpp"
#include "topology.hpp"
#include "box.hpp"
#include "morphaudio/producer.hpp"
using namespace voice;
using namespace mw;
using ULONGLONG=std::uint64_t;
static ULONGLONG now=10000;
ULONGLONG GetTickCount64(){return now;}
void Sleep(unsigned n){now+=n;}
struct Device{};
Recorders peers;
struct SessionWatch{
 explicit SessionWatch(Device){}
 bool discordConflict(){return false;}
 State sessions(Recorders* r,const Recorder*){
  if(r)*r=peers;
  return State{4,11,true};
 }
''' + watch[watch.index(' voice::State read('):] + r'''
namespace mw {
''' + transfer[transfer.index('template<class Valid,class Focused>'):] + r'''
Box box{};
int main(){
 scenario=Good;
 Mapping game,browser,obs;
 // Three processed streams and a fourth active session bypassing SFX.
 assert(peers.add(true,{11,L"Dota"})&&peers.add(false,{12,L"browser"})&&
        peers.add(false,{13,L"capture"})&&peers.add(false,{15,L"other"}));
 browser.open(guid,48000);game.open(guid,48000);obs.open(guid,48000);
 DiscordTracker tr;
 RestartProof proof;
 trial::StreamEdges edges;
 SessionWatch watcher(Device{});
 auto sample=[&]{
  for(int i=0;i<6;++i){browser.ready();game.ready();obs.ready();}
  now+=60;
  Recorders r;
  auto s=watcher.read(data,&r);
  assert(s.instances==3&&s.perStream&&r.valid(4));
  tr.observe(now,s,r);
  if(proof.started()){
   assert(proof.observe(now,s,r,false)&&edges.progress(data,now));
  }
  return s;
 };
 for(int i=0;i<32;i++)sample();
 auto s=sample();
 assert(!tr.ready(11)&&proof.begin(tr,now,s,peers,false)&&edges.begin(data,3,s.locks));
 for(unsigned i=0;i<2;i++){
  auto gen=s.locks;
  game.close();assert(edges.reduced(data,gen+1));
  game.open(guid,48000);assert(edges.back(data,gen+2,now+45));
  assert(proof.transition({now+10,now+42,now+28,now+35,now+45,4,gen,gen+1,gen+2,4}));
  now+=45;
  for(int j=0;j<66;++j)s=sample();
 }
 assert(edges.confirmed(now)&&!proof.confirm(tr,browser.tag)&&proof.confirm(tr,edges.target));
 assert(tr.target()==game.tag&&tr.ready(11));
 box.discord=1;
 ma::Mixer mixer;
 unsigned received=0;
 const sig::PCM clip(4800,8192);
 bool interrupt=false;
 auto valid=[&]{
  now+=5;
  const float mic[480]={};
  float output[480];bool added=false;
  assert(!browser.ready()&&!obs.ready());
  mixer.process(game.ready(),mic,output,480,1,false,added);
  for(float x:output)if(x!=0){assert(x==.25f);++received;}
  if(interrupt&&received>=960)peers.extra[1].id=L"changed";
  return true;
 };
 auto send=[&](unsigned seq,unsigned target){
  return guardedTransfer(box,Device{},data,seq,clip,11,valid,[]{return 11u;},false,&tr,target);
 };
 assert(send(1,browser.tag)!=0&&!received&&!box.started.load());
 for(unsigned seq=2;seq<=3;seq++){
  received=0;
  // The callback observes a dry interval between commands.
  assert(!game.ready());mixer={};
  assert(send(seq,edges.target)==0);
  assert(received==clip.size()&&box.started==seq&&!game.ready());
 }
 interrupt=true;received=0;mixer={};
 assert(send(4,edges.target)!=0&&received>0&&received<clip.size());
 assert(!tr.ready(11)&&!browser.ready()&&!obs.ready()&&!game.ready());
 puts("PASS D12: four sessions, three real APO queues, two full clips, wrong target refused, peer change cancels playback");
}
'''
with TemporaryDirectory() as tmp:
    source = Path(tmp) / 'targeted.cpp'
    source.write_text(code)
    binary = source.with_suffix('')
    subprocess.run(['g++', '-O2', '-std=c++17', '-I.', '-Wall', '-Wextra', '-Werror',
                    str(source), '-o', str(binary)], check=True)
    subprocess.run([str(binary)], check=True, timeout=10)
