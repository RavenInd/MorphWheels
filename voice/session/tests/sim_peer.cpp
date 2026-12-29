// SPDX-License-Identifier: MIT
// Host-only integration test. A regular temporary file replaces the Win32
// section. The real producer and mixer run in a second process, at 48 kHz.
#include "../box.hpp"
#include "../morphaudio/producer.hpp"
#include <fcntl.h>
#include <sys/mman.h>
#include <unistd.h>
#include <cstdio>
#include <cassert>
#include <cstring>
using namespace std::chrono;
int main(int n,char** argv){
 assert(n==2);
 int f=open(argv[1],O_RDWR);
 assert(f>=0);
 void* mem=mmap(nullptr,sizeof(mw::Box),PROT_READ|PROT_WRITE,MAP_SHARED,f,0);
 assert(mem!=MAP_FAILED);
 close(f);
 auto& b=*new(mem) mw::Box{};
 b.magic.store(mw::version);b.state.store(mw::Active);
 for(unsigned i=0;i<5000&&b.sequence.load()==0;i++)std::this_thread::sleep_for(milliseconds(1));
 auto seq=b.sequence.load(),sz=b.bytes.load();
 assert(seq==1&&mw::validSize(sz)&&sz==2*96000);
 std::vector<ma::s16> data(sz/2);
 memcpy(data.data(),b.data,sz);
 assert(data.front()==8000&&data.back()==-8000);
 // Simulate delayed capture opening after PTT was pressed.
 std::this_thread::sleep_for(milliseconds(230));
 ma::Shared ring{};ring.signature.store(ma::magic);ring.rate.store(48000);
 std::atomic<bool> finish{false};
 std::thread capture([&]{
  ma::Mixer mixer{};
  float input[960]{},output[960]{};
  unsigned pos=0;
  auto tick=steady_clock::now();
  while(!finish.load()){
   bool added=false;
   mixer.process(&ring,input,output,480,2,false,added);
   if(added){
    b.blocks.fetch_add(1);
    for(unsigned i=0;i<480;i++){
     assert(pos<data.size());
     float expected=data[pos++]/32768.f;
     assert(output[i*2]==expected&&output[i*2+1]==expected);
    }
   }
   tick+=milliseconds(10);
   std::this_thread::sleep_until(tick);
  }
  assert(pos==data.size());
 });
 b.started.store(seq);
 int rc=ma::publish(ring,data,[&]{return b.cancel.load()!=seq&&!b.stop.load();});
 finish=true;capture.join();
 assert(rc==0&&b.blocks.load()==200);
 b.result.store(rc);b.ack.store(seq);
 printf("Drained %zu ordered frames on 2 channels (%u blocks)\n",data.size(),b.blocks.load());
 munmap(mem,sizeof(mw::Box));
}
