"""Win32 lifetime and enumeration failures, with the actual Grant and WriterLease."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess

code = r'''
#define main diagnosisTests
#include "tests/diagnosis.cpp"
#undef main
using BOOL=int;
constexpr int TH32CS_SNAPPROCESS=2,ERROR_NO_MORE_FILES=18;
unsigned error=0, handlesOpen=0;
enum Mode { Alone, OtherHelper, NoAccess, MissingSelf, Partial, Busy, CreateFailed };
Mode mode=Alone;
#define SetLastError(e) (error=(e))
HANDLE CreateMutexW(void*,int,const wchar_t*){
 if(mode==CreateFailed)return nullptr;
 if(mode==Busy||handlesOpen)SetLastError(ERROR_ALREADY_EXISTS);
 ++handlesOpen;return &handlesOpen;
}
unsigned GetCurrentProcessId(){return 42;}
struct PROCESSENTRY32W{unsigned dwSize,th32ProcessID;const wchar_t* szExeFile;};
HANDLE CreateToolhelp32Snapshot(int,int){
 if(mode==NoAccess)return INVALID_HANDLE_VALUE;
 ++handlesOpen;return &handlesOpen;
}
BOOL Process32FirstW(HANDLE,PROCESSENTRY32W* p){
 assert(p->dwSize==sizeof(*p));
 p->th32ProcessID=mode==MissingSelf?13:42;
 p->szExeFile=L"test.exe";return true;
}
BOOL Process32NextW(HANDLE,PROCESSENTRY32W* p){
 if(mode==OtherHelper&&p->th32ProcessID==42){
  p->th32ProcessID=12;p->szExeFile=L"MorphSession.exe";return true;
 }
 SetLastError(mode==Partial?ERROR_ACCESS_DENIED:ERROR_NO_MORE_FILES);return false;
}
void closeFake(HANDLE h){assert(h==&handlesOpen&&handlesOpen);--handlesOpen;}
#define CloseHandle closeFake
#define GetLastError() error
#define _WIN32
#include "topology.hpp"
int main(){
 data.locks=7;data.instances=2;
 auto& s=data.streams[0];s.tag=7;
 auto& q=s.queue;
 q.signature=ma::magic;q.rate=48000;q.reserved=7;q.epoch=1;q.written=480;
 for(auto failure:{OtherHelper,NoAccess,MissingSelf,Partial,Busy,CreateFailed}){
  mode=failure;
  {trial::Grant g;assert(!g.bind(data,7,7));}
  assert(!handlesOpen&&q.reserved==7&&q.epoch==1&&q.written==480);
 }
 mode=Alone;
 {
  trial::Grant owner;
  assert(owner.bind(data,7,7)&&owner.active(data)&&!q.epoch&&!q.written);
  assert(handlesOpen==1);
  q.epoch=1;q.written=121;
  {trial::Grant other;assert(!other.bind(data,7,7));}
  assert(owner.active(data)&&q.epoch==1&&q.written==121&&handlesOpen==1);
 }
 assert(!handlesOpen&&!q.reserved&&!q.epoch);
 puts("PASS R5: simulated Windows handle lifetime, competing helper, access and snapshot failures");
}
'''
with TemporaryDirectory() as tmp:
    source = Path(tmp) / 'writer.cpp'
    source.write_text(code)
    (source.parent / 'tlhelp32.h').touch()
    binary = source.with_suffix('')
    subprocess.run(['g++', '-O2', '-std=c++17', '-I.', '-I', tmp, '-Wall', '-Wextra', '-Werror',
                    str(source), '-o', str(binary)], check=True)
    subprocess.run([str(binary)], check=True, timeout=10)
