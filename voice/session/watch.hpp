#pragma once
#include "discord.hpp"
#include "topology.hpp"
inline DWORD foregroundPid(){
 DWORD pid=0;auto win=GetForegroundWindow();if(win)GetWindowThreadProcessId(win,&pid);return pid;
}
// Query only the file name, never access process memory or log the path.
inline wstring processName(DWORD pid){
 if(!pid)return {};
 Handle proc;proc.h=OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION,FALSE,pid);
 if(!proc.h)return {};
 wchar_t path[2048]{};DWORD n=2048;
 if(!QueryFullProcessImageNameW(proc.h,0,path,&n)||!n||n>=2048)return {};
 auto start=wcsrchr(path,L'\\');return start?wstring(start+1):wstring{};
}
inline bool namedProcess(DWORD pid,const wchar_t* wanted){
 return !_wcsicmp(processName(pid).c_str(),wanted);
}
inline bool discordName(const wstring& name){
 return !_wcsicmp(name.c_str(),L"Discord.exe")||!_wcsicmp(name.c_str(),L"DiscordPTB.exe")||
        !_wcsicmp(name.c_str(),L"DiscordCanary.exe");
}
inline wstring sessionIdentity(IAudioSessionControl2* session){
 LPWSTR id=nullptr;
 auto hr=session->GetSessionInstanceIdentifier(&id);
 std::unique_ptr<wchar_t,decltype(&CoTaskMemFree)> freeId(id,CoTaskMemFree);
 return hr==S_OK&&id?wstring(id):wstring{};
}
inline void identify(voice::Recorders& owners,IAudioSessionControl2* session,DWORD pid){
 const auto name=processName(pid);
 if(name.empty()){owners.unknown=true;return;}
 owners.add(!_wcsicmp(name.c_str(),L"dota2.exe"),{pid,sessionIdentity(session)});
}
struct SessionWatch{
 // These two IDs explain an ordinary refusal. Paired playback uses the
 // full session identities and the continuous graph in DiscordTracker.
 DWORD owners[2]{};
 bool discordConflict()const{
  for(const auto id:owners){
   if(id&&discordName(processName(id)))return true;
  }
  return false;
 }
 ComPtr<IMMDevice> input;
 ComPtr<IAudioEndpointVolume> volume;
 explicit SessionWatch(const Device& d){
  auto e=enumerator();
  check(e->GetDevice(d.id.c_str(),input.GetAddressOf()),L"Выбранный вход");
  check(input->Activate(__uuidof(IAudioEndpointVolume),CLSCTX_INPROC_SERVER,nullptr,
          reinterpret_cast<void**>(volume.GetAddressOf())),L"Состояние Mute");
 }
 voice::State sessions(voice::Recorders* clients,const voice::Recorder* prior=nullptr){
  if(clients)*clients={};
  voice::State state{};
  owners[0]=owners[1]=0;
  DWORD online=0;check(input->GetState(&online),L"Состояние входа");
  expect(online==DEVICE_STATE_ACTIVE,L"Микрофон отключён.");
  BOOL muted=FALSE;float level=0;
  check(volume->GetMute(&muted),L"Mute микрофона");
  check(volume->GetMasterVolumeLevelScalar(&level),L"Громкость микрофона");
  state.muted=muted||!(level>0);
  ComPtr<IAudioSessionManager2> manager;ComPtr<IAudioSessionEnumerator> all;
  check(input->Activate(__uuidof(IAudioSessionManager2),CLSCTX_ALL,nullptr,
       reinterpret_cast<void**>(manager.GetAddressOf())),L"Сеансы микрофона");
  check(manager->GetSessionEnumerator(&all),L"Список сеансов микрофона");
  int count=0;check(all->GetCount(&count),L"Количество сеансов микрофона");
  for(int i=0;i<count;++i){
   ComPtr<IAudioSessionControl> s;ComPtr<IAudioSessionControl2> s2;
   check(all->GetSession(i,&s),L"Проверка сеанса");
   AudioSessionState current;check(s->GetState(&current),L"Состояние сеанса");
   if(current!=AudioSessionStateActive){
    // Missing from an enumeration does not establish that an old session
    // ended. Require the exact inactive instance, including its owner.
    if(prior&&clients&&current==AudioSessionStateInactive&&SUCCEEDED(s.As(&s2))){
     DWORD pid=0;
     if(s2->GetProcessId(&pid)==S_OK&&pid==prior->pid&&sessionIdentity(s2.Get())==prior->id){
      AudioSessionState again;
      if(s->GetState(&again)==S_OK&&again==AudioSessionStateInactive)
       clients->previousChatInactive=true;
      else clients->unknown=true;
     }
    }
    continue;
   }
   if(++state.active>voice::maxCaptures){if(clients)clients->unknown=true;break;}
   DWORD pid=0;
   state.singleProcess=SUCCEEDED(s.As(&s2))&&s2->GetProcessId(&pid)==S_OK&&pid!=0;
   state.owner=pid;
   if(state.singleProcess&&state.active<=2)owners[state.active-1]=pid;
   if(clients){
    if(state.singleProcess)identify(*clients,s2.Get(),pid);
    else clients->unknown=true;
   }else if(state.active>1)break;
  }
  return state;
 }
 voice::State read(trial::Link& link,voice::Recorders* clients=nullptr,const voice::Recorder* prior=nullptr){
  auto state=sessions(clients,prior);
  state.locks=link.locks.load();state.instances=link.instances.load();state.fail=link.fail.load();
  state.signature=link.ring.signature.load();state.rate=link.ring.rate.load();state.blocks=link.blocks.load();
  if(clients&&state.instances>1&&state.instances<=state.active){
   trial::Topology graph;
   if(graph.read(link,state.instances,state.locks)){
    state.perStream=true;state.rate=48000;state.signature=ma::magic;
    state.blocks=link.flow.load();
   }
  }
  return state;
 }
};
