"""Compile the actual setup and undo control flow against in-memory Win32 doubles.
No registry, device, service or disk installation is performed by the simulated calls."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess
s = Path('install.hpp').read_text()
m = r'''
#include <cassert>
#include <vector>
#include <cstring>
#include <map>
#include <string>
#include <iostream>
#include <cwchar>
using namespace std;
using DWORD=unsigned;
using HMODULE=void*;
#define WINAPI
using HKEY=wstring;
constexpr int KEY_QUERY_VALUE=1,KEY_SET_VALUE=2,REG_MULTI_SZ=3,RRF_RT_REG_SZ=4,
  FILE_ATTRIBUTE_REPARSE_POINT=5,LOAD_LIBRARY_SEARCH_SYSTEM32=6;
constexpr unsigned INVALID_FILE_ATTRIBUTES=~0u;
namespace trial {constexpr unsigned previousABI=0x4D574121,abi=0x4D574122;const wchar_t *journal=L"state",*classId=L"class";
 bool guidString(const wchar_t* p){return wcslen(p)>0;}}
namespace setup {
using Table=map<wstring,wstring>;
map<wstring,Table> reg;
bool folder,dll,audio;
int step,fault;
void point(){if(++step==fault)throw 1;}
void expect(bool ok,const wstring&){if(!ok)throw 2;}
[[noreturn]] void error(const wstring&){throw 3;}
bool admin(){return true;}
struct Key{
 wstring k;
 bool open(wstring x,int=1){k=x;return reg.count(k);}
 void create(wstring x){point();k=x;assert(!reg.count(k));reg[k]={};}
 bool has(wstring x){return reg.at(k).count(x);}
 bool eq(wstring x,wstring y){return has(x)&&reg[k][x]==y;}
 bool eq(wstring x,int,const void*p,DWORD n){return eq(x,wstring((wchar_t*)p,n/sizeof(wchar_t)));}
 void str(wstring x,wstring y){point();reg.at(k)[x]=y;}
 void put(wstring x,int,const void*p,DWORD n){str(x,wstring((wchar_t*)p,n/sizeof(wchar_t)));}
 void num(wstring x,DWORD n){str(x,to_wstring(n));}
 DWORD get(wstring x){return stoul(reg.at(k).at(x));}
 void erase(wstring x){point();reg[k].erase(x);}
 void flush(){point();}
};
bool exists(wstring x){return reg.count(x);}
void drop(wstring x){point();reg.erase(x);}
wstring directory(){return L"dir";}
wstring library(){return L"dll";}
constexpr auto legacyDigest=L"legacy";
bool priorImage(const wstring& h){return h==legacyDigest||h==L"d11";}
struct Embedded{
 void write(wstring)const{point();dll=true;}
 wstring digest()const{return L"known";}
 bool matches(wstring)const{return dll;}
};
bool filePresent(wstring s){return s==L"dir"?folder:dll;}
void checkImage(Key& j,wstring path){
 expect(Embedded().matches(path)&&(!j.has(L"ImageSHA256")||j.eq(L"ImageSHA256",L"known")),L"unknown image");
}
int test(){return 0;}
HMODULE LoadLibraryExW(const wchar_t*,void*,int){point();return (void*)1;}
auto GetProcAddress(void*,const char*){return test;}
void FreeLibrary(void*){}
''' + Path('tests/mock_services.hpp').read_text() + Path('services.hpp').read_text().replace('#pragma once','') + r'''
bool CreateDirectoryW(const wchar_t*,void*){point();return folder=true;}
bool DeleteFileW(const wchar_t*){point();dll=false;return true;}
bool RemoveDirectoryW(const wchar_t*){point();folder=false;return true;}
DWORD GetFileAttributesW(wstring s){return (s==L"dir"?folder:dll)?0:INVALID_FILE_ATTRIBUTES;}

int RegQueryInfoKeyW(wstring k,void*,void*,void*,DWORD* sub,void*,void*,DWORD* vals,void*,void*,void*,void*){
 *sub=0;*vals=reg.at(k).size();return 0;
}
int RegGetValueW(wstring k,void*,wstring x,int,void*,wchar_t* id,DWORD*){wcscpy(id,reg.at(k).at(x).c_str());return 0;}
'''
m+=s[s.index("using trial::journal"):s.index("struct Key {")]
m+=s[s.index("void checkEmpty"):s.index("wstring directory")]
m+=s[s.index("void registerPlugin"):]
m+=r'''
using namespace setup;
int main(){
 int total=0;
 for(scenario=0;scenario<17;scenario++)for(fault=0;fault<144;fault++){
  wstring id=L"dev",base=cap+id,path=base+L"\\FxProperties",log;
  reg.clear();reg[base]={};step=0;audio=true;folder=dll=false;
  lighting=scenario>=6;spontaneous=scenario==14;bool initiallyOn=lighting;
  bool shouldWork=scenario<3||scenario==6||scenario==14||scenario==15||scenario==16;
  bool consent=scenario!=7;
  rgbStops=rgbStarts=audioStops=0;
  if(scenario)reg[path][L"vendor"]=L"stays";
  if(scenario==2){reg[path][modes]=L"existing";reg[path][association]=L"old";}
  if(scenario==3)reg[path][effect]=L"vendor";
  if(scenario==4)reg[path][disabled]=L"1";
  if(scenario==5)reg[path][fxid+L"13"]=L"chain";
  auto orig=reg;
  Install i;Svc service(consent);bool installed=false;
  try{i.begin(id,L"token",service,log,L"S-1-5-21-1-1-1-1001");installed=true;
   if(scenario==16){
    Key j;assert(j.open(trial::journal));service.restore(j,log);
    assert(lighting&&audio&&j.get(L"ResumeAura")==0&&j.get(L"Cycle")==1);
   }
  }catch(const Problem&){}catch(int){}
  if(!shouldWork)assert(!installed&&!i.ours&&!audioStops&&!rgbStops&&!rgbStarts);
  if(shouldWork&&fault==0)assert(installed);
  if(i.ours){
    // Re-create the service wrapper as for the Recover button after a crash.
    Svc cleanup(consent);
    try{undo(cleanup,log);}catch(int){Svc repair(consent);try{undo(repair,log);}catch(int ex){cerr<<"case "<<scenario<<" fault "<<fault<<" step "<<step<<" ex "<<ex<<" audio "<<audio<<" aura "<<lighting<<endl;return 1;}}
  }
  if(!fault&&shouldWork){
   assert(audioStops==2);
   assert(rgbStops==((scenario==14||scenario==16)?2:initiallyOn?1:0));
   assert(rgbStarts==(scenario==16?2:initiallyOn?1:0));
  }
  if(!initiallyOn)assert(!rgbStops&&!rgbStarts);
  if(reg!=orig||!audio||lighting!=initiallyOn||dll||folder){
   cerr<<"rollback "<<scenario<<" fault "<<fault<<" step "<<step<<endl;return 1;
  }
  total++;
 }
 cout<<total<<" setup and recovery runs with simulated registry, DLL and service APIs passed"<<endl;
}
'''
with TemporaryDirectory() as d:
    src=Path(d)/'test.cpp'
    src.write_text(m)
    exe=Path(d)/'test'
    subprocess.run(['g++','-std=c++17',str(src),'-o',str(exe)],check=True)
    subprocess.run([str(exe)],check=True)

