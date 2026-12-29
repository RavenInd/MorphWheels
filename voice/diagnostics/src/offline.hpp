// SPDX-License-Identifier: MIT
// Invoked only by an isolated diagnostic process. No endpoint, MMDevice,
// COM registration or microphone permissions are used for this dry test.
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
int offlineCycle(){
 using Microsoft::WRL::ComPtr;
 Format format;
 ComPtr<IClassFactory> factory;
 ComPtr<IAudioProcessingObject> apo;
 ComPtr<IAudioProcessingObjectRT> rt;
 ComPtr<IAudioProcessingObjectConfiguration> cfg;
 if(FAILED(DllGetClassObject(cls,IID_IClassFactory,reinterpret_cast<void**>(factory.GetAddressOf()))))return 1;
 if(FAILED(factory->CreateInstance(nullptr,baseID,reinterpret_cast<void**>(apo.GetAddressOf()))) ||
    FAILED(apo->QueryInterface(rtID,reinterpret_cast<void**>(rt.GetAddressOf()))) ||
    FAILED(apo->QueryInterface(configID,reinterpret_cast<void**>(cfg.GetAddressOf()))))return 2;
 APO_REG_PROPERTIES* p=nullptr;
 if(FAILED(apo->GetRegistrationProperties(&p))||!p)return 3;
 bool correct=p->clsid==cls&&p->u32NumAPOInterfaces==1&&p->iidAPOInterfaceList[0]==baseID;
 CoTaskMemFree(p);if(!correct)return 3;
 APOInitBaseStruct info{};info.cbSize=sizeof(info);info.clsid=cls;
 if(FAILED(apo->Initialize(sizeof(info),reinterpret_cast<BYTE*>(&info))))return 4;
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
 return FAILED(cfg->UnlockForProcess())?9:0;
}
}
extern "C" __declspec(dllexport) int __stdcall MorphAudioOfflineTest(){
 for(int i=0;i<100;i++){
  int rc=offlineCycle();if(rc)return rc;
  if(DllCanUnloadNow()!=S_OK)return 10;
 }
 return 0;
}
