// SPDX-License-Identifier: MIT
#pragma once
// This key survives replacement of the main installation journal. It stores
// only the prior endpoint and trusted DLL bytes, never a command or path.
namespace mw {
const wstring backupKey=wstring(journal)+L"Rollback";
struct Previous {
 wstring endpoint;
 vector<BYTE> bytes;
 bool load(const wstring& account){
  Key k;
  if(!k.open(backupKey))return false;
  // A non-committed backup never authorizes changes to the active profile.
  if(!k.has(L"Ready"))return false;
  expect(k.eq(L"Owner",classId)&&k.eq(L"Account",account),L"Сохранённый профиль принадлежит другой установке.");
  wchar_t id[40]{};DWORD n=sizeof(id);
  expect(!RegGetValueW(k.k,nullptr,L"Endpoint",RRF_RT_REG_SZ,nullptr,id,&n)&&trial::guidString(id),L"Не удалось распознать прежний вход.");
  endpoint=id;
  n=0;
  expect(!RegGetValueW(k.k,nullptr,L"Image",RRF_RT_REG_BINARY,nullptr,nullptr,&n)&&n>4096&&n<=8*1024*1024,L"Нет сохранённого эффекта.");
  bytes.resize(n);
  expect(!RegGetValueW(k.k,nullptr,L"Image",RRF_RT_REG_BINARY,nullptr,bytes.data(),&n)&&bytes.size()==n,L"Чтение сохранённого эффекта.");
  validate();
  return true;
 }
 void validate()const{
  auto hash=fingerprint(bytes.data(),DWORD(bytes.size()));
  expect(hash==Embedded().digest()||hash==legacyDigest,L"Не удалось подтвердить сохранённую версию эффекта.");
 }
 bool save(const wstring& id,const wstring& account){
  Key j;
  if(!j.open(journal)||!committed(j))return false;
  preflightRemoval(j,cap+id+L"\\FxProperties");
  if(!filePresent(library()))return false; // repair of a missing file
  endpoint=id;bytes=readImage(library());validate();
  {
   Key pending;
   if(pending.open(backupKey)){
    expect(!pending.has(L"Ready")&&(!pending.has(L"Owner")||pending.eq(L"Owner",classId))
      &&(!pending.has(L"Account")||pending.eq(L"Account",account)),L"Занята запись восстановления.");
    drop(backupKey);
   }
  }
  Key saved;saved.create(backupKey);
  try{
   saved.str(L"Owner",classId);saved.str(L"Account",account);
   saved.str(L"Endpoint",endpoint);saved.put(L"Image",REG_BINARY,bytes.data(),DWORD(bytes.size()));
   saved.num(L"Ready",1);saved.flush();
  }catch(...){drop(backupKey);throw;}
  return true;
 }
 Embedded image()const{
  validate();
  Embedded result;result.data=bytes.data();result.size=DWORD(bytes.size());
  return result;
 }
};
}
