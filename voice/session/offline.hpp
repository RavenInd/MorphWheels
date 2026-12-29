// SPDX-License-Identifier: MIT
// Invoked by the diagnostic EXE before COM registration and service changes.
// No real endpoint or cross-process mapping is opened during this test.
#include <wrl/client.h>
namespace {
class Format final:public IAudioMediaType{
 ULONG refs=1;
public:
 HRESULT STDMETHODCALLTYPE QueryInterface(REFIID,void** p) override{if(!p)return E_POINTER;*p=nullptr;return E_NOINTERFACE;}
 ULONG STDMETHODCALLTYPE AddRef() override{return ++refs;}
 ULONG STDMETHODCALLTYPE Release() override{return --refs;}
 HRESULT STDMETHODCALLTYPE IsCompressedFormat(BOOL* b) override{if(!b)return E_POINTER;*b=FALSE;return S_OK;}
 HRESULT STDMETHODCALLTYPE IsEqual(IAudioMediaType*,DWORD*) override{return E_NOTIMPL;}
 const WAVEFORMATEX* STDMETHODCALLTYPE GetAudioFormat() override{return nullptr;}
 HRESULT STDMETHODCALLTYPE GetUncompressedAudioFormat(UNCOMPRESSEDAUDIOFORMAT* a) override{
  if(!a)return E_POINTER;
  *a={};a->guidFormatType=ieee;a->dwSamplesPerFrame=2;a->dwBytesPerSampleContainer=4;
  a->dwValidBitsPerSample=32;a->fFramesPerSecond=48000;a->dwChannelMask=3;return S_OK;
 }
};
// Stack-owned controlling unknown, exactly one external owner. Destruction
// of the controller releases the private identity after all public interfaces.
struct CheckController final: IUnknown{
 ULONG refs=1;
 Microsoft::WRL::ComPtr<IUnknown> inner;
 HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id,void** out) override{
  if(!out)return E_POINTER;
  *out=nullptr;
  if(id==IID_IUnknown){
   *out=static_cast<IUnknown*>(this);AddRef();return S_OK;
  }
  return inner?inner->QueryInterface(id,out):E_NOINTERFACE;
 }
 ULONG STDMETHODCALLTYPE AddRef()override{return ++refs;}
 ULONG STDMETHODCALLTYPE Release()override{return --refs;}
};
int offlineCycle(bool aggregate){
 using Microsoft::WRL::ComPtr;
 Format format;
 CheckController host;
 ComPtr<IClassFactory> factory;
 ComPtr<IAudioProcessingObject> apo;
 ComPtr<IAudioProcessingObjectRT> rt;
 ComPtr<IAudioProcessingObjectConfiguration> cfg;
 if(FAILED(DllGetClassObject(cls,IID_IClassFactory,reinterpret_cast<void**>(factory.GetAddressOf()))))return 1;
 if(aggregate){
  if(FAILED(factory->CreateInstance(&host,IID_IUnknown,reinterpret_cast<void**>(host.inner.GetAddressOf())))||
     !host.inner||host.refs!=1)return 13;
  ComPtr<IUnknown> innerId;
  if(FAILED(host.inner->QueryInterface(IID_IUnknown,reinterpret_cast<void**>(innerId.GetAddressOf())))||
     innerId.Get()!=host.inner.Get()||host.refs!=1)return 14;
  if(FAILED(host.QueryInterface(baseID,reinterpret_cast<void**>(apo.GetAddressOf())))||!apo||host.refs!=2)return 15;
  ComPtr<IUnknown> outerId;
  if(FAILED(apo->QueryInterface(IID_IUnknown,reinterpret_cast<void**>(outerId.GetAddressOf())))||
     outerId.Get()!=static_cast<IUnknown*>(&host)||host.refs!=3)return 16;
 }else if(FAILED(factory->CreateInstance(nullptr,baseID,reinterpret_cast<void**>(apo.GetAddressOf())))||!apo)return 2;
 if(FAILED(apo->QueryInterface(rtID,reinterpret_cast<void**>(rt.GetAddressOf()))) ||
    FAILED(apo->QueryInterface(configID,reinterpret_cast<void**>(cfg.GetAddressOf()))))return 2;
 APO_REG_PROPERTIES* p=nullptr;
 if(FAILED(apo->GetRegistrationProperties(&p))||!p)return 3;
 bool correct=p->clsid==cls&&p->u32NumAPOInterfaces==1&&p->iidAPOInterfaceList[0]==baseID;
 CoTaskMemFree(p);if(!correct)return 3;
 if(aggregate){
  if(host.refs!=4)return 17;
  ComPtr<IAudioSystemEffects2> fx;
  if(FAILED(apo->QueryInterface(fx2ID,reinterpret_cast<void**>(fx.GetAddressOf())))||!fx||host.refs!=5)return 18;
  APOInitSystemEffects2 info{};info.APOInit.cbSize=sizeof(info);info.APOInit.clsid=cls;
  info.InitializeForDiscoveryOnly=TRUE;
  if(FAILED(apo->Initialize(sizeof(info),reinterpret_cast<BYTE*>(&info))))return 19;
  GUID* ids=nullptr;UINT count=0;
  auto hr=fx->GetEffectsList(&ids,&count,nullptr);
  bool ok=SUCCEEDED(hr)&&ids&&count==1&&ids[0]==cls;
  CoTaskMemFree(ids);if(!ok)return 20;
 }else{
  APOInitBaseStruct info{};info.cbSize=sizeof(info);info.clsid=cls;
  if(FAILED(apo->Initialize(sizeof(info),reinterpret_cast<BYTE*>(&info))))return 4;
 }
 IAudioMediaType* offered=nullptr;
 if(apo->IsInputFormatSupported(nullptr,&format,nullptr)!=S_OK||
    apo->IsOutputFormatSupported(&format,&format,&offered)!=S_OK||offered!=&format)return 11;
 offered->Release();
 UINT32 channels=0;
 if(apo->GetInputChannelCount(&channels)!=S_OK||channels!=2)return 12;
 APO_CONNECTION_DESCRIPTOR d{};d.pFormat=&format;d.u32MaxFrameCount=32;
 auto dp=&d;
 if(FAILED(cfg->LockForProcess(1,&dp,1,&dp)))return 5;
 float a[64]{},b[64]{};
 for(int i=0;i<64;i++)a[i]=(i-32)/40.f;
 APO_CONNECTION_PROPERTY in{},out{};
 in.u32BufferFlags=BUFFER_VALID;in.u32ValidFrameCount=32;
 in.pBuffer=reinterpret_cast<UINT_PTR>(a);out.pBuffer=reinterpret_cast<UINT_PTR>(b);
 auto ip=&in,op=&out;rt->APOProcess(1,&ip,1,&op);
 if(out.u32BufferFlags!=BUFFER_VALID||out.u32ValidFrameCount!=32||memcmp(a,b,sizeof(a)))return 6;
 in.u32BufferFlags=BUFFER_SILENT;in.pBuffer=0;
 rt->APOProcess(1,&ip,1,&op);
 if(out.u32BufferFlags!=BUFFER_SILENT)return 7;
 for(float x:b)if(x!=0)return 7;
 in.u32ValidFrameCount=33;
 rt->APOProcess(1,&ip,1,&op);
 if(out.u32BufferFlags!=BUFFER_INVALID||out.u32ValidFrameCount!=0)return 8;
 if(FAILED(cfg->UnlockForProcess()))return 9;
 rt.Reset();cfg.Reset();apo.Reset();
 return host.refs==1?0:21;
}
}
extern "C" __declspec(dllexport) int __stdcall MorphAudioOfflineTest(){
 for(int i=0;i<100;i++){
  for(int mode=0;mode<2;++mode){
   int rc=offlineCycle(mode!=0);
   if(rc)return 100*mode+rc;
   if(DllCanUnloadNow()!=S_OK)return 100*mode+10;
  }
 }
 return 0;
}
