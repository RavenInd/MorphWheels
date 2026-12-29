// One-shot, output-only DSP client. No default node, no capture and no
// changes to the microphone links. PipeWire mixes the extra link at Dota.
#include <pipewire/pipewire.h>
#include <pipewire/filter.h>
#include <atomic>
#include <array>
#include <vector>
#include <string>
#include <cstring>
#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <cerrno>

namespace {
using namespace std::chrono;
struct Target {uint32_t port,link;uint64_t serial,linkSerial;bool seen=false,original=false,joined=false;};
struct Job{
 uint32_t node=0,own=SPA_ID_INVALID,output=SPA_ID_INVALID;
 uint64_t serial=0;
 bool found=false,failed=false,connecting=false;
 std::vector<Target> ports;
 std::vector<int16_t> pcm;
 std::vector<pw_proxy*> links;
 void *port=nullptr;
 std::atomic<bool> armed{false},finished{false},fault{false};
 double cursor=0;
 unsigned drain=0;
};
uint64_t number(const spa_dict* d,const char* key){
 const char* v=d?spa_dict_lookup(d,key):nullptr;
 return v?strtoull(v,nullptr,10):UINT64_MAX;
}
void seen(void* data,uint32_t id,uint32_t,const char* type,uint32_t,const spa_dict* d){
 auto &j=*static_cast<Job*>(data);
 auto serial=number(d,PW_KEY_OBJECT_SERIAL);
 if(!strcmp(type,PW_TYPE_INTERFACE_Node)&&id==j.node)j.found=serial==j.serial;
 if(!strcmp(type,PW_TYPE_INTERFACE_Port)){
  auto owner=number(d,PW_KEY_NODE_ID);
  if(owner==j.own)j.output=id;
  for(auto &t:j.ports)if(id==t.port)t.seen=serial==t.serial&&owner==j.node;
 }
 if(!strcmp(type,PW_TYPE_INTERFACE_Link)){
  const auto dest=number(d,PW_KEY_LINK_INPUT_PORT);
  bool ours=number(d,PW_KEY_LINK_OUTPUT_NODE)==j.own;
  bool match=false;
  for(auto& t:j.ports){
   if(id==t.link && dest==t.port)t.original=serial==t.linkSerial&&number(d,PW_KEY_LINK_INPUT_NODE)==j.node;
   if(!ours && id!=t.link && dest==t.port){j.failed=true;j.armed=false;}
   if(ours && dest==t.port && number(d,PW_KEY_LINK_INPUT_NODE)==j.node && j.connecting){
    match=true;t.joined=true;
   }
  }
  if(ours&&!match){j.failed=true;j.armed=false;}
 }
}
void removed(void* data,uint32_t id){
 auto& j=*static_cast<Job*>(data);
 if(id==j.node||id==j.output||id==j.own)j.failed=true;
 for(auto&t:j.ports)if(id==t.port||id==t.link)j.failed=true;
 for(auto*l:j.links)if(pw_proxy_get_bound_id(l)==id)j.failed=true;
 if(j.failed)j.armed=false;
}
void render(void* data,spa_io_position* position){
 auto& j=*static_cast<Job*>(data);
 if(!position||position->clock.duration>65536){j.fault=true;return;}
 const uint32_t count=position->clock.duration;
 auto* f=static_cast<float*>(pw_filter_get_dsp_buffer(j.port,count));
 if(!f)return;
 memset(f,0,count*sizeof(float));
 if(!j.armed.load()||j.finished.load())return;
 auto rate=position->clock.rate;
 if(rate.denom==0||rate.num==0){j.fault=true;return;}
 double step=48000.*rate.num/rate.denom;
 if(step<.125||step>6.){j.fault=true;return;}
 if(j.cursor>=j.pcm.size()){if(++j.drain>=2)j.finished=true;return;}
 for(uint32_t i=0;i<count && j.cursor<j.pcm.size();++i,j.cursor+=step){
  auto n=size_t(j.cursor);
  auto a=j.pcm[n],b=n+1<j.pcm.size()?j.pcm[n+1]:a;
  f[i]=float((a+(b-a)*(j.cursor-n))*(.8/32768.));
 }
}
int execute(Job& j,pw_loop* loop,pw_filter* f){
 j.port=pw_filter_add_port(f,PW_DIRECTION_OUTPUT,PW_FILTER_PORT_FLAG_MAP_BUFFERS,1,
  pw_properties_new(PW_KEY_FORMAT_DSP,"32 bit float mono audio",PW_KEY_PORT_NAME,"clip",nullptr),nullptr,0);
 if(!j.port||pw_filter_connect(f,PW_FILTER_FLAG_RT_PROCESS,nullptr,0)<0)return 3;
 auto end=steady_clock::now()+milliseconds(1600);
 bool serverError=false;
 auto pump=[&](){
  auto n=pw_loop_iterate(loop,15);
  serverError=(n<0&&n!=-EINTR)||pw_filter_get_state(f,nullptr)==PW_FILTER_STATE_ERROR;
  return !serverError&&!j.failed&&!j.fault.load();
 };
 while((j.own=pw_filter_get_node_id(f))==SPA_ID_INVALID)if(!pump()||steady_clock::now()>end)return 3;
 auto *core=pw_filter_get_core(f);
 auto *reg=pw_core_get_registry(core,PW_VERSION_REGISTRY,0);
 if(!reg)return 3;
 spa_hook listener{};pw_registry_events ev{};ev.version=PW_VERSION_REGISTRY_EVENTS;
 ev.global=seen;ev.global_remove=removed;
 pw_registry_add_listener(reg,&listener,&ev,&j);
 int rc=4;
 while(pump()&&steady_clock::now()<end){
  if(!j.found||j.output==SPA_ID_INVALID)continue;
  bool ready=true,joined=true;
  for(auto&t:j.ports){ready&=t.seen&&t.original;joined&=t.joined;}
  if(!ready)continue;
  if(!j.connecting){
   j.connecting=true;
   for(auto&t:j.ports){
    auto *p=pw_properties_new(PW_KEY_OBJECT_LINGER,"false",nullptr);
    pw_properties_setf(p,PW_KEY_LINK_OUTPUT_NODE,"%u",j.own);
    pw_properties_setf(p,PW_KEY_LINK_OUTPUT_PORT,"%u",j.output);
    pw_properties_setf(p,PW_KEY_LINK_INPUT_NODE,"%u",j.node);
    pw_properties_setf(p,PW_KEY_LINK_INPUT_PORT,"%u",t.port);
    auto* proxy=static_cast<pw_proxy*>(pw_core_create_object(core,"link-factory",PW_TYPE_INTERFACE_Link,PW_VERSION_LINK,&p->dict,0));
    pw_properties_free(p);
    if(!proxy){j.failed=true;break;}
    j.links.push_back(proxy);
   }
  }else if(joined&&pw_filter_get_state(f,nullptr)==PW_FILTER_STATE_STREAMING){
   j.armed=true;
   auto until=steady_clock::now()+milliseconds(1300+j.pcm.size()/48);
   while(!j.finished.load()&&steady_clock::now()<until&&pump()){}
   if(j.finished.load()&&!j.failed&&!j.fault.load()&&!serverError)rc=0;else rc=9;
   break;
  }
 }
 j.armed=false;
 if(rc!=0){
  if(j.fault.load())rc=10;
  else if(serverError)rc=11;
  else if(!j.found)rc=5;
  else if(j.failed)rc=6;
  else if(rc!=9){
   bool ready=true,joined=true;
   for(auto& t:j.ports){ready&=t.seen&&t.original;joined&=t.joined;}
   rc=!ready?6:!j.connecting?4:!joined?7:8;
  }
 }
 spa_hook_remove(&listener);
 for(auto* p:j.links)pw_proxy_destroy(p);
 pw_proxy_destroy(reinterpret_cast<pw_proxy*>(reg));
 return rc;
}
}
int main(int argc,char**argv){
 if(argc<7||argc>11||(argc-3)%4!=0)return 2;
 Job j;j.node=strtoul(argv[1],nullptr,10);j.serial=strtoull(argv[2],nullptr,10);
 for(int i=3;i<argc;i+=4)j.ports.push_back({uint32_t(strtoul(argv[i],nullptr,10)),uint32_t(strtoul(argv[i+2],nullptr,10)),strtoull(argv[i+1],nullptr,10),strtoull(argv[i+3],nullptr,10)});
 j.pcm.resize(480001);
 size_t n=fread(j.pcm.data(),sizeof(int16_t),j.pcm.size(),stdin);
 if(!n||n>480000||ferror(stdin))return 2;
 j.pcm.resize(n);
 pw_init(nullptr,nullptr);
 auto *loop=pw_main_loop_new(nullptr);
 if(!loop)return 3;
 auto *l=pw_main_loop_get_loop(loop);
 pw_loop_enter(l);
 pw_filter_events events{};events.version=PW_VERSION_FILTER_EVENTS;events.process=render;
 auto* f=pw_filter_new_simple(l,"MorphWheels Clip",pw_properties_new(
   PW_KEY_NODE_NAME,"morphwheels.clip",PW_KEY_MEDIA_CLASS,"Stream/Output/Audio",
   PW_KEY_NODE_AUTOCONNECT,"false","node.dont-reconnect","true","node.dont-fallback","true",
   PW_KEY_MEDIA_TYPE,"Audio",PW_KEY_MEDIA_ROLE,"Communication",nullptr),&events,&j);
 int code=f?execute(j,l,f):3;
 if(f)pw_filter_destroy(f);
 pw_loop_leave(l);
 pw_main_loop_destroy(loop);
 pw_deinit();return code;
}
