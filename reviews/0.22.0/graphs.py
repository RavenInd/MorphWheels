"""Test an overlapping stream handover, using real Mapping and mock OS calls."""
from pathlib import Path
import subprocess
import tempfile

tests = Path(__file__).resolve().parents[2] / "voice/session/tests"
source = (tests / "diagnosis.cpp").read_text().split("int main(){")[0]
source += r"""
int main(){
 scenario=Good;
 {
  Mapping first,second;
  first.open(guid,48000);
  assert(first.ready());
  data.ring.epoch=1;data.ring.written=3;data.ring.data[0]=32000;
  second.open(guid,44100);
  assert(!first.ready()&&!second.ready());
  second.close();
  assert(first.ready()&&!data.ring.epoch&&!data.ring.written&&data.ring.rate==48000);
 }
 assert(!handles&&!views&&!pinned);
 puts("control: closing the secondary stream restores the primary stream");
 {
  Mapping first,second;
  first.open(guid,48000);
  assert(first.ready());
  data.ring.epoch=1;data.ring.written=3;data.ring.data[0]=32000;
  second.open(guid,44100);
  assert(!first.ready()&&!second.ready());
  first.close();
  assert(data.instances==1&&data.version==trial::abi&&second.ready());
  assert(data.ring.rate==44100&&!data.ring.epoch&&!data.ring.written);
  // The other stream still owns the mapping. Normal mic audio must pass through.
  ma::Mixer mixer;
  const float mic[2]={.125f,-.5f};float out[2]={};
  bool added=true;
  mixer.process(second.ready(),mic,out,1,2,false,added);
  assert(!added&&mic[0]==out[0]&&mic[1]==out[1]);
  Mapping third;
  third.open(guid,48000);
  assert(!third.ready()&&!second.ready());
  second.close();assert(third.ready()&&data.ring.rate==48000);
  data.ring.epoch=1;data.ring.data[0]=8192;data.ring.written=1;
  mixer.process(third.ready(),mic,out,1,2,false,added);
  assert(added&&out[0]==.375f&&out[1]==-.25f);
  puts("A1: sole survivor recovers after two handovers, no old samples, new audio mixed");
 }
 assert(!handles&&!views&&!pinned);
 Mapping fresh;fresh.open(guid,48000);assert(fresh.ready());
 puts("control: opening a fresh graph after all handles close restores mixing");
}
"""
with tempfile.TemporaryDirectory() as tmp:
    cpp = Path(tmp) / "graph.cpp"
    cpp.write_text(source)
    binary = Path(tmp) / "graph"
    subprocess.run(["g++", "-std=c++17", "-I", str(tests), str(cpp), "-o", str(binary)], check=True)
    subprocess.run([str(binary)], check=True)
