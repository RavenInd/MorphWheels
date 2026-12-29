"""Characterize cross-install transitions against the real installer functions.

Run from any directory. This reuses the in-memory harness from recovery.py.
The assertions pin the observations on 0.21.1 (tree 292aa6e) and must be changed after fixes.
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
 assert(!removeEffect()&&dll&&reg[journal][L"Installed"]==L"1");
 assert(!reg.count(apo)&&!reg.count(factory)&&!reg[path].count(effect));
 cout<<"U1 binaryMismatch: removal failed AFTER unbind and COM deletion, DLL and Installed=1 remain"<<endl;
 install(false);lighting=true;
 assert(!removeEffect()&&audio&&lighting&&dll&&!reg[path].count(effect)&&reg.count(apo));
 cout<<"U2 off->on: uninstall failed after unbind despite current consent"<<endl;
 install(true);lighting=false;
 auto n=rgbStarts;
 assert(removeEffect()&&lighting&&rgbStarts==n+1);
 cout<<"U2 on->off: uninstall restarted a service stopped before removal"<<endl;
 install(false);scenario=8;
 assert(!removeEffect()&&audio&&dll&&!reg[path].count(effect)&&reg.count(apo));
 cout<<"U2 new dependent: unbound before reporting unsupported dependency"<<endl;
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
