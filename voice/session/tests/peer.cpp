// SPDX-License-Identifier: MIT
// Standalone, non-elevated test peer. Never calls session(), service control,
// registration, or any Dota or keyboard APIs. Only the transport is exercised.
#include "../session.cpp"
int wmain(int argc,wchar_t** argv){
 if(argc!=3)return 10;
 try{
  std::fputs("Test peer: connecting to client\n",stderr);
  mw::Bridge br;
  br.open(wcstoul(argv[1],nullptr,10),argv[2]);
  auto& b=*br.box;
  b.state.store(mw::Active);
  unsigned done=0;
  while(br.alive()){
   auto id=b.sequence.load();
   if(id==done){Sleep(1);continue;}
   if(!mw::validSize(b.bytes.load())||b.bytes.load()!=960000||b.data[0]!=0x4321||b.data[479999]!=0x1234)return 11;
   if(id==1){
    b.started.store(id); // An ACK without the playback marker is not success.
    Sleep(100);
    b.blocks.store(1000);b.result.store(0);
   }else if(id==2){
    while(br.alive()&&b.cancel.load()!=id)Sleep(1);
    if(b.cancel.load()!=id)return 12;
    b.result.store(9);
   }else return 13;
   done=id;b.ack.store(id);
  }
  b.state.store(mw::Closed);
  return done==2?0:14;
 }catch(const route::Problem& e){
  char message[1024]{};
  WideCharToMultiByte(CP_UTF8,0,e.message.c_str(),-1,message,sizeof(message),nullptr,nullptr);
  std::fprintf(stderr,"Test peer: %s\n",message);
  return 15;
 }
}
