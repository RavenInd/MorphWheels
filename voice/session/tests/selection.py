"""Run the helper's real endpoint resolver and effect preflight against fake MMDevices."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess
h=Path("system.hpp").read_text()
src=Path("session.cpp").read_text()
code=r'''
#include "audio.hpp"
#include <cwctype>
#include <cassert>
#include <memory>
using GUID=unsigned;
#include "link.hpp"
using namespace route;
struct Problem{wstring message{};};
void expect(bool ok,const wstring&){if(!ok)throw Problem{};}
#define _wcsicmp wcscasecmp
vector<Device> devices;
vector<Device> scan(){return devices;}
'''
code+=h[h.index("Device chosenInput("):h.index("void guard(")]
code+=r'''
struct E {E* Get(){return this;}};
E enumerator(){return {};}
int mode=0;
bool communications=false;
trial::Link *current=nullptr;
trial::PreviousLink* prior=nullptr;
constexpr int FILE_MAP_READ=4,FALSE=0;
struct Handle{int h=0;};
int OpenFileMappingW(int,int,const wchar_t*){return 1;}
void* MapViewOfFile(int,int,int,int,size_t size){
 if(size==sizeof(trial::PreviousLink))return prior;
 assert(size==sizeof(trial::Link));
 return current;
}
int UnmapViewOfFile(void*){return 1;}
struct Stream{
 E endpoint;
 Stream(E*, const Device&,wstring&,bool comm):endpoint(){communications=comm;}
 void start(){}
};
wstring endpoint(const Device& v){return v.id;}
struct StreamLink{
 explicit StreamLink(const wstring&){}
 wstring name;GUID expected=1;
};
void Sleep(unsigned){
 if(mode==0||mode==3||(mode==1&&communications)){
  if(prior)prior->blocks.fetch_add(1);else current->blocks.fetch_add(1);
 }
}
void guard(E*,bool started){assert(started);if(mode==3)throw Problem{};}
'''
code+=src[src.index('template<class Layout>'):src.index('Device selectMic(')]
code+=r'''
int main(){
 wstring a=L"{12345678-1111-2222-3333-444444444444}",b=L"{00000000-abcd-2222-3333-444444444444}";
 wstring prefix=L"{0.0.1.00000000}.";
 auto rejects=[](const wstring& value){try{chosenInput(value);return false;}catch(const Problem&){return true;}};
 devices={{prefix+a,L"Same name",true,1},{prefix+b,L"Same name",true,1}};
 assert(chosenInput(a).id==prefix+a);
 assert(chosenInput(L"{00000000-ABCD-2222-3333-444444444444}").id==prefix+b);
 assert(rejects(b+L" extra")&&rejects(L"")&&rejects(prefix+b));
 devices[1].state=2;assert(rejects(b));
 devices[1].state=1;devices[1].capture=false;assert(rejects(b));
 devices[1].capture=true;devices.push_back(devices[1]);assert(rejects(b));
 for(mode=0;mode<4;mode++){
  trial::Link link{};current=&link;link.version=trial::abi;link.endpoint=1;
  link.ring.signature.store(ma::magic);
  link.blocks.store(200); // stale history alone must never pass verification
  link.instances.store(1);link.locks.store(1);
  link.ring.rate.store(44100);
  wstring log;
  bool accepted=true;
  try{verifyEffect(chosenInput(a),log);}catch(const Problem&){accepted=false;}
  assert(accepted==(mode<2));
  trial::PreviousLink old{};prior=&old;old.version=trial::previousABI;old.endpoint=1;
  old.instances=1;old.locks=1;old.ring.rate=48000;old.ring.signature=ma::magic;
  accepted=true;
  try{verifyEffect(chosenInput(a),log,true);}catch(const Problem&){accepted=false;}
  assert(accepted==(mode<2));prior=nullptr;
 }
 puts("PASS exact endpoint selection, duplicates, inactive devices, render rejection, live effect, communications fallback, silent and busy input rejection");
}
'''
with TemporaryDirectory() as tmp:
    path=Path(tmp)/"selection.cpp"
    path.write_text(code)
    exe=path.with_suffix("")
    subprocess.run(["g++","-std=c++17","-O2","-Wall","-Wextra","-Werror","-I.",str(path),"-o",str(exe)],check=True)
    subprocess.run([str(exe)],check=True)

