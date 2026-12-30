#pragma once
#define NOMINMAX
#ifndef _WIN32_WINNT
#define _WIN32_WINNT 0x0a00
#endif
#include <windows.h>
#include <mmdeviceapi.h>
#include <audioclient.h>
#include <endpointvolume.h>
#include <wrl/client.h>
#include <thread>
#include <atomic>
#include <memory>
#include "audio.hpp"
namespace route {
using Microsoft::WRL::ComPtr;
struct Problem {wstring message; HRESULT status=S_OK;};
inline wstring code(HRESULT h){wchar_t buf[18]; swprintf(buf,18,L"0x%08lX",(unsigned long)h);return buf;}
inline void check(HRESULT h,const wchar_t* what){
    if(SUCCEEDED(h))return;
    wstring tip;
    if(h==E_ACCESSDENIED)tip=L" Проверь доступ классических приложений к микрофону в Windows.";
    if(h==AUDCLNT_E_DEVICE_INVALIDATED)tip=L" Обнови список устройств.";
    if(h==AUDCLNT_E_DEVICE_IN_USE)tip=L" Устройство занято другой программой.";
    if(h==AUDCLNT_E_SERVICE_NOT_RUNNING)tip=L" Служба звука Windows не запущена.";
    throw Problem{wstring(what)+L" · "+code(h)+tip,h};
}
struct Apartment {
    Apartment(){check(CoInitializeEx(nullptr,COINIT_APARTMENTTHREADED),L"COM");}
    ~Apartment(){CoUninitialize();}
    Apartment(const Apartment&)=delete;
};
inline ComPtr<IMMDeviceEnumerator> enumerator(){
    ComPtr<IMMDeviceEnumerator> p;
    check(CoCreateInstance(__uuidof(MMDeviceEnumerator),nullptr,CLSCTX_INPROC_SERVER,IID_PPV_ARGS(p.GetAddressOf())),L"Диспетчер устройств");
    return p;
}
inline vector<Device> scan(){
    auto e=enumerator();vector<Device> ds;
    constexpr PROPERTYKEY friendly={{0xa45c254e,0xdf1c,0x4efd,{0x80,0x20,0x67,0xd1,0x46,0xa8,0x50,0xe0}},14};
    for(auto flow:{eCapture}){
        ComPtr<IMMDeviceCollection> collection;
        check(e->EnumAudioEndpoints(flow,DEVICE_STATE_ACTIVE,collection.GetAddressOf()),L"Список аудиоустройств");
        UINT count=0;check(collection->GetCount(&count),L"Число устройств");
        for(UINT i=0;i<count;i++){
            ComPtr<IMMDevice> p;DWORD st=0;LPWSTR id=nullptr;
            if(FAILED(collection->Item(i,p.GetAddressOf()))||FAILED(p->GetState(&st))||FAILED(p->GetId(&id))||!id)continue;
            Device d{id,L"",flow==eCapture,(unsigned)st};CoTaskMemFree(id);
            ComPtr<IPropertyStore> store;
            if(SUCCEEDED(p->OpenPropertyStore(STGM_READ,store.GetAddressOf()))){
                PROPVARIANT val{};if(SUCCEEDED(store->GetValue(friendly,&val))&&val.vt==VT_LPWSTR&&val.pwszVal)d.name=val.pwszVal;
                PropVariantClear(&val);
            }
            for(auto& c:d.name)if(c<L' ')c=L' ';
            if(d.name.empty())d.name=wstring(d.capture?L"Вход ":L"Выход ")+std::to_wstring(i+1)+L" (имя недоступно)";
            ds.push_back(std::move(d));
        }
    }
    std::stable_sort(ds.begin(),ds.end(),[](const Device& a,const Device& b){return a.live()&&!b.live();});
    return ds;
}
inline Format describe(const WAVEFORMATEX& f){
    unsigned tag=f.wFormatTag;
    if(tag==WAVE_FORMAT_EXTENSIBLE&&f.cbSize>=22){
        const auto& ex=reinterpret_cast<const WAVEFORMATEXTENSIBLE&>(f);
        constexpr GUID pcm={1,0,0x10,{0x80,0,0,0xaa,0,0x38,0x9b,0x71}},flt={3,0,0x10,{0x80,0,0,0xaa,0,0x38,0x9b,0x71}};
        tag=ex.SubFormat==pcm?1:(ex.SubFormat==flt?3:0);
    }
    Format out{(unsigned)f.nSamplesPerSec,f.nChannels,f.wBitsPerSample/8u,tag==3};
    if((tag!=1&&tag!=3)||f.wBitsPerSample%8||f.nBlockAlign!=out.bytes*out.channels||!out.valid())
        throw Problem{L"Формат аудиоустройства не поддерживается."};
    return out;
}
struct Stream {
    ComPtr<IMMDevice> endpoint;
    ComPtr<IAudioClient> client;
    ComPtr<IAudioEndpointVolume> volume;
    ComPtr<ISimpleAudioVolume> session;
    Format fmt;
    UINT32 capacity=0;
    bool started=false,voiceMode=false;
    wstring label;
    Stream(IMMDeviceEnumerator* e,const Device& d,wstring& log,bool commOnly=false):label(d.capture?L"Вход":L"Выход"){
        check(e->GetDevice(d.id.c_str(),endpoint.GetAddressOf()),L"Поиск выбранного устройства");
        verifyState();
        endpoint->Activate(__uuidof(IAudioEndpointVolume),CLSCTX_INPROC_SERVER,nullptr,(void**)volume.GetAddressOf());
        // Preserve the DEFAULT stream (no category change) as our first choice.
        // Each failed Initialize retires that client before the next attempt.
        HRESULT last=AUDCLNT_E_UNSUPPORTED_FORMAT;
        auto attempt=[&](bool communications,unsigned requestedRate,unsigned requestedChannels,bool convert)->bool{
            client.Reset();
            check(endpoint->Activate(__uuidof(IAudioClient),CLSCTX_INPROC_SERVER,nullptr,(void**)client.GetAddressOf()),L"Открытие входа");
            wstring line=communications?L"Связь":L"Обычный";
            auto finish=[&](HRESULT hr){
              last=hr;
              if(SUCCEEDED(hr))voiceMode=communications;
              log+=line+L" · "+(SUCCEEDED(hr)?wstring(L"открыт"):code(hr))+L"\r\n";
              if(FAILED(hr)&&hr!=AUDCLNT_E_UNSUPPORTED_FORMAT&&hr!=E_INVALIDARG&&hr!=E_NOTIMPL&&hr!=E_NOINTERFACE)
                  check(hr,L"Открытие потока микрофона");
              return SUCCEEDED(hr);
            };
            if(communications){
                ComPtr<IAudioClient2> extra;
                auto h=client.As(&extra);if(FAILED(h))return finish(h);
                AudioClientProperties prefs{};prefs.cbSize=sizeof(prefs);prefs.eCategory=AudioCategory_Communications;
                h=extra->SetClientProperties(&prefs);if(FAILED(h))return finish(h);
            }
            WAVEFORMATEX specified{},*mix=nullptr;
            if(requestedRate){
                specified.wFormatTag=WAVE_FORMAT_PCM;
                specified.nChannels=WORD(requestedChannels);specified.wBitsPerSample=16;
                specified.nSamplesPerSec=requestedRate;specified.nBlockAlign=WORD(2*requestedChannels);
                specified.nAvgBytesPerSec=specified.nBlockAlign*requestedRate;
            }else{
                auto h=client->GetMixFormat(&mix);
                if(FAILED(h)||!mix)return finish(FAILED(h)?h:AUDCLNT_E_UNSUPPORTED_FORMAT);
            }
            std::unique_ptr<WAVEFORMATEX,decltype(&CoTaskMemFree)> owner(mix,&CoTaskMemFree);
            auto raw=mix?mix:&specified;
            line+=mix?L" · системный":convert?L" · конвертация":L" · PCM";
            line+=L" · "+std::to_wstring(raw->nSamplesPerSec)+L" Гц / "+std::to_wstring(raw->nChannels)+
                L" кан. / "+std::to_wstring(raw->wBitsPerSample)+L" бит";
            try{fmt=describe(*raw);}catch(const Problem&){return finish(AUDCLNT_E_UNSUPPORTED_FORMAT);}
            if(fmt.fp)line+=L" float";
            if(!mix&&!convert){
                WAVEFORMATEX* nearFmt=nullptr;
                HRESULT hr=client->IsFormatSupported(AUDCLNT_SHAREMODE_SHARED,raw,&nearFmt);
                if(hr==S_FALSE&&nearFmt){
                    try{fmt=describe(*nearFmt);}catch(const Problem&){CoTaskMemFree(nearFmt);return finish(AUDCLNT_E_UNSUPPORTED_FORMAT);}
                    line+=L" → "+std::to_wstring(fmt.rate)+L" Гц / "+std::to_wstring(fmt.channels)+L" кан. / "+std::to_wstring(8*fmt.bytes)+L" бит";
                    owner.reset(nearFmt);raw=nearFmt;
                }else{
                    if(nearFmt)CoTaskMemFree(nearFmt);
                    if(hr!=S_OK)return finish(FAILED(hr)?hr:AUDCLNT_E_UNSUPPORTED_FORMAT);
                }
            }
            return finish(client->Initialize(AUDCLNT_SHAREMODE_SHARED,convert?AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM:0,1200000,0,raw,nullptr));
        };
        bool ok=(!commOnly&&attempt(false,0,0,false))||attempt(true,0,0,false);
        for(unsigned rate:{48000u,44100u}){
            for(unsigned channels:{1u,2u})if(!ok)ok=attempt(commOnly,rate,channels,false);
        }
        if(!ok)ok=attempt(commOnly,48000,1,true)||attempt(commOnly,48000,2,true);
        if(!ok)check(last,L"Ни один формат записи не открылся");
        check(client->GetBufferSize(&capacity),L"Размер буфера");
        if(!capacity||capacity>fmt.rate*2)throw Problem{L"Некорректный размер буфера."};
        client->GetService(IID_PPV_ARGS(session.GetAddressOf()));
        verifyVolume();
    }
    void verifyState(){
        DWORD st=0;check(endpoint->GetState(&st),L"Состояние устройства");
        if(st!=DEVICE_STATE_ACTIVE)throw Problem{label+L" недоступен. Обнови список."};
    }
    void verifyVolume(){
        BOOL muted=FALSE;float level=1;
        if(volume&&((SUCCEEDED(volume->GetMute(&muted))&&muted)||(SUCCEEDED(volume->GetMasterVolumeLevelScalar(&level))&&level<=0.0001f)))
            throw Problem{label+L" заглушён или имеет нулевую громкость."};
        if(session&&((SUCCEEDED(session->GetMute(&muted))&&muted)||(SUCCEEDED(session->GetMasterVolume(&level))&&level<=0.0001f)))
            throw Problem{label+L" заглушён для приложения в микшере Windows."};
    }
    void start(){check(client->Start(),L"Начало передачи");started=true;}
    ~Stream(){if(started)client->Stop();}
};
struct Cancelled {};
inline void checkCancel(const std::atomic_bool& flag){if(flag.load())throw Cancelled{};}
}
