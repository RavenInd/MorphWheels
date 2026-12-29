// SPDX-License-Identifier: MIT
#pragma once
// Small behavioral doubles for Linux unit tests. The Windows build always
// uses real Windows SDK headers. These types do not emulate binary layout.
#include <atomic>
#include <cstdlib>
#include <cstdint>
#include <cstring>
#include <cwchar>
#define __declspec(x)
#define __stdcall
#define STDMETHODCALLTYPE
#define STDAPI HRESULT
#define SUCCEEDED(x) ((x)>=0)
#define FAILED(x) ((x)<0)
using HRESULT=int32_t;using ULONG=uint32_t;using UINT32=uint32_t;using UINT=unsigned;
using BOOL=int;using BYTE=unsigned char;using DWORD=uint32_t;using UINT_PTR=uintptr_t;
using HANDLE=void*;using HNSTIME=int64_t;using LPWSTR=wchar_t*;
constexpr int TRUE=1,FALSE=0,S_OK=0,S_FALSE=1,E_POINTER=-1,E_INVALIDARG=-2,E_OUTOFMEMORY=-3,E_NOTIMPL=-4;
constexpr HRESULT E_NOINTERFACE=HRESULT(0x80004002u),CLASS_E_NOAGGREGATION=HRESULT(0x80040110u),CLASS_E_CLASSNOTAVAILABLE=HRESULT(0x80040111u);
constexpr int APOERR_FORMAT_NOT_SUPPORTED=-11,APOERR_ALREADY_INITIALIZED=-12,APOERR_NOT_INITIALIZED=-13,
 APOERR_APO_LOCKED=-14,APOERR_INVALID_CONNECTION_FORMAT=-15,APOERR_INVALID_OUTPUT_MAXFRAMECOUNT=-16,
 APOERR_ALREADY_UNLOCKED=-17;
