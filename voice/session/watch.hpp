inline DWORD foregroundPid(){
 DWORD pid=0;auto win=GetForegroundWindow();if(win)GetWindowThreadProcessId(win,&pid);return pid;
}
// Query only the file name, never access process memory or log the path.
inline bool namedProcess(DWORD pid,const wchar_t* wanted){
 if(!pid)return false;
 Handle proc;proc.h=OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION,FALSE,pid);
 if(!proc.h)return false;
 wchar_t path[2048]{};DWORD n=2048;
 if(!QueryFullProcessImageNameW(proc.h,0,path,&n)||!n||n>=2048)return false;
 auto start=wcsrchr(path,L'\\');return start&&!_wcsicmp(start+1,wanted);
}
struct SessionWatch{
 // Retain only the two verified owners already examined by the gate.
 // Resolve names solely to explain a refusal, never to grant access.
 DWORD owners[2]{};
 bool discordConflict()const{
  for(const auto id:owners){
   if(id&&(namedProcess(id,L"Discord.exe")||namedProcess(id,L"DiscordPTB.exe")||
           namedProcess(id,L"DiscordCanary.exe")))return true;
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
 voice::State read(trial::Link& link){
  voice::State state{};
  owners[0]=owners[1]=0;
  DWORD online=0;check(input->GetState(&online),L"Состояние входа");
  expect(online==DEVICE_STATE_ACTIVE,L"Микрофон отключён.");
  BOOL muted=FALSE;float level=0;
  check(volume->GetMute(&muted),L"Mute микрофона");
  check(volume->GetMasterVolumeLevelScalar(&level),L"Громкость микрофона");
  state.muted=muted||level<=0;
  ComPtr<IAudioSessionManager2> manager;ComPtr<IAudioSessionEnumerator> all;
  check(input->Activate(__uuidof(IAudioSessionManager2),CLSCTX_ALL,nullptr,
       reinterpret_cast<void**>(manager.GetAddressOf())),L"Сеансы микрофона");
  check(manager->GetSessionEnumerator(&all),L"Список сеансов микрофона");
  int count=0;check(all->GetCount(&count),L"Количество сеансов микрофона");
  for(int i=0;i<count;++i){
   ComPtr<IAudioSessionControl> s;ComPtr<IAudioSessionControl2> s2;
   check(all->GetSession(i,&s),L"Проверка сеанса");
   AudioSessionState current;check(s->GetState(&current),L"Состояние сеанса");
   if(current!=AudioSessionStateActive)continue;
   ++state.active;DWORD pid=0;
   state.singleProcess=SUCCEEDED(s.As(&s2))&&s2->GetProcessId(&pid)==S_OK&&pid!=0;
   state.owner=pid;
   if(state.singleProcess)owners[state.active-1]=pid;
   if(state.active>1)break;
  }
  state.locks=link.locks.load();state.instances=link.instances.load();state.fail=link.fail.load();
  state.signature=link.ring.signature.load();state.rate=link.ring.rate.load();state.blocks=link.blocks.load();
  return state;
 }
};
