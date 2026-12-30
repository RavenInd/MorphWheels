// SPDX-License-Identifier: MIT
#define NOMINMAX
#include <windows.h>
#ifndef MA_DRY_LAB
#include <sddl.h>
#endif
#include <mmdeviceapi.h>
#include <audioenginebaseapo.h>
#include <propsys.h>
#include <wrl/client.h>
#include "route.hpp"
#include <cwctype>
#include "link.hpp"
#include <new>
#include "stages.hpp"
#include <cwchar>
#include "morphaudio/mixer.hpp"

namespace {
constexpr GUID cls={0xb13d2b68,0x3421,0x477a,{0xb6,0x6e,0x6e,0x5d,0x2d,0x29,0x02,0xf9}};
constexpr GUID baseID={0xfd7f2b29,0x24d0,0x4b5c,{0xb1,0x77,0x59,0x2c,0x39,0xf9,0xca,0x10}};
constexpr GUID configID={0x0e5ed805,0xaba6,0x49c3,{0x8f,0x9a,0x2b,0x8c,0x88,0x9c,0x4f,0xa8}};
constexpr GUID rtID={0x9e1d6a6d,0xddbc,0x4e95,{0xa4,0xc7,0xad,0x64,0xba,0x37,0x84,0x6c}};
constexpr GUID fxID={0x5fa00f27,0xadd6,0x499a,{0x8a,0x9d,0x6b,0x98,0x52,0x1f,0xa7,0x5b}};
constexpr GUID fx2ID={0xbafe99d2,0x7436,0x44ce,{0x9e,0x0e,0x4d,0x89,0xaf,0xbf,0xff,0x56}};
constexpr GUID ieee={3,0,16,{128,0,0,170,0,56,155,113}};
constexpr PROPERTYKEY endpointKey={{0x1da5d803,0xd492,0x4edd,{0x8c,0x23,0xe0,0xc0,0xff,0xee,0x7f,0x0e}},4};
std::atomic<long> live{0};

// No loader entry point, no per-packet logging. The offline COM test and
// the game cannot send these audiodg control-path notifications.
void traceStep(stages::Step step) noexcept {
#ifndef MA_DRY_LAB
 static const bool isGraphHost=[]{
  wchar_t path[MAX_PATH]{};
  auto n=GetModuleFileNameW(nullptr,path,MAX_PATH);if(!n||n>=MAX_PATH)return false;
  auto slash=wcsrchr(path,L'\\');
  return slash&&_wcsicmp(slash+1,L"audiodg.exe")==0;
 }();
 if(!isGraphHost)return;
 DWORD last=GetLastError();
 wchar_t name[96]{};stages::name(step,name);
 if(auto h=OpenEventW(EVENT_MODIFY_STATE,FALSE,name)){SetEvent(h);CloseHandle(h);}
 SetLastError(last);
#else
 (void)step;
#endif
}

#ifdef MA_DRY_LAB
// In-process test only. No named shared memory or external producer.
thread_local ma::Shared* fixture=nullptr;
struct Mapping{
 ma::Shared* p=nullptr;
 void open(const wchar_t*,UINT32 rate){p=fixture;if(p){p->rate.store(rate);p->signature.store(ma::magic);}}
 ma::Shared* ready(){return p;}
 void close(){p=nullptr;}
};
#else
#include "mapping.hpp"
#endif
bool format(IAudioMediaType* f,UNCOMPRESSEDAUDIOFORMAT& d){
 return f && SUCCEEDED(f->GetUncompressedAudioFormat(&d)) && d.guidFormatType==ieee &&
  d.dwSamplesPerFrame>=1 && d.dwSamplesPerFrame<=32 && d.dwBytesPerSampleContainer==4 &&
  d.dwValidBitsPerSample==32 && d.fFramesPerSecond>=8000 && d.fFramesPerSecond<=192000;
}
bool same(const UNCOMPRESSEDAUDIOFORMAT& a,const UNCOMPRESSEDAUDIOFORMAT& b){
 return a.dwSamplesPerFrame==b.dwSamplesPerFrame&&a.fFramesPerSecond==b.fFramesPerSecond&&(a.dwChannelMask==b.dwChannelMask||!a.dwChannelMask||!b.dwChannelMask);
}
// Control thread only. Use the endpoint in the actual audio graph.
// An unexpected render graph must never open the producer mapping.
bool readEndpoint(IPropertyStore* store,GUID& id){
 if(!store)return false;
 PROPVARIANT v{};
 const HRESULT hr=store->GetValue(endpointKey,&v);
 bool ok=SUCCEEDED(hr)&&v.vt==VT_LPWSTR&&v.pwszVal&&
         wcslen(v.pwszVal)==38&&v.pwszVal[0]==L'{'&&
         SUCCEEDED(CLSIDFromString(v.pwszVal,&id))&&id!=GUID_NULL;
 PropVariantClear(&v);
 return ok;
}
void resolveCapture(IMMDeviceCollection* devices,IPropertyStore* init,bool discovery,wchar_t (&guid)[40]){
 using Microsoft::WRL::ComPtr;
 guid[0]=0;
 if(discovery)return;
 GUID context{},real{};
 bool hasCtx=readEndpoint(init,context);
 // This CLSID is bound exclusively to one capture device. Match the endpoint
 // GUID against the control process as well. Do not guess on conflicting IDs.
 if(devices){
   UINT count=0;ComPtr<IMMDevice> ep;ComPtr<IMMEndpoint> dir;
   if(SUCCEEDED(devices->GetCount(&count))&&count&&SUCCEEDED(devices->Item(count-1,&ep))&&ep){
    EDataFlow flow=eAll;
    if(SUCCEEDED(ep.As(&dir))&&dir&&SUCCEEDED(dir->GetDataFlow(&flow))&&flow!=eCapture)return;
    LPWSTR id=nullptr;
    if(SUCCEEDED(ep->GetId(&id))&&id){
     if(wcsncmp(id,L"{0.0.0.",7)==0){CoTaskMemFree(id);return;}
     auto tail=wcsrchr(id,L'{');
     if(wcsncmp(id,L"{0.0.1.",7)==0&&trial::guidString(tail))CLSIDFromString(tail,&real);
     CoTaskMemFree(id);
    }
   }
 }
 if(real==GUID_NULL&&hasCtx)real=context;
 if(ma::captureRoute(discovery,true,GUID_NULL,real,context))StringFromGUID2(real,guid,40);
}
class Effect final:public IAudioProcessingObject,public IAudioProcessingObjectRT,
 public IAudioProcessingObjectConfiguration,public IAudioSystemEffects2 {
 // This IUnknown owns the inner allocation. The host holds its initial
 // reference. Public interface references go to the controlling unknown.
 class Inner final : public IUnknown {
  Effect* const effect;
  std::atomic<ULONG> refs{1};
 public:
  explicit Inner(Effect* owner) noexcept:effect(owner){}
  HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id,void** pp)override{
   return effect->internalQuery(id,pp);
  }
  ULONG STDMETHODCALLTYPE AddRef()override{return ++refs;}
  ULONG STDMETHODCALLTYPE Release()override{
   const ULONG left=--refs;
   if(!left)delete effect;
   return left;
  }
 } inner{this};
 // Non-owning. Taking a reference to the host here would create a cycle.
 IUnknown* const controller;
 bool initialized=false,locked=false,systemStream=false;
 wchar_t guid[40]={};
 UINT32 channels=0,maxFrames=0;
 Mapping map;
 ma::Mixer mixer{};
 ma::Shared* lastQueue=nullptr;
 HRESULT supports(IAudioMediaType* other,IAudioMediaType* proposed,IAudioMediaType** result){
  if(!proposed)return E_POINTER;
  UNCOMPRESSEDAUDIOFORMAT a{},b{};
  if(other&&!format(other,b))return APOERR_FORMAT_NOT_SUPPORTED;
  if(format(proposed,a)&&(!other||same(a,b))){
   if(result){proposed->AddRef();*result=proposed;}
   if(!locked)channels=a.dwSamplesPerFrame;
   return S_OK;
  }
  if(!other||!result)return APOERR_FORMAT_NOT_SUPPORTED;
  other->AddRef();*result=other;return S_FALSE;
 }
 HRESULT internalQuery(REFIID id,void** pp){
  if(!pp)return E_POINTER;
  *pp=nullptr;
  if(id==IID_IUnknown){
   *pp=static_cast<IUnknown*>(&inner);inner.AddRef();return S_OK;
  }
  if(id==baseID)*pp=static_cast<IAudioProcessingObject*>(this);
  else if(id==rtID)*pp=static_cast<IAudioProcessingObjectRT*>(this);
  else if(id==configID)*pp=static_cast<IAudioProcessingObjectConfiguration*>(this);
  else if(id==fxID)*pp=static_cast<IAudioSystemEffects*>(this);
  else if(id==fx2ID)*pp=static_cast<IAudioSystemEffects2*>(this);
  else return E_NOINTERFACE;
  controller->AddRef();return S_OK;
 }
public:
 explicit Effect(IUnknown* outer=nullptr) noexcept:controller(outer?outer:&inner){++live;}
 ~Effect(){map.close();--live;}
 IUnknown* privateIdentity() noexcept{return &inner;}
 HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id,void** pp)override{
  return controller->QueryInterface(id,pp);
 }
 ULONG STDMETHODCALLTYPE AddRef()override{return controller->AddRef();}
 ULONG STDMETHODCALLTYPE Release()override{return controller->Release();}
 HRESULT STDMETHODCALLTYPE Reset()override{return S_OK;}
 HRESULT STDMETHODCALLTYPE GetLatency(HNSTIME* p)override{if(!p)return E_POINTER;*p=0;return S_OK;}
 HRESULT STDMETHODCALLTYPE GetRegistrationProperties(APO_REG_PROPERTIES** result)override{
  if(!result)return E_POINTER;
  *result=static_cast<APO_REG_PROPERTIES*>(CoTaskMemAlloc(sizeof(APO_REG_PROPERTIES)));
  if(!*result)return E_OUTOFMEMORY;
  auto &r=**result;r={};r.clsid=cls;r.Flags=APO_FLAG(APO_FLAG_DEFAULT|APO_FLAG_INPLACE);
  wcscpy(r.szFriendlyName,L"MorphWheels Microphone 0.22");wcscpy(r.szCopyrightInfo,L"MorphAudio");
  r.u32MajorVersion=0;r.u32MinorVersion=22;
  r.u32MinInputConnections=r.u32MaxInputConnections=r.u32MinOutputConnections=r.u32MaxOutputConnections=1;
  r.u32MaxInstances=0xffffffffu;r.u32NumAPOInterfaces=1;r.iidAPOInterfaceList[0]=baseID;
  return S_OK;
 }
 HRESULT STDMETHODCALLTYPE Initialize(UINT32 size,BYTE* data)override{
  traceStep(stages::Init);
  if(initialized){traceStep(stages::Rejected);return APOERR_ALREADY_INITIALIZED;}
  if(!data||size<sizeof(APOInitBaseStruct)){traceStep(stages::BadSize);return E_INVALIDARG;}
  auto b=reinterpret_cast<APOInitBaseStruct*>(data);
  if(b->cbSize!=size){traceStep(stages::BadSize);return E_INVALIDARG;}
  if(b->clsid!=cls){traceStep(stages::BadClass);return E_INVALIDARG;}
  // The COM class advertises IAudioSystemEffects2. Only known layouts
  // may authorize the mapping. Offline or unknown contexts stay dry.
  if(size==sizeof(APOInitSystemEffects2)){
   APOInitSystemEffects2 ctx{};memcpy(&ctx,data,sizeof(ctx));
   resolveCapture(ctx.pDeviceCollection,ctx.pAPOEndpointProperties,
                  ctx.InitializeForDiscoveryOnly!=FALSE,guid);
   systemStream=!ctx.InitializeForDiscoveryOnly;
   if(!systemStream)traceStep(stages::Discovery);
  }else if(size==sizeof(APOInitSystemEffects)){
   APOInitSystemEffects ctx{};memcpy(&ctx,data,sizeof(ctx));
   resolveCapture(ctx.pDeviceCollection,ctx.pAPOEndpointProperties,false,guid);
   systemStream=true;
  }else traceStep(stages::UnknownLayout);
  if(systemStream){
   traceStep(stages::Stream);
   if(!guid[0])traceStep(stages::EndpointMissing);
  }
  initialized=true;return S_OK;
 }
 HRESULT STDMETHODCALLTYPE GetEffectsList(GUID** out,UINT* n,HANDLE)override{
  if(!out||!n)return E_POINTER;
  *n=0;*out=static_cast<GUID*>(CoTaskMemAlloc(sizeof(GUID)));if(!*out)return E_OUTOFMEMORY;
  **out=cls;*n=1;return S_OK;
 }
 HRESULT STDMETHODCALLTYPE IsInputFormatSupported(IAudioMediaType* a,IAudioMediaType* b,IAudioMediaType** c)override{
  auto h=supports(a,b,c);traceStep(FAILED(h)?stages::InError:stages::InOK);return h;
 }
 HRESULT STDMETHODCALLTYPE IsOutputFormatSupported(IAudioMediaType* a,IAudioMediaType* b,IAudioMediaType** c)override{
  auto h=supports(a,b,c);traceStep(FAILED(h)?stages::OutError:stages::OutOK);return h;
 }
 HRESULT STDMETHODCALLTYPE GetInputChannelCount(UINT32* c)override{if(!c)return E_POINTER;if(!channels)return APOERR_NOT_INITIALIZED;*c=channels;return S_OK;}
 HRESULT STDMETHODCALLTYPE LockForProcess(UINT32 ni,APO_CONNECTION_DESCRIPTOR** in,UINT32 no,APO_CONNECTION_DESCRIPTOR** out)override{
  traceStep(stages::Lock);
  auto hr=prepare(ni,in,no,out);
  if(FAILED(hr))traceStep(stages::LockError);
  return hr;
 }
 HRESULT prepare(UINT32 ni,APO_CONNECTION_DESCRIPTOR** in,UINT32 no,APO_CONNECTION_DESCRIPTOR** out){
  if(!initialized)return APOERR_NOT_INITIALIZED;
  if(locked)return APOERR_APO_LOCKED;
  if(ni!=1||no!=1||!in||!out||!*in||!*out)return E_INVALIDARG;
  UNCOMPRESSEDAUDIOFORMAT a{},b{};
  if(!format((*in)->pFormat,a)||!format((*out)->pFormat,b)||!same(a,b))return APOERR_INVALID_CONNECTION_FORMAT;
  if((*out)->u32MaxFrameCount<(*in)->u32MaxFrameCount)return APOERR_INVALID_OUTPUT_MAXFRAMECOUNT;
  channels=a.dwSamplesPerFrame;maxFrames=(*in)->u32MaxFrameCount;
  mixer={};lastQueue=nullptr;
#ifdef MA_DRY_LAB
  map.open(guid,UINT32(a.fFramesPerSecond));
#else
  // No shared section during COM preflight, format discovery or offline tests.
  if(systemStream)map.open(guid,UINT32(a.fFramesPerSecond));
  else traceStep(stages::Dry);
#endif
  locked=true;return S_OK;
 }
 HRESULT STDMETHODCALLTYPE UnlockForProcess()override{if(!locked)return APOERR_ALREADY_UNLOCKED;locked=false;map.close();return S_OK;}
 UINT32 STDMETHODCALLTYPE CalcInputFrames(UINT32 n)override{return n;}
 UINT32 STDMETHODCALLTYPE CalcOutputFrames(UINT32 n)override{return n;}
 void STDMETHODCALLTYPE APOProcess(UINT32 ni,APO_CONNECTION_PROPERTY** in,UINT32 no,APO_CONNECTION_PROPERTY** out)override{
  if(no!=1||!out||!*out)return;
  auto& d=**out;
  if(!locked||ni!=1||!in||!*in||!d.pBuffer){d.u32BufferFlags=BUFFER_INVALID;d.u32ValidFrameCount=0;return;}
  const auto s=**in;
  if(s.u32ValidFrameCount>maxFrames||(s.u32BufferFlags!=BUFFER_VALID&&s.u32BufferFlags!=BUFFER_SILENT)||(!s.pBuffer&&s.u32BufferFlags!=BUFFER_SILENT)){
   d.u32BufferFlags=BUFFER_INVALID;d.u32ValidFrameCount=0;return;
  }
  bool added=false;
  auto* queue=map.ready();
  if(queue!=lastQueue){lastQueue=queue;mixer={};}
  mixer.process(queue,reinterpret_cast<const float*>(s.pBuffer),reinterpret_cast<float*>(d.pBuffer),
   s.u32ValidFrameCount,channels,s.u32BufferFlags==BUFFER_SILENT,added);
  d.u32ValidFrameCount=s.u32ValidFrameCount;d.u32BufferFlags=added?BUFFER_VALID:s.u32BufferFlags;
 }
};
class Factory final: public IClassFactory{
 std::atomic<ULONG> refs{1};
public:
 Factory(){++live;}
 ~Factory(){--live;}
 HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id,void** p)override{
  if(!p)return E_POINTER;
  *p=nullptr;if(id!=IID_IUnknown&&id!=IID_IClassFactory)return E_NOINTERFACE;
  *p=static_cast<IClassFactory*>(this);AddRef();return S_OK;
 }
 ULONG STDMETHODCALLTYPE AddRef()override{return ++refs;}
 ULONG STDMETHODCALLTYPE Release()override{auto n=--refs;if(!n)delete this;return n;}
 HRESULT STDMETHODCALLTYPE LockServer(BOOL b)override{live+=b?1:-1;return S_OK;}
 HRESULT STDMETHODCALLTYPE CreateInstance(IUnknown* outer,REFIID id,void** p)override{
  traceStep(stages::Instance);
  if(!p){traceStep(stages::NullOutput);return E_POINTER;}
  *p=nullptr;
  traceStep(outer?stages::Aggregated:stages::Standalone);
  if(outer&&id!=IID_IUnknown){traceStep(stages::BadOuterIID);return E_NOINTERFACE;}
  auto effect=new(std::nothrow) Effect(outer);
  if(!effect){traceStep(stages::NoMemory);return E_OUTOFMEMORY;}
  IUnknown* privateId=effect->privateIdentity();
  const HRESULT hr=privateId->QueryInterface(id,p);
  privateId->Release();
  traceStep(SUCCEEDED(hr)?stages::Created:stages::Unsupported);
  return hr;
 }
};
}
STDAPI DllCanUnloadNow(void){return live.load()==0?S_OK:S_FALSE;}
STDAPI DllGetClassObject(REFCLSID c,REFIID i,void** out){
 if(!out)return E_POINTER;
 *out=nullptr;if(c!=cls)return CLASS_E_CLASSNOTAVAILABLE;
 traceStep(stages::Factory);
 auto f=new(std::nothrow) Factory;if(!f){traceStep(stages::NoMemory);return E_OUTOFMEMORY;}
 auto hr=f->QueryInterface(i,out);f->Release();
 traceStep(SUCCEEDED(hr)?stages::FactoryOK:stages::FactoryRefused);
 return hr;
}

