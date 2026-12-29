"""Verify cross-install transitions against the real installer functions.

Run from any directory. This reuses the in-memory harness from recovery.py.
Regression checks for the 0.21.1 review.
No Windows calls are made.
"""
from pathlib import Path
from tempfile import TemporaryDirectory
import os
import subprocess

session = Path(__file__).resolve().parents[2] / "voice/session"
os.chdir(session)
# Keep a single set of fake SCM/registry APIs and exercise the real Install/undo.
scaffold = Path("tests/recovery.py").read_text().split("with TemporaryDirectory() as d:")[0]
env = {}
exec(compile(scaffold, "tests/recovery.py", "exec"), env)
source = env["m"].split("int main(){")[0]
assert "bool matches(wstring){return dll;}" in source
source = source.replace("bool folder,dll,audio;", "bool folder,dll,audio,binaryMismatch;")
source = source.replace("bool matches(wstring){return dll;}", "bool matches(wstring){return dll&&!binaryMismatch;}")
source += r"""
const wstring device=L"dev", base=cap+device, path=base+L"\\FxProperties";
wstring logbook;
void install(bool initial){
 reg.clear();reg[base]={};reg[path][L"vendor"]=L"preserve";
 fault=step=0;audio=true;folder=dll=false;binaryMismatch=false;
 lighting=initial;spontaneous=false;scenario=0;
 rgbStarts=rgbStops=audioStops=0;
 Install run;Svc svc(initial);
 run.begin(device,L"token",svc,logbook,L"test-account");
 Key j;assert(j.open(journal));if(initial)svc.restore(j,logbook);
 j.num(L"Installed",1);j.flush();
 assert(lighting==initial&&audio&&dll&&reg[path].count(effect));
}
bool removeEffect(){
 Svc preview;Svc remove(preview.needsAura());
 try{undo(remove,logbook);return true;}catch(int){}catch(const Problem&){}
 return false;
}
int main(){
 install(true);assert(removeEffect());assert(audio&&lighting&&!dll&&!reg.count(journal));
 cout<<"control: normal matching install/remove succeeded"<<endl;
 install(false);binaryMismatch=true;
 auto snapshot=reg;auto stops=audioStops;
 assert(!removeEffect()&&dll&&reg==snapshot&&audioStops==stops);
 binaryMismatch=false;assert(removeEffect());
 install(true);lighting=false;reg[journal][L"ResumeAura"]=L"1"; // legacy 0.21.1
 reg[factory][L""]=L"foreign";snapshot=reg;
 assert(!removeEffect()&&reg==snapshot&&!lighting&&dll);
 install(false);reg[path][effect]=L"vendor";snapshot=reg;
 assert(!removeEffect()&&reg==snapshot&&dll);
 install(false);reg[apo][L"FriendlyName"]=L"foreign";snapshot=reg;
 assert(!removeEffect()&&reg==snapshot&&dll);
 cout<<"U1: changed DLL, COM, APO or SFX leaves existing installation intact"<<endl;
 install(false);lighting=true;
 assert(removeEffect()&&audio&&lighting&&!dll&&!reg.count(journal));
 assert(rgbStops==1&&rgbStarts==1);
 install(true);lighting=false;reg[journal][L"ResumeAura"]=L"1";
 auto n=rgbStarts;
 assert(removeEffect()&&!lighting&&rgbStarts==n);
 install(false);scenario=8;snapshot=reg;stops=audioStops;
 assert(!removeEffect()&&audio&&dll&&reg==snapshot&&audioStops==stops);
 scenario=0;lighting=true;Svc denied(false);
 try{undo(denied,logbook);assert(false);}catch(int){}catch(const Problem&){}
 assert(reg==snapshot&&lighting&&!rgbStops);
 install(true);audio=false;lighting=false;reg[journal][L"ResumeAura"]=L"1";snapshot=reg;
 assert(!removeEffect()&&reg==snapshot&&!audio&&!lighting);
 cout<<"U2: current service state, dependencies and consent respected"<<endl;
 for(int cut=1;cut<=48;cut++){
  install(false);lighting=true;fault=step+cut;
  if(!removeEffect()){
   if(reg.count(journal)&&reg[journal][L"Installed"]==L"1")
    assert(reg[path].count(effect)&&reg.count(factory)&&reg.count(apo)&&dll);
   fault=0;assert(removeEffect());
  }
  assert(audio&&lighting&&!dll&&!reg.count(journal)&&!reg.count(apo)&&!reg[path].count(effect));
 }
 cout<<"U1/U2: 48 interrupted removal and retry cases passed"<<endl;
 install(false);assert(removeEffect());scenario=0;
 Install next;Svc svc(false);
 // An exception in the next begin() after undo() is equivalent to failing
 // the new device's setup. The orchestrator has no old-profile restore.
 fault=step+1;
 try{next.begin(device,L"other",svc,logbook,L"test-account");assert(false);}catch(int){}
 assert(!reg.count(journal)&&!dll&&!reg[path].count(effect));
 cout<<"U3 modeled replacement failure: previous registration is gone"<<endl;
}
"""
with TemporaryDirectory() as d:
    src = Path(d) / "review.cpp"
    src.write_text(source)
    exe = Path(d) / "review"
    subprocess.run(["g++", "-std=c++17", str(src), "-o", str(exe)], check=True)
    subprocess.run([str(exe)], check=True)
