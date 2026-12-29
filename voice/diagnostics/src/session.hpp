// SPDX-License-Identifier: MIT
#pragma once
#include <mmdeviceapi.h>
#include <audiopolicy.h>
#include <wrl/client.h>
#include <string>
namespace {
using Microsoft::WRL::ComPtr;
// Read session metadata only. No IAudioClient is created or started.
int inspectCapture(DWORD pid){
 ComPtr<IMMDeviceEnumerator> api;
 if(!pid||FAILED(CoCreateInstance(__uuidof(MMDeviceEnumerator),nullptr,CLSCTX_INPROC_SERVER,IID_PPV_ARGS(&api))))return 2;
 ComPtr<IMMDeviceCollection> devices;
 UINT count=0;
 if(FAILED(api->EnumAudioEndpoints(eCapture,DEVICE_STATE_ACTIVE,&devices))||FAILED(devices->GetCount(&count)))return 2;
 for(UINT i=0;i<count;++i){
  ComPtr<IMMDevice> device;
  ComPtr<IAudioSessionManager2> manager;
  ComPtr<IAudioSessionEnumerator> sessions;
  int n=0;
  if(FAILED(devices->Item(i,&device))||
     FAILED(device->Activate(__uuidof(IAudioSessionManager2),CLSCTX_ALL,nullptr,reinterpret_cast<void**>(manager.GetAddressOf())))||
     FAILED(manager->GetSessionEnumerator(&sessions))||FAILED(sessions->GetCount(&n)))continue;
  for(int j=0;j<n;++j){
   ComPtr<IAudioSessionControl> base;
   ComPtr<IAudioSessionControl2> session;
   AudioSessionState state{};
   DWORD owner=0;
   if(FAILED(sessions->GetSession(j,&base))||FAILED(base.As(&session))||
      FAILED(base->GetState(&state))||state!=AudioSessionStateActive||
      session->GetProcessId(&owner)!=S_OK||owner!=pid)continue;
   LPWSTR id=nullptr;
   if(FAILED(device->GetId(&id)))return 2;
   char buf[200]={};int len=WideCharToMultiByte(CP_UTF8,0,id,-1,buf,sizeof(buf),nullptr,nullptr);
   CoTaskMemFree(id);
   if(len<=1)return 2;
   buf[len-1]='\n';DWORD written=0;
   if(!WriteFile(GetStdHandle(STD_OUTPUT_HANDLE),buf,len,&written,nullptr)||written!=DWORD(len))return 2;
   break;
  }
 }
 return 0;
}
}

#include "exclusive.hpp"
namespace {
bool exclusiveCapture(DWORD pid,const wchar_t* guid){
 ComPtr<IMMDeviceEnumerator> api;
 if(!pid||FAILED(CoCreateInstance(__uuidof(MMDeviceEnumerator),nullptr,CLSCTX_INPROC_SERVER,IID_PPV_ARGS(&api))))return false;
 ComPtr<IMMDevice> device;
 std::wstring id=std::wstring(L"{0.0.1.00000000}.")+guid;
 ComPtr<IAudioSessionManager2> manager;
 ComPtr<IAudioSessionEnumerator> sessions;
 int n=0;
 if(FAILED(api->GetDevice(id.c_str(),&device))||
    FAILED(device->Activate(__uuidof(IAudioSessionManager2),CLSCTX_ALL,nullptr,reinterpret_cast<void**>(manager.GetAddressOf())))||
    FAILED(manager->GetSessionEnumerator(&sessions))||FAILED(sessions->GetCount(&n)))return false;
 ma::Owners owners{pid};
 for(int j=0;j<n;++j){
  ComPtr<IAudioSessionControl> base;
  ComPtr<IAudioSessionControl2> session;
  AudioSessionState state{};
  DWORD owner=0;
  if(FAILED(sessions->GetSession(j,&base))||FAILED(base->GetState(&state)))return false;
  if(state!=AudioSessionStateActive)continue;
  if(FAILED(base.As(&session)))return false;
  auto hr=session->GetProcessId(&owner);
  owners.active(owner,hr==S_OK);
 }
 return owners.allowed();
}
}