#include "offline.hpp"

#ifdef MA_DRY_LAB
#include "morphaudio/labtest.hpp"
extern "C" int __stdcall LabPipelineTest(){
 ma::Shared block{};Format format;Effect fx;
 APOInitBaseStruct init{};init.cbSize=sizeof(init);init.clsid=cls;
 if(FAILED(fx.Initialize(sizeof(init),reinterpret_cast<BYTE*>(&init))))return 20;
 APO_CONNECTION_DESCRIPTOR desc{};desc.pFormat=&format;desc.u32MaxFrameCount=480;
 auto dp=&desc;fixture=&block;
 auto hr=fx.LockForProcess(1,&dp,1,&dp);fixture=nullptr;
 if(FAILED(hr)||block.rate.load()!=48000)return 21;
 auto rc=ma::exercise(block,[&](float* mic,float* result,ma::u32 frames){
  APO_CONNECTION_PROPERTY in{},out{};
  in.u32BufferFlags=BUFFER_VALID;in.u32ValidFrameCount=frames;
  in.pBuffer=reinterpret_cast<UINT_PTR>(mic);out.pBuffer=reinterpret_cast<UINT_PTR>(result);
  auto ip=&in,op=&out;
  fx.APOProcess(1,&ip,1,&op);
  return out.u32BufferFlags==BUFFER_VALID&&out.u32ValidFrameCount==frames;
 });
 if(FAILED(fx.UnlockForProcess()))return 22;
 return rc;
}
#endif
