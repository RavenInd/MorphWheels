// SPDX-License-Identifier: MIT
#include <cstdio>
#include <cassert>
#include "apo.cpp"
using Microsoft::WRL::ComPtr;
struct MockHost final : IUnknown {
 ULONG references=1;
 ComPtr<IUnknown> inner;
 HRESULT QueryInterface(REFIID id,void** out) override{
  if(!out)return E_POINTER;
  *out=nullptr;
  if(id==IID_IUnknown){*out=static_cast<IUnknown*>(this);AddRef();return S_OK;}
  return inner?inner->QueryInterface(id,out):E_NOINTERFACE;
 }
 ULONG AddRef()override{return ++references;}
 ULONG Release()override{assert(references>1);return --references;}
};
template<typename T> void* ptr(T* p){return static_cast<void*>(p);}
template<typename T> void verifyInterface(MockHost& host,REFIID iid){
 ComPtr<T> iface;
 assert(host.inner->QueryInterface(iid,reinterpret_cast<void**>(iface.GetAddressOf()))==S_OK);
 assert(host.references==2);
 assert(iface->AddRef()==3&&host.references==3);
 assert(iface->Release()==2&&host.references==2);
 ComPtr<IUnknown> identity;
 assert(iface->QueryInterface(IID_IUnknown,reinterpret_cast<void**>(identity.GetAddressOf()))==S_OK);
 assert(identity.Get()==static_cast<IUnknown*>(&host)&&host.references==3);
 void* out=ptr(&host);
 assert(iface->QueryInterface(GUID_NULL,&out)==E_NOINTERFACE&&!out&&host.references==3);
}
int main(){
 assert(DllCanUnloadNow()==S_OK);
 assert(MorphAudioOfflineTest()==0);
 assert(DllCanUnloadNow()==S_OK);
 {
  ComPtr<IClassFactory> factory;
  MockHost host;
  assert(DllGetClassObject(cls,IID_IClassFactory,reinterpret_cast<void**>(factory.GetAddressOf()))==S_OK);
  auto hr=factory->CreateInstance(&host,IID_IUnknown,reinterpret_cast<void**>(host.inner.GetAddressOf()));
  printf("CreateInstance(outer, IID_IUnknown) = 0x%08X\n",unsigned(hr));
  if(hr!=S_OK)return 10;
  assert(host.references==1&&host.inner.Get()&&host.inner.Get()!=static_cast<IUnknown*>(&host));
  void* out=ptr(&host);
  assert(factory->CreateInstance(&host,baseID,&out)==E_NOINTERFACE&&!out);
  assert(factory->CreateInstance(&host,IID_IUnknown,nullptr)==E_POINTER);
  out=ptr(&host);
  assert(factory->CreateInstance(nullptr,GUID_NULL,&out)==E_NOINTERFACE&&!out);
  assert(factory->LockServer(TRUE)==S_OK);
  assert(factory->LockServer(FALSE)==S_OK);
  factory.Reset();
  assert(DllCanUnloadNow()==S_FALSE);
  {
   ComPtr<IUnknown> again;
   assert(host.inner->QueryInterface(IID_IUnknown,reinterpret_cast<void**>(again.GetAddressOf()))==S_OK);
   assert(again.Get()==host.inner.Get()&&host.references==1);
  }
  for(int i=0;i<200;i++){
   verifyInterface<IAudioProcessingObject>(host,baseID);
   verifyInterface<IAudioProcessingObjectRT>(host,rtID);
   verifyInterface<IAudioProcessingObjectConfiguration>(host,configID);
   verifyInterface<IAudioSystemEffects>(host,fxID);
   verifyInterface<IAudioSystemEffects2>(host,fx2ID);
   assert(host.references==1);
  }
  // Simulated stream through the aggregated object, using the real mixer.
  ComPtr<IAudioProcessingObject> apo;
  ComPtr<IAudioProcessingObjectRT> rt;
  ComPtr<IAudioProcessingObjectConfiguration> cfg;
  assert(host.QueryInterface(baseID,reinterpret_cast<void**>(apo.GetAddressOf()))==S_OK);
  assert(apo->QueryInterface(rtID,reinterpret_cast<void**>(rt.GetAddressOf()))==S_OK);
  assert(apo->QueryInterface(configID,reinterpret_cast<void**>(cfg.GetAddressOf()))==S_OK);
  APOInitSystemEffects2 ctx{};ctx.APOInit.clsid=cls;ctx.APOInit.cbSize=sizeof(ctx);
  assert(apo->Initialize(sizeof(ctx),reinterpret_cast<BYTE*>(&ctx))==S_OK);
  Format format;APO_CONNECTION_DESCRIPTOR desc{};desc.pFormat=&format;desc.u32MaxFrameCount=480;
  for(int cycle=0;cycle<100;++cycle){
   auto dp=&desc;ma::Shared block{};fixture=&block;
   assert(cfg->LockForProcess(1,&dp,1,&dp)==S_OK);fixture=nullptr;
   assert(block.rate.load()==48000);
   assert(ma::exercise(block,[&](float* mic,float* result,ma::u32 frames){
     APO_CONNECTION_PROPERTY in{},out{};
     in.u32BufferFlags=BUFFER_VALID;in.u32ValidFrameCount=frames;
     in.pBuffer=reinterpret_cast<UINT_PTR>(mic);out.pBuffer=reinterpret_cast<UINT_PTR>(result);
     auto ip=&in,op=&out;rt->APOProcess(1,&ip,1,&op);
     return out.u32BufferFlags==BUFFER_VALID&&out.u32ValidFrameCount==frames;
   })==0);
   assert(cfg->UnlockForProcess()==S_OK);
  }
  apo.Reset();cfg.Reset();rt.Reset();
  assert(host.references==1&&DllCanUnloadNow()==S_FALSE);
  host.inner.Reset();
  assert(DllCanUnloadNow()==S_OK);
 }
 assert(LabPipelineTest()==0&&DllCanUnloadNow()==S_OK);
 puts("PASS aggregate: outer identity across five interfaces, inner lifetime, invalid calls, stereo 48 kHz, 100 lock/unlock cycles x 96000 frames, dry tail. Standalone pipeline also passed.");
}
