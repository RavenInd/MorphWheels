from pathlib import Path
s=Path('windows_audio.hpp').read_text()
frag=s[s.index('        // Preserve the DEFAULT'):s.index('        check(client->GetBufferSize')]
a=r'''
#include <memory>
#include <string>
#include <iostream>
#include <cassert>
using namespace std;
using HRESULT=int;using WORD=unsigned short;
enum{S_OK=0,S_FALSE=1,E_NOINTERFACE=-2,E_INVALIDARG=-3,E_NOTIMPL=-4,E_ACCESSDENIED=-5,AUDCLNT_E_UNSUPPORTED_FORMAT=-8,AUDCLNT_SHAREMODE_SHARED=4,AudioCategory_Communications=6,WAVE_FORMAT_PCM=1,AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM=999,CLSCTX_INPROC_SERVER=1};
#define __uuidof(k) 1
bool SUCCEEDED(int h){return h>=0;}bool FAILED(int h){return h<0;}
struct Problem{int code;};
struct WAVEFORMATEX{unsigned wFormatTag=0,nSamplesPerSec=0,nChannels=0,wBitsPerSample=0,nBlockAlign=0,nAvgBytesPerSec=0;};
struct Format{unsigned rate=0,channels=0,bytes=0;bool fp=false;};
struct AudioClientProperties{int cbSize=0,eCategory=0;};
Format describe(const WAVEFORMATEX& w){return {w.nSamplesPerSec,w.nChannels,w.wBitsPerSample/8,false};}
void CoTaskMemFree(WAVEFORMATEX*p){delete p;}
void check(int h,const wchar_t*){if(h<0)throw Problem{h};}
wstring code(int h){return to_wstring(h);}
int scenario=0,activations=0;
struct IAudioClient2{
 bool seenMix=false,changed=false,used=false;
 int SetClientProperties(AudioClientProperties* prop){assert(!seenMix&&prop->eCategory==6);changed=true;return 0;}
 int GetMixFormat(WAVEFORMATEX** p){*p=new WAVEFORMATEX{1,48000,2,32,8,384000};seenMix=true;return 0;}
 int IsFormatSupported(int,WAVEFORMATEX*,WAVEFORMATEX** near){
  if(scenario==3){*near=new WAVEFORMATEX{1,44100,1,16,2,88200};return S_FALSE;}return 0;
 }
 int Initialize(int mode,int cv,int,int,WAVEFORMATEX *w,void*){
  assert(!used&&mode==4&&w->nBlockAlign);used=true;
  switch(scenario){
   case 0:assert(!changed);return 0;
   case 1:if(changed&&seenMix)return 0;break;
   case 2:if(w->wBitsPerSample==16&&w->nChannels==1)return 0;break;
   case 3:if(w->nSamplesPerSec==44100)return 0;break;
   case 4:if(cv==999)return 0;break;
   case 5:return E_ACCESSDENIED;
   case 7:assert(changed);return 0;
   case 8:assert(changed);if(cv==999)return 0;break;
  }
  return AUDCLNT_E_UNSUPPORTED_FORMAT;
 }
};
template<typename T> struct ComPtr{
 T* ptr=nullptr; T* operator->(){return ptr;} void Reset(){delete ptr;ptr=nullptr;}
 void** GetAddressOf(){return (void**)&ptr;}
 int As(ComPtr<T>* t){t->ptr=ptr;return 0;}
};
struct Device{int Activate(int,int,void*,void** addr){activations++;*addr=new IAudioClient2;return 0;}};
struct Stream{
 Device e,*endpoint=&e;
 ComPtr<IAudioClient2> client;wstring log;Format fmt;
 ~Stream(){client.Reset();}
 bool voiceMode=false;
 void open(bool commOnly=false){
'''
b=r'''
 }
};
int main(){
 int expected[]{1,2,3,3,7,1,8,1,6};
 for(scenario=0;scenario<9;scenario++){
  Stream t;activations=0;int result=0;
  try{t.open(scenario>=7);if(scenario>=7)assert(t.voiceMode);}catch(Problem e){result=e.code;}
  assert(result==(scenario==6?-8:scenario==5?-5:0));assert(activations==expected[scenario]);
  if(scenario==3)assert(t.fmt.rate==44100&&t.fmt.channels==1);
  cout<<"WASAPI simulation #"<<scenario<<" passed ("<<activations<<" fresh clients)"<<endl;
 }
}
'''
from tempfile import TemporaryDirectory
import subprocess
with TemporaryDirectory() as d:
    src=Path(d)/"fmt_test.cpp";src.write_text(a+frag+b)
    exe=Path(d)/"fmt_test"
    subprocess.run(["g++","-std=c++17","-O2",str(src),"-o",str(exe)],check=True)
    subprocess.run([str(exe)],check=True)
