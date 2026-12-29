// SPDX-License-Identifier: MIT
#define NOMINMAX
#include <windows.h>
#include <mmdeviceapi.h>
#include <audioenginebaseapo.h>
#include <propsys.h>
#include <wrl/client.h>
#include "route.hpp"
#include <sddl.h>
#include <new>
#include <cwchar>
#include "morphaudio/mixer.hpp"

namespace {
constexpr GUID cls={0x9464e883,0xbab4,0x4ffd,{0xb0,0x2d,0x4a,0xe7,0x93,0x51,0x0d,0x33}};
constexpr GUID baseID={0xfd7f2b29,0x24d0,0x4b5c,{0xb1,0x77,0x59,0x2c,0x39,0xf9,0xca,0x10}};
constexpr GUID configID={0x0e5ed805,0xaba6,0x49c3,{0x8f,0x9a,0x2b,0x8c,0x88,0x9c,0x4f,0xa8}};
constexpr GUID rtID={0x9e1d6a6d,0xddbc,0x4e95,{0xa4,0xc7,0xad,0x64,0xba,0x37,0x84,0x6c}};
constexpr GUID fxID={0x5fa00f27,0xadd6,0x499a,{0x8a,0x9d,0x6b,0x98,0x52,0x1f,0xa7,0x5b}};
constexpr GUID fx2ID={0xbafe99d2,0x7436,0x44ce,{0x9e,0x0e,0x4d,0x89,0xaf,0xbf,0xff,0x56}};
constexpr GUID ieee={3,0,16,{128,0,0,170,0,56,155,113}};
constexpr PROPERTYKEY endpointKey={{0x1da5d803,0xd492,0x4edd,{0x8c,0x23,0xe0,0xc0,0xff,0xee,0x7f,0x0e}},4};
std::atomic<long> live{0};

#ifdef MA_DRY_LAB
// In-process test only. No named shared memory or external producer.
thread_local ma::Shared* fixture=nullptr;
struct Mapping{
 ma::Shared* p=nullptr;
 void open(const wchar_t*,UINT32 rate){p=fixture;if(p){p->rate.store(rate);p->signature.store(ma::magic);}}
 void close(){p=nullptr;}
};
#else
struct Mapping{
 HANDLE handle=nullptr;
 ma::Shared* p=nullptr;
 void open(const wchar_t* guid,UINT32 rate){
  if(!*guid)return;
  // Machine provisioning by a trusted signed package must explicitly
  // authorize one user for one endpoint. Missing policy => bypass.
  wchar_t sid[192]={},acl[320]={},name[96]={};
  DWORD sz=sizeof(sid);
  if(RegGetValueW(HKEY_LOCAL_MACHINE,L"SOFTWARE\\MorphAudio\\Capture",guid,RRF_RT_REG_SZ,
      nullptr,sid,&sz)!=ERROR_SUCCESS || wcsncmp(sid,L"S-1-5-21-",9)!=0 ||
      wcsspn(sid,L"S-0123456789")!=wcslen(sid))return;
  swprintf(acl,320,L"D:P(A;;GA;;;SY)(A;;GA;;;LS)(A;;0x0006;;;%ls)",sid);
  swprintf(name,96,L"Global\\MorphAudio.Mic.1.%ls",guid);
  PSECURITY_DESCRIPTOR sd=nullptr;
  if(!ConvertStringSecurityDescriptorToSecurityDescriptorW(acl,SDDL_REVISION_1,&sd,nullptr))return;
  SECURITY_ATTRIBUTES sa{sizeof(sa),sd,FALSE};
  handle=CreateFileMappingW(INVALID_HANDLE_VALUE,&sa,PAGE_READWRITE,0,sizeof(ma::Shared),name);
  auto err=GetLastError();
  LocalFree(sd);
  if(!handle)return;
  if(err==ERROR_ALREADY_EXISTS){close();return;}
  auto raw=MapViewOfFile(handle,FILE_MAP_READ|FILE_MAP_WRITE,0,0,sizeof(ma::Shared));
  if(!raw){close();return;}
  if(!VirtualLock(raw,sizeof(ma::Shared))){UnmapViewOfFile(raw);close();return;}
  p=new(raw) ma::Shared{};
  p->rate.store(rate);
  p->signature.store(ma::magic);
 }
 void close(){
  if(p){p->signature.store(0);VirtualUnlock(p,sizeof(*p));UnmapViewOfFile(p);p=nullptr;}
  if(handle){CloseHandle(handle);handle=nullptr;}
 }
 ~Mapping(){close();}
};
#endif
bool format(IAudioMediaType* f,UNCOMPRESSEDAUDIOFORMAT& d){
 return f && SUCCEEDED(f->GetUncompressedAudioFormat(&d)) && d.guidFormatType==ieee &&
  d.dwSamplesPerFrame>=1 && d.dwSamplesPerFrame<=32 && d.dwBytesPerSampleContainer==4 &&
  d.dwValidBitsPerSample==32 && d.fFramesPerSecond>=8000 && d.fFramesPerSecond<=192000;
}
bool same(const UNCOMPRESSEDAUDIOFORMAT& a,const UNCOMPRESSEDAUDIOFORMAT& b){
 return a.dwSamplesPerFrame==b.dwSamplesPerFrame&&a.fFramesPerSecond==b.fFramesPerSecond&&a.dwChannelMask==b.dwChannelMask;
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
 if(discovery||!devices)return;
 UINT count=0;
 ComPtr<IMMDevice> endpoint;ComPtr<IMMEndpoint> direction;ComPtr<IPropertyStore> props;
 EDataFlow flow=eAll;
 if(FAILED(devices->GetCount(&count))||!count||
    FAILED(devices->Item(count-1,&endpoint))||!endpoint||
    FAILED(endpoint.As(&direction))||!direction||FAILED(direction->GetDataFlow(&flow))||
    flow!=eCapture||FAILED(endpoint->OpenPropertyStore(STGM_READ,&props)))return;
 GUID real{},context{};
 if(!readEndpoint(props.Get(),real))return;
 if(init&&!readEndpoint(init,context))return;
 if(ma::captureRoute(discovery,flow==eCapture,GUID_NULL,real,context))
  StringFromGUID2(real,guid,40);
}
class Effect final:public IAudioProcessingObject,public IAudioProcessingObjectRT,
 public IAudioProcessingObjectConfiguration,public IAudioSystemEffects2 {
 std::atomic<ULONG> refs{1};
 bool initialized=false,locked=false;
 wchar_t guid[40]={};
 UINT32 channels=0,maxFrames=0;
 Mapping map;
 ma::Mixer mixer{};
 HRESULT supports(IAudioMediaType* other,IAudioMediaType* proposed,IAudioMediaType** result){
  if(!proposed||!result)return E_POINTER;
  *result=nullptr;
  UNCOMPRESSEDAUDIOFORMAT a{},b{};
  if(other&&!format(other,b))return APOERR_FORMAT_NOT_SUPPORTED;
  if(format(proposed,a)&&(!other||same(a,b))){proposed->AddRef();*result=proposed;return S_OK;}
  if(!other)return APOERR_FORMAT_NOT_SUPPORTED;
  other->AddRef();*result=other;return S_FALSE;
 }
public:
 Effect(){++live;}
 ~Effect(){map.close();--live;}
 HRESULT STDMETHODCALLTYPE QueryInterface(REFIID id,void** pp)override{
  if(!pp)return E_POINTER;
  *pp=nullptr;
  if(id==IID_IUnknown||id==baseID)*pp=static_cast<IAudioProcessingObject*>(this);
  else if(id==rtID)*pp=static_cast<IAudioProcessingObjectRT*>(this);
  else if(id==configID)*pp=static_cast<IAudioProcessingObjectConfiguration*>(this);
  else if(id==fxID||id==fx2ID)*pp=static_cast<IAudioSystemEffects2*>(this);
  else return E_NOINTERFACE;
  AddRef();return S_OK;
 }
 ULONG STDMETHODCALLTYPE AddRef()override{return ++refs;}
 ULONG STDMETHODCALLTYPE Release()override{auto r=--refs;if(!r)delete this;return r;}
 HRESULT STDMETHODCALLTYPE Reset()override{return S_OK;}
 HRESULT STDMETHODCALLTYPE GetLatency(HNSTIME* p)override{if(!p)return E_POINTER;*p=0;return S_OK;}
 HRESULT STDMETHODCALLTYPE GetRegistrationProperties(APO_REG_PROPERTIES** result)override{
  if(!result)return E_POINTER;
  *result=static_cast<APO_REG_PROPERTIES*>(CoTaskMemAlloc(sizeof(APO_REG_PROPERTIES)));
  if(!*result)return E_OUTOFMEMORY;
  auto &r=**result;r={};r.clsid=cls;r.Flags=APO_FLAG(APO_FLAG_DEFAULT|APO_FLAG_INPLACE);
  wcscpy(r.szFriendlyName,L"MorphAudio Capture");wcscpy(r.szCopyrightInfo,L"MorphAudio");
  r.u32MajorVersion=0;r.u32MinorVersion=1;
  r.u32MinInputConnections=r.u32MaxInputConnections=r.u32MinOutputConnections=r.u32MaxOutputConnections=1;
  r.u32MaxInstances=0xffffffffu;r.u32NumAPOInterfaces=1;r.iidAPOInterfaceList[0]=baseID;
  return S_OK;
 }
 HRESULT STDMETHODCALLTYPE Initialize(UINT32 size,BYTE* data)override{
  if(initialized)return APOERR_ALREADY_INITIALIZED;
  if(!data||size<sizeof(APOInitBaseStruct))return E_INVALIDARG;
  auto b=reinterpret_cast<APOInitBaseStruct*>(data);
  if(b->clsid!=cls||b->cbSize!=size)return E_INVALIDARG;
  // The COM class advertises IAudioSystemEffects2. Only known layouts
  // may authorize the mapping. Offline or unknown contexts stay dry.
  if(size==sizeof(APOInitSystemEffects2)){
   APOInitSystemEffects2 ctx{};memcpy(&ctx,data,sizeof(ctx));
   resolveCapture(ctx.pDeviceCollection,ctx.pAPOEndpointProperties,
                  ctx.InitializeForDiscoveryOnly!=FALSE,guid);
  }else if(size==sizeof(APOInitSystemEffects)){
   APOInitSystemEffects ctx{};memcpy(&ctx,data,sizeof(ctx));
   resolveCapture(ctx.pDeviceCollection,ctx.pAPOEndpointProperties,false,guid);
  }
  initialized=true;return S_OK;
 }
 HRESULT STDMETHODCALLTYPE GetEffectsList(GUID** out,UINT* n,HANDLE)override{
  if(!out||!n)return E_POINTER;
  *n=0;*out=static_cast<GUID*>(CoTaskMemAlloc(sizeof(GUID)));if(!*out)return E_OUTOFMEMORY;
  **out=cls;*n=1;return S_OK;
 }
 HRESULT STDMETHODCALLTYPE IsInputFormatSupported(IAudioMediaType* a,IAudioMediaType* b,IAudioMediaType** c)override{return supports(a,b,c);}
 HRESULT STDMETHODCALLTYPE IsOutputFormatSupported(IAudioMediaType* a,IAudioMediaType* b,IAudioMediaType** c)override{return supports(a,b,c);}
 HRESULT STDMETHODCALLTYPE GetInputChannelCount(UINT32* c)override{if(!c)return E_POINTER;if(!channels)return APOERR_NOT_INITIALIZED;*c=channels;return S_OK;}
 HRESULT STDMETHODCALLTYPE LockForProcess(UINT32 ni,APO_CONNECTION_DESCRIPTOR** in,UINT32 no,APO_CONNECTION_DESCRIPTOR** out)override{
  if(!initialized)return APOERR_NOT_INITIALIZED;
  if(locked)return APOERR_APO_LOCKED;
  if(ni!=1||no!=1||!in||!out||!*in||!*out)return E_INVALIDARG;
  UNCOMPRESSEDAUDIOFORMAT a{},b{};
  if(!format((*in)->pFormat,a)||!format((*out)->pFormat,b)||!same(a,b))return APOERR_INVALID_CONNECTION_FORMAT;
  if((*out)->u32MaxFrameCount<(*in)->u32MaxFrameCount)return APOERR_INVALID_OUTPUT_MAXFRAMECOUNT;
  channels=a.dwSamplesPerFrame;maxFrames=(*in)->u32MaxFrameCount;
  mixer={};map.open(guid,UINT32(a.fFramesPerSecond));locked=true;return S_OK;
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
  mixer.process(map.p,reinterpret_cast<const float*>(s.pBuffer),reinterpret_cast<float*>(d.pBuffer),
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
  if(!p)return E_POINTER;
  *p=nullptr;if(outer)return CLASS_E_NOAGGREGATION;
  auto a=new(std::nothrow) Effect;if(!a)return E_OUTOFMEMORY;
  auto hr=a->QueryInterface(id,p);a->Release();return hr;
 }
};
}
STDAPI DllCanUnloadNow(void){return live.load()==0?S_OK:S_FALSE;}
STDAPI DllGetClassObject(REFCLSID c,REFIID i,void** out){
 if(!out)return E_POINTER;
 *out=nullptr;if(c!=cls)return CLASS_E_CLASSNOTAVAILABLE;
 auto f=new(std::nothrow) Factory;if(!f)return E_OUTOFMEMORY;
 auto hr=f->QueryInterface(i,out);f->Release();return hr;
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