struct GUID{uint32_t a;uint16_t b,c;BYTE bytes[8];};
using REFIID=const GUID&;using REFCLSID=const GUID&;
inline bool operator==(REFIID a,REFIID b){return !std::memcmp(&a,&b,sizeof a);}
inline bool operator!=(REFIID a,REFIID b){return !(a==b);}
constexpr GUID GUID_NULL{},IID_IUnknown={0,0,0,{192,0,0,0,0,0,0,70}},IID_IClassFactory={1,0,0,{192,0,0,0,0,0,0,70}};
struct IUnknown{
 virtual HRESULT QueryInterface(REFIID,void**)=0;
 virtual ULONG AddRef()=0;
 virtual ULONG Release()=0;
};
struct IClassFactory:IUnknown{
 virtual HRESULT CreateInstance(IUnknown*,REFIID,void**)=0;
 virtual HRESULT LockServer(BOOL)=0;
};
inline void* CoTaskMemAlloc(size_t n){return malloc(n);}
inline void CoTaskMemFree(void* p){free(p);}
struct PROPERTYKEY{GUID fmtid;DWORD pid;};
struct PROPVARIANT{int vt;wchar_t* pwszVal;};
constexpr int VT_LPWSTR=31;
inline void PropVariantClear(PROPVARIANT*){}
inline HRESULT CLSIDFromString(const wchar_t*,GUID*){return E_NOTIMPL;}
inline int StringFromGUID2(REFIID,wchar_t*,int){return 0;}
struct IPropertyStore:IUnknown{virtual HRESULT GetValue(const PROPERTYKEY&,PROPVARIANT*)=0;};
enum EDataFlow{eRender,eCapture,eAll};
struct IMMDevice:IUnknown{virtual HRESULT GetId(LPWSTR*)=0;};
struct IMMEndpoint:IUnknown{virtual HRESULT GetDataFlow(EDataFlow*)=0;};
struct IMMDeviceCollection:IUnknown{virtual HRESULT GetCount(UINT*)=0;virtual HRESULT Item(UINT,IMMDevice**)=0;};
namespace Microsoft{namespace WRL{
template<typename T>class ComPtr{
 T* p=nullptr;
public:
 ComPtr()=default;
 ComPtr(const ComPtr&)=delete;
 ~ComPtr(){Reset();}
 T* Get()const{return p;}
 T* operator->()const{return p;}
 T** GetAddressOf(){return &p;}
 T** operator&(){Reset();return &p;}
 explicit operator bool()const{return p!=nullptr;}
 void Reset(){auto old=p;p=nullptr;if(old)old->Release();}
 template<typename U>HRESULT As(U**){return E_NOINTERFACE;}
};
}}
using APO_FLAG=unsigned;
constexpr int APO_FLAG_DEFAULT=14,APO_FLAG_INPLACE=1,BUFFER_INVALID=0,BUFFER_VALID=1,BUFFER_SILENT=2;
struct WAVEFORMATEX{};
struct UNCOMPRESSEDAUDIOFORMAT{GUID guidFormatType;DWORD dwSamplesPerFrame,dwBytesPerSampleContainer,dwValidBitsPerSample,dwChannelMask;float fFramesPerSecond;};
struct IAudioMediaType:IUnknown{
 virtual HRESULT IsCompressedFormat(BOOL*)=0;
 virtual HRESULT IsEqual(IAudioMediaType*,DWORD*)=0;
 virtual const WAVEFORMATEX* GetAudioFormat()=0;
 virtual HRESULT GetUncompressedAudioFormat(UNCOMPRESSEDAUDIOFORMAT*)=0;
};
struct APO_REG_PROPERTIES{
 GUID clsid; APO_FLAG Flags; wchar_t szFriendlyName[256],szCopyrightInfo[256];
 UINT32 u32MajorVersion,u32MinorVersion,u32MinInputConnections,u32MaxInputConnections,u32MinOutputConnections,u32MaxOutputConnections,u32MaxInstances,u32NumAPOInterfaces;
 GUID iidAPOInterfaceList[1];
};
struct APOInitBaseStruct{UINT32 cbSize;GUID clsid;};
struct APOInitSystemEffects{APOInitBaseStruct APOInit;IPropertyStore* pAPOEndpointProperties;IPropertyStore* pAPOSystemEffectsProperties;void* pReserved;IMMDeviceCollection* pDeviceCollection;};
struct APOInitSystemEffects2:APOInitSystemEffects{UINT nSoftwareIoDeviceInCollection,nSoftwareIoConnectorIndex;GUID AudioProcessingMode;BOOL InitializeForDiscoveryOnly;};
struct APO_CONNECTION_DESCRIPTOR{IAudioMediaType* pFormat;UINT32 u32MaxFrameCount;};
struct APO_CONNECTION_PROPERTY{UINT_PTR pBuffer;UINT32 u32ValidFrameCount,u32BufferFlags;};
struct IAudioProcessingObject:IUnknown{
 virtual HRESULT Reset()=0;
 virtual HRESULT GetLatency(HNSTIME*)=0;
 virtual HRESULT GetRegistrationProperties(APO_REG_PROPERTIES**)=0;
 virtual HRESULT Initialize(UINT32,BYTE*)=0;
 virtual HRESULT IsInputFormatSupported(IAudioMediaType*,IAudioMediaType*,IAudioMediaType**)=0;
 virtual HRESULT IsOutputFormatSupported(IAudioMediaType*,IAudioMediaType*,IAudioMediaType**)=0;
 virtual HRESULT GetInputChannelCount(UINT32*)=0;
};
struct IAudioProcessingObjectConfiguration:IUnknown{
 virtual HRESULT LockForProcess(UINT32,APO_CONNECTION_DESCRIPTOR**,UINT32,APO_CONNECTION_DESCRIPTOR**)=0;
 virtual HRESULT UnlockForProcess()=0;
};
struct IAudioProcessingObjectRT:IUnknown{
 virtual void APOProcess(UINT32,APO_CONNECTION_PROPERTY**,UINT32,APO_CONNECTION_PROPERTY**)=0;
 virtual UINT32 CalcInputFrames(UINT32)=0;
 virtual UINT32 CalcOutputFrames(UINT32)=0;
};
struct IAudioSystemEffects:IUnknown{};
struct IAudioSystemEffects2:IAudioSystemEffects{virtual HRESULT GetEffectsList(GUID**,UINT*,HANDLE)=0;};
