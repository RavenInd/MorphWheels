// SPDX-License-Identifier: MIT
#pragma once
#include "install.hpp"
namespace setup {
// Read-only check. Never replace driver-provided modes or association data.
inline wstring modesLabel(Key& k){
 if(!k.has(modes))return L"нет";
 wchar_t buffer[2048]{};DWORD bytes=sizeof(buffer)-2*sizeof(wchar_t);
 auto r=RegGetValueW(k.k,nullptr,modes.c_str(),RRF_RT_REG_MULTI_SZ,nullptr,buffer,&bytes);
 if(r)return L"тип или размер не распознан";
 bool normal=false,voice=false;unsigned extra=0;
 for(auto p=buffer;*p;p+=wcslen(p)+1){
  if(!_wcsicmp(p,modeText))normal=true;
  else if(!_wcsicmp(p,modeText+wcslen(modeText)+1))voice=true;
  else ++extra;
 }
 wstring s=normal?L"Default":L"";
 if(voice)s+=s.empty()?L"Communications":L" + Communications";
 if(extra)s+=L" (остальных "+to_wstring(extra)+L")";
 return s.empty()?L"пусто":s;
}
inline bool fxSummary(const wstring& id,wstring& log,bool installed){
 try{
  Key key;
  if(!key.open(cap+id+L"\\FxProperties")){
   log+=L"FxProperties · раздел отсутствует.\r\n";return !installed;
  }
  const bool present=key.has(disabled);
  auto value=present?key.get(disabled):0;
  const bool bound=key.eq(effect,classId);
  wstring assoc=!key.has(association)?L"нет":key.eq(association,anyNode)?L"ANY":L"свойство устройства";
  log+=wstring(installed?L"SFX во время теста":L"SFX до теста")+L" · "+(bound?L"MorphWheels":key.has(effect)?L"другой":L"нет")+
       L" · Disable_SysFx "+(present?to_wstring(value):L"не задан")+
       L"\r\nПривязка · "+assoc+L" · режимы · "+modesLabel(key)+L"\r\n";
  return value==0&&(!installed||bound);
 }catch(const Problem& e){log+=L"Проверка SFX · "+e.message+L"\r\n";return false;}
}
}
