#include <pipewire/filter.h>
#include <cassert>
static float buffer[16];
static void* testBuffer(void*,uint32_t n){assert(n<=16);return buffer;}
#define pw_filter_get_dsp_buffer testBuffer
#define main originalMain
#include "../linux/pipewire.cpp"
#undef main
#undef pw_filter_get_dsp_buffer
int main(){
 Job j;
 j.node=3;j.serial=33;j.own=9;
 j.ports.push_back({4,5,44,55});
 auto notify=[&](unsigned id,const char* type,pw_properties* props){
  seen(&j,id,0,type,0,&props->dict);
  pw_properties_free(props);
 };
 notify(3,PW_TYPE_INTERFACE_Node,pw_properties_new(PW_KEY_OBJECT_SERIAL,"333",nullptr));
 assert(!j.found);
 notify(3,PW_TYPE_INTERFACE_Node,pw_properties_new(PW_KEY_OBJECT_SERIAL,"33",nullptr));
 notify(4,PW_TYPE_INTERFACE_Port,pw_properties_new(PW_KEY_OBJECT_SERIAL,"44",PW_KEY_NODE_ID,"3",nullptr));
 notify(5,PW_TYPE_INTERFACE_Link,pw_properties_new(PW_KEY_OBJECT_SERIAL,"55",PW_KEY_LINK_INPUT_NODE,"3",PW_KEY_LINK_INPUT_PORT,"4",PW_KEY_LINK_OUTPUT_NODE,"2",nullptr));
 assert(j.found&&j.ports[0].seen&&j.ports[0].original&&!j.ports[0].joined&&!j.failed);
 j.connecting=true;
 notify(10,PW_TYPE_INTERFACE_Link,pw_properties_new(PW_KEY_LINK_INPUT_NODE,"3",PW_KEY_LINK_INPUT_PORT,"4",PW_KEY_LINK_OUTPUT_NODE,"9",nullptr));
 assert(j.ports[0].joined&&!j.failed);
 spa_io_position pos{};
 pos.clock.duration=8;
 pos.clock.rate={1,96000};
 j.pcm={16384,0,-16384};
 render(&j,&pos);
 assert(!buffer[0]&&!j.cursor);
 j.armed=true;
 render(&j,&pos);
 assert(buffer[0]==.4f&&buffer[1]==.2f&&buffer[2]==0&&buffer[4]==-.4f&&buffer[6]==0);
 render(&j,&pos);render(&j,&pos);
 assert(j.finished);
 removed(&j,5);
 assert(!j.armed&&j.failed);
 j.failed=false;
 notify(11,PW_TYPE_INTERFACE_Link,pw_properties_new(PW_KEY_LINK_INPUT_NODE,"77",PW_KEY_LINK_INPUT_PORT,"88",PW_KEY_LINK_OUTPUT_NODE,"9",nullptr));
 assert(j.failed);
 puts("PASS PipeWire synthetic events, stale serial, DSP mono, resampling, drain, original link loss and unwanted output");
}
