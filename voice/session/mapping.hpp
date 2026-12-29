// SPDX-License-Identifier: MIT
// Allocate the PCM queue only while a capture graph is locked. The client
// opens it with a normal user token. No file, service or microphone samples.
struct Mapping {
 HANDLE handle=nullptr;
 trial::Link* link=nullptr;
 ma::Shared* p=nullptr;
 bool counted=false,locked=false;
 void open(const wchar_t* guid,UINT32 rate){
  if(!trial::guidString(guid))return;
  wchar_t token[40]{},id[40]{},sid[192]{},acl[364]{},name[100]{};
  auto get=[](const wchar_t* key,wchar_t* value,DWORD bytes){
   return RegGetValueW(HKEY_LOCAL_MACHINE,trial::journal,key,RRF_RT_REG_SZ|RRF_SUBKEY_WOW6464KEY,nullptr,value,&bytes)==ERROR_SUCCESS;
  };
  GUID ep{};
  if(!get(L"Endpoint",id,sizeof(id))||_wcsicmp(id,guid)||FAILED(CLSIDFromString(guid,&ep))||
     !get(L"Token",token,sizeof(token))||!trial::guidString(token)||
     !get(L"Account",sid,sizeof(sid))||wcsncmp(sid,L"S-1-",4)||wcsspn(sid,L"S-0123456789")!=wcslen(sid))return;
  swprintf(name,100,L"%ls%ls",trial::prefix,token);
  // No interactive-users or Everyone grant. An elevated installation test
  // also needs access when an administrator approved for a standard user.
  swprintf(acl,364,L"D:P(A;;GA;;;SY)(A;;GA;;;LS)(A;;GA;;;BA)(A;;0x6;;;RC)(A;;0x6;;;%ls)",sid);
  PSECURITY_DESCRIPTOR sd=nullptr;
  if(!ConvertStringSecurityDescriptorToSecurityDescriptorW(acl,SDDL_REVISION_1,&sd,nullptr))return;
  SECURITY_ATTRIBUTES sa{sizeof(sa),sd,FALSE};
  SetLastError(0);
  handle=CreateFileMappingW(INVALID_HANDLE_VALUE,&sa,PAGE_READWRITE,0,sizeof(trial::Link),name);
  DWORD rc=GetLastError();
  LocalFree(sd);
  if(!handle)return;
  auto ptr=MapViewOfFile(handle,FILE_MAP_READ|FILE_MAP_WRITE,0,0,sizeof(trial::Link));
  if(!ptr){close();return;}
  link=static_cast<trial::Link*>(ptr);
  if(rc==ERROR_ALREADY_EXISTS){
   // Never replace an existing queue or mix a second stream. The first
   // graph also stays dry while the second one exists.
   if(link->version.load()==trial::abi && link->endpoint==ep){
    link->instances.fetch_add(1);link->locks.fetch_add(1);counted=true;
   }else close();
   return;
  }
  if(!VirtualLock(link,sizeof(*link))){close();return;}
  locked=true;
  link=new(ptr) trial::Link{};
  link->endpoint=ep;link->instances.store(1);link->locks.store(1);
  counted=true;p=&link->ring;
  p->rate.store(rate);p->signature.store(ma::magic);
  link->version.store(trial::abi);traceStep(stages::Connected);
 }
 ma::Shared* ready() noexcept {
  if(!p||link->version.load()!=trial::abi||link->fail.load()!=0||link->instances.load()!=1)return nullptr;
  link->blocks.fetch_add(1);return p;
 }
 void close(){
  if(p){link->version.store(0);p->signature.store(0);p=nullptr;}
  if(link){
   if(counted){link->instances.fetch_sub(1);counted=false;}
   if(locked){VirtualUnlock(link,sizeof(*link));locked=false;}
   UnmapViewOfFile(link);link=nullptr;
  }
  if(handle){CloseHandle(handle);handle=nullptr;}
 }
 ~Mapping(){close();}
};
