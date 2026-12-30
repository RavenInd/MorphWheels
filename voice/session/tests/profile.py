"""Run the shared startup and installer profile checks without an audio client."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess

fixture = {}
exec(Path('tests/recovery.py').read_text().split('with TemporaryDirectory() as d:')[0], fixture)
src = fixture['m'].split('int main(){')[0]
app = Path('session.cpp').read_text()
src += r'''
namespace mw {
struct Device {wstring id;};
struct Bridge {wstring account=L"account";};
const wstring backupKey=L"backup";
wstring value(const wchar_t* name){return reg.at(journal).at(name);}
bool online=true;
Device chosenInput(const wstring& id){
 if(!online)throw Problem{L"offline"};
 return {id};
}
'''
src += app[app.index('enum class ProfileIssue'):app.index('void playback(')]
src += r'''
}
int main(){
 wstring id=L"dev",base=cap+id,path=base+L"\\FxProperties",log;
 scenario=0;reg.clear();reg[base]={};step=fault=0;audio=true;folder=dll=false;lighting=false;
 mw::Bridge b;
 Svc service(false);Install inst;inst.begin(id,L"token",service,log,b.account);
 Key j;assert(j.open(journal));j.num(L"Installed",1);
 auto good=reg;
 auto check=[&](int expected){
  auto original=reg;
  int writes=step,rc=0;
  try{assert(mw::installedInput(b).id==id);}catch(mw::ProfileIssue issue){rc=int(issue);}
  assert(rc==expected&&reg==original&&step==writes);
  reg=good;
 };
 check(0);
 reg[path][disabled]=L"0";check(0);
 reg[path][disabled]=L"1";check(22);
 reg[journal].erase(L"EffectABI");check(23);
 j.num(L"EffectABI",trial::previousABI);check(23);
 mw::online=false;check(24);mw::online=true;
 reg[path][effect]=L"other";check(25);
 reg[apo].erase(L"APOInterface0");check(25);
 reg[factory].erase(L"ThreadingModel");check(25);
 reg[journal][L"Account"]=L"other";check(25);
 reg[mw::backupKey][L"Ready"]=L"1";check(25);
 dll=false;check(25);
 cout<<"PASS R4: 12 read-only profile checks, no capture or service calls"<<endl;
}
'''
with TemporaryDirectory() as d:
    path=Path(d)/'profile.cpp'
    path.write_text(src)
    subprocess.run(['g++','-std=c++17',str(path),'-o',str(path.with_suffix(''))],check=True)
    subprocess.run([str(path.with_suffix(''))],check=True)
