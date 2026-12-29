// SPDX-License-Identifier: MIT
#pragma once
#include <cwchar>
// One-bit diagnostic notifications. Never used to authorize audio or installation.
namespace stages {
enum Step : unsigned {
 Factory, FactoryOK, FactoryRefused, Instance, Aggregated, Standalone, Created,
 NullOutput, BadOuterIID, Unsupported, NoMemory, Init, Rejected, BadSize, BadClass,
 Discovery, Stream, UnknownLayout, EndpointMissing,
 InOK, OutOK, InError, OutError, Lock, LockError, Dry, TokenDenied, TokenError,
 BufferDenied, BufferMissing, BufferError, ViewError, AbiError, Connected, Count
};
constexpr const wchar_t* labels[Count]={
 L"DllGetClassObject",L"фабрика получена",L"отказ фабрики",L"CreateInstance",
 L"COM с агрегацией",L"COM без агрегации",L"объект создан",L"нет выходного указателя",
 L"запрошен не IUnknown",L"интерфейс недоступен",L"не хватило памяти",L"Initialize",
 L"повтор Initialize",L"неверный размер Initialize",L"несовпадение CLSID",L"обнаружение",
 L"контекст потока",L"неизвестная структура",L"нет GUID входа",L"формат входа принят",
 L"формат выхода принят",L"отказ по входу",L"отказ по выходу",L"LockForProcess",
 L"отказ LockForProcess",L"без обработки",L"нет доступа к Token",L"ошибка чтения Token",
 L"нет доступа к буферу",L"буфер не найден",L"ошибка открытия буфера",L"ошибка MapView",
 L"версия буфера",L"буфер подключён"
};
inline void name(unsigned i,wchar_t (&s)[96]){
 swprintf(s,96,L"Global\\MorphWheels.044.08E35CC8025A456687986F8F47984E16.Step%02u",i);
}
struct Result {
 bool flags[Count]{};
 bool seen()const{
  for(bool f:flags)if(f)return true;
  return false;
 }
 bool canRetry()const{
  if(!seen())return true;
  if(!flags[Discovery])return false;
  for(unsigned i=0;i<Count;i++)
   if(flags[i]&&i!=Discovery&&i!=Init&&i!=Instance&&i!=Factory&&i!=FactoryOK&&
      i!=Aggregated&&i!=Standalone&&i!=Created)return false;
  return true;
 }
 const wchar_t* hint()const{
  if(flags[Connected])return L"APO подключил буфер. Активная обработка микрофона не подтверждена.";
  if(flags[TokenDenied]||flags[TokenError])return L"Windows вызвала APO. Не удалось прочитать идентификатор сеанса.";
  if(flags[BufferDenied])return L"Windows вызвала APO. Отказано в доступе к общей памяти.";
  if(flags[BufferMissing]||flags[BufferError]||flags[ViewError]||flags[AbiError])
    return L"Windows вызвала APO. Ошибка подключения к общей памяти.";
  if(flags[LockError])return L"Windows вызвала APO. Не удалось согласовать обработку потока.";
  if(flags[BadSize])return L"Параметры Initialize отсутствуют или не совпадает размер.";
  if(flags[BadClass])return L"В Initialize указан другой CLSID.";
  if(flags[Rejected])return L"Windows вызвала APO. Ошибка инициализации.";
  if(flags[UnknownLayout])return L"Windows вызвала APO с неизвестной структурой параметров.";
  if(flags[Discovery]&&!flags[Stream])return L"Есть сигнал обнаружения APO. Запуск обработки потока не подтверждён.";
  if(flags[Created]&&!flags[Init])return L"Эффект создан. Вызов Initialize пока не подтверждён.";
  if(flags[BadOuterIID])return L"COM запросил при агрегации другой интерфейс вместо IUnknown.";
  if(flags[Unsupported])return L"При создании эффекта запрошен неподдерживаемый интерфейс.";
  if(flags[NoMemory])return L"Недостаточно памяти при создании эффекта.";
  if(flags[NullOutput])return L"В CreateInstance отсутствует выходной указатель.";
  if(flags[FactoryRefused]&&!flags[FactoryOK])return L"Windows запросила неизвестный интерфейс фабрики COM.";
  if(flags[Factory]&&!flags[Instance])return L"DLL загружена. Вызов CreateInstance пока не подтверждён.";
  if(seen())return L"Есть вызовы APO в audiodg. Работа с аудиоблоками не подтверждена.";
  return L"Нет отметок audiodg и ответа буфера. Причина пока не установлена.";
 }
};
}
