// SPDX-License-Identifier: MIT
#include "usb.hpp"
#include <commctrl.h>
namespace iso {
constexpr UINT progress=WM_APP+1,finished=WM_APP+2,usbProgress=WM_APP+3;
constexpr int runButton=101,copyButton=102,closeButton=103,usbButton=104,stressButton=105;
struct Outcome{
 wstring heading,report,path,endpoint;
 bool halt=false;unsigned done=0;
};
wstring save(const wstring& report){
 SYSTEMTIME t{};GetLocalTime(&t);
 wchar_t file[128]{};
 swprintf(file,128,L"MorphWheels-A3.3-%04u%02u%02u-%02u%02u%02u-%03u.txt",
          t.wYear,t.wMonth,t.wDay,t.wHour,t.wMinute,t.wSecond,t.wMilliseconds);
 auto path=imagePath();
 auto dir=path.substr(0,path.rfind(L'\\')+1);
 wchar_t desktop[MAX_PATH]{};
 vector<wstring> dirs{dir};
 if(SUCCEEDED(SHGetFolderPathW(nullptr,CSIDL_DESKTOPDIRECTORY,nullptr,SHGFP_TYPE_CURRENT,desktop)))
  dirs.push_back(wstring(desktop)+L"\\");
 int n=WideCharToMultiByte(CP_UTF8,0,report.data(),int(report.size()),nullptr,0,nullptr,nullptr);
 if(!n)return {};
 vector<char> data(n+3);
 data[0]=char(0xef);data[1]=char(0xbb);data[2]=char(0xbf);
 if(!WideCharToMultiByte(CP_UTF8,0,report.data(),int(report.size()),data.data()+3,n,nullptr,nullptr))return {};
 for(auto location:dirs){
  Handle h;
  auto f=location+file;
  h.h=CreateFileW(f.c_str(),GENERIC_WRITE,FILE_SHARE_READ,nullptr,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,nullptr);
  if(h.h==INVALID_HANDLE_VALUE)continue;
  DWORD count=0;
  if(WriteFile(h.h,data.data(),DWORD(data.size()),&count,nullptr)&&count==data.size()&&FlushFileBuffers(h.h))return f;
 }
 return {};
}
void runAll(HWND window,const std::atomic_bool& cancel,Outcome& result,const std::vector<Plan>& plans,unsigned seed){
 const unsigned total=unsigned(plans.size());
 const bool extended=total>stressCount;
 wstring details;
 unsigned completed=0,good=0,leaks=0,unsafe=0;
 Trend trend;
 bool commDisabled=false,header=false;
 try{
  Apartment apartment;
  ClockResolution resolution;
  auto d=resolve(details);
  result.endpoint=d.id;
  Trial trial{d,cancel,details};
  for(unsigned i=0;i<total;++i){
   trial.active();
   const auto spec=plans[i];
   if(spec.comm&&commDisabled)continue;
   PostMessageW(window,progress,i,0);
   if(spec.random){
    if(!header){
     details+=L"\r\nСтресс · номер и режим (О/С) · цель · факт · код · B 6/1 мс · возврат от Start B · окна A · кадры B\r\n";
     header=true;
    }
    details+=number(trend.completed+1)+(spec.comm?L"С · ":L"О · ")+number(spec.trigger);
   }else{
    details+=L"\r\n"+number(i+1)+L". "+name(spec.kind)+(spec.comm?L" · связь":L" · обычный");
    if(spec.trigger)details+=L" · цель "+number(spec.trigger)+L" мс";
    details+=L"\r\n";
   }
   Verdict verdict;
   try{verdict=trial.run(spec);}
   catch(const Problem& e){
    if(!spec.comm||spec.kind!=Test::Observer||cancel.load())throw;
    details+=L"  Режим связи не проверен · "+e.message+L"\r\n";
    trial.active();commDisabled=true;continue;
   }
   trend=trial.trend;
   ++completed;good+=verdict==Verdict::Clear;
   leaks+=verdict==Verdict::Leak;unsafe+=verdict==Verdict::Blocked;
   if(leaks||unsafe)break;
   if((spec.kind==Test::Primary||spec.kind==Test::Observer)&&verdict!=Verdict::Clear){
    details+=L"  Контроль не пройден. Проверь вход, mute, улучшения и уровень фонового шума.\r\n";
    if(!spec.comm)break;
    commDisabled=true;
   }
   Sleep(115);
  }
 }catch(const Problem& e){details+=L"\r\nОстановка · "+e.message+L"\r\n";}
 catch(...){details+=L"\r\nНепредвиденная ошибка теста.\r\n";}
 if(leaks)result.heading=L"Сигнал обнаружен во втором процессе";
 else if(unsafe)result.heading=L"Передача не заблокирована вовремя";
 else if(cancel.load())result.heading=L"Проверка остановлена";
 else if(good!=total)result.heading=L"Недостаточно данных";
 else result.heading=L"В этих сценариях утечек не обнаружено";
 result.halt=leaks||unsafe;
 result.done=completed;
 result.report=wstring(build)+L"\r\n"+result.heading+L"\r\nПройдено "+number(good)+L" из "+number(total)+
  L" · выполнено "+number(completed)+L" · утечек "+number(leaks)+L" · сбоев остановки "+number(unsafe)+L"\r\n";
 if(extended){
  result.report+=L"Стресс · пройдено "+number(trend.passed)+L" из 100 · выполнено "+number(trend.completed)+
   L" (обычный "+number(trend.completed-trend.comm)+L", связь "+number(trend.comm)+L") · seed "+number(seed)+L"\r\n";
  if(trend.completed)result.report+=L"Стресс · пик B 6/1 мс "+number(trend.peak)+L"/"+number(trend.brief)+
    L" из 1000 · наибольшее время возврата от Start B "+interval(trend.maxReturn)+L" мс\r\n";
 }
 if(commDisabled)result.report+=L"Режим связи пропущен после неудачного контроля.\r\n";
 result.report+=details+
  L"\r\nA — основной процесс. B — второй процесс. В контролях B он единственный получатель.\r\n"
  L"Коды · 0 завершено, 1 фокус, 2 вход, 3 общий доступ, 4 другой процесс, 5 mute, 6 ошибка APO, 7 нет APO, 8 смена графа или тайм-аут, 9 отмена.\r\n"
  L"Окна 6 мс · порог 760, сомнение от 580. Окна 1 мс · порог 950, сомнение от 930. Оценки из 1000.\r\n"
  L"Время от Start B по QPC. Возврат отправителя и покрытие окон не измеряют длительность утечки.\r\n"
  L"Локальный тест WASAPI без Dota и PTT. Короткий или искажённый фрагмент можно пропустить.\r\n";
 try{result.path=save(result.report);}catch(...){}
 PostMessageW(window,finished,0,0);
}
void runUsb(HWND window,const std::atomic_bool& cancel,Outcome& result,const Outcome& previous){
 wstring log;UsbReport report;auto verdict=Verdict::Uncertain;
 try{
  Apartment apartment;ClockResolution resolution;
  auto d=resolve(log);
  result.endpoint=d.id;
  Trial t{d,cancel,log};
  verdict=usb(t,[&](UsbStage stage,unsigned left=0){PostMessageW(window,usbProgress,WPARAM(stage),left);},report);
 }catch(const Problem& e){log+=L"\r\nОстановка USB · "+e.message+L"\r\n";}
 catch(...){log+=L"\r\nНепредвиденная ошибка USB.\r\n";}
 result.halt=verdict==Verdict::Leak||verdict==Verdict::Blocked;
 if(cancel.load()&&!result.halt)verdict=Verdict::Uncertain;
 result.done=verdict==Verdict::Clear?unsigned(UsbStage::Done):0;
 result.heading=report.heading(verdict);
 result.report=wstring(build)+L"\r\n"+result.heading+L"\r\n"+report.text()+log;
 if(!result.endpoint.empty()&&result.endpoint==previous.endpoint)
  result.report+=L"\r\n—— Основной прогон того же входа ——\r\n"+previous.report;
 try{result.path=save(result.report);}catch(...){}
 PostMessageW(window,finished,0,0);
}
bool copyText(HWND h,const wstring& text){
 size_t bytes=(text.size()+1)*sizeof(wchar_t);
 auto mem=GlobalAlloc(GMEM_MOVEABLE,bytes);
 if(!mem)return false;
 auto p=GlobalLock(mem);
 if(!p){GlobalFree(mem);return false;}
 memcpy(p,text.c_str(),bytes);GlobalUnlock(mem);
 bool ok=false;
 if(OpenClipboard(h)){
  ok=EmptyClipboard()&&SetClipboardData(CF_UNICODETEXT,mem);
  CloseClipboard();
 }
 if(!ok)GlobalFree(mem);
 return ok;
}
struct Screen{
 HWND window{},header{},sub{},meter{},output{},hint{},run{},copy{},exit{};
 HFONT normal{},large{},small{};
 unsigned dpi=96;
 Outcome result,previous;
 HWND stress{},usbButtonView{};
 bool isUsb=false;
 std::vector<Plan> plans;
 std::atomic_bool cancel{false};
 std::thread worker;
 bool busy=false;
 int scale(int n)const{return MulDiv(n,dpi,96);}
 void init(){
  auto font=[&](int size,int weight){return CreateFontW(-scale(size),0,0,0,weight,FALSE,FALSE,FALSE,
   DEFAULT_CHARSET,0,0,CLEARTYPE_QUALITY,0,L"Segoe UI");};
  normal=font(15,400);large=font(24,600);small=font(14,400);
  auto control=[&](LPCWSTR type,LPCWSTR text,DWORD flags,int x,int y,int w,int h,int id=0,HFONT f=nullptr){
   auto c=CreateWindowExW(0,type,text,WS_VISIBLE|WS_CHILD|flags,scale(x),scale(y),scale(w),scale(h),
     window,reinterpret_cast<HMENU>(INT_PTR(id)),GetModuleHandleW(nullptr),nullptr);
   SendMessageW(c,WM_SETFONT,WPARAM(f?f:normal),TRUE);return c;
  };
  control(L"STATIC",L"MorphWheels    /    Изоляция A3.3    /    Windows x64",0,24,15,610,21,0,small);
  header=control(L"STATIC",L"Проверка изоляции микрофона",0,24,41,618,36,0,large);
  sub=control(L"STATIC",L"USB можно проверить сразу. Полный тест занимает около 3–5 минут.",0,24,83,610,25);
  meter=control(PROGRESS_CLASSW,L"",PBS_SMOOTH,24,117,610,8);
  output=control(L"EDIT",L"",ES_MULTILINE|ES_READONLY|ES_AUTOVSCROLL|WS_VSCROLL|WS_TABSTOP|WS_BORDER,24,143,610,218);
  SendMessageW(output,EM_SETLIMITTEXT,300000,0);
  SendMessageW(output,EM_SETMARGINS,EC_LEFTMARGIN|EC_RIGHTMARGIN,MAKELPARAM(scale(11),scale(11)));
  wstring instructions=L"\r\n";
  try{
   Apartment apartment;wstring log;
   auto d=resolve(log);
   instructions+=L"Микрофон · "+d.name.substr(0,140)+L"\r\n\r\n";
  }catch(const Problem& e){instructions+=e.message+L"\r\n\r\n";}
  instructions+=L"1. Закрой MorphWheels через трей, Dota и программы записи. Оставь микрофон включённым.\r\n\r\n"
   L"2. Для проверки переподключения сразу нажми «Проверить USB». Дождись подсказок. Не переключай окна.\r\n\r\n"
   L"3. После подключения программа до 15 секунд ждёт звук и отдельно проверяет эффект. Скопируй отчёт или пришли созданный TXT.";
  SetWindowTextW(output,instructions.c_str());
  stress=control(L"BUTTON",L"100 случайных подключений только для полного теста",BS_AUTOCHECKBOX|WS_TABSTOP,24,366,610,26,stressButton);
  SendMessageW(stress,BM_SETCHECK,BST_CHECKED,0);
  hint=control(L"STATIC",L"TXT сохранится рядом с программой или на рабочем столе. В нём имя входа и результаты. Звук остаётся в памяти. Автоотправки нет.",SS_NOPREFIX,24,397,610,49,0,small);
  run=control(L"BUTTON",L"Тест изоляции",BS_PUSHBUTTON|WS_TABSTOP,24,453,146,38,runButton);
  usbButtonView=control(L"BUTTON",L"Проверить USB",BS_DEFPUSHBUTTON|WS_TABSTOP,180,453,145,38,usbButton);
  copy=control(L"BUTTON",L"Скопировать отчёт",WS_TABSTOP,335,453,166,38,copyButton);
  exit=control(L"BUTTON",L"Закрыть",WS_TABSTOP,511,453,123,38,closeButton);
  EnableWindow(copy,FALSE);SetFocus(usbButtonView);
 }
 void begin(bool usbMode=false){
  if(busy)return;
  if(usbMode){
   if(result.halt)return;
   if(MessageBoxW(window,L"Подготовься отключить USB-микрофон во время передачи. После подсказки будет около 10 секунд. Подключи его обратно только по второй подсказке, в тот же порт.\n\nНачать?",title,MB_ICONINFORMATION|MB_OKCANCEL)!=IDOK)return;
  }else previous={};
  busy=true;cancel=false;result={};isUsb=usbMode;
  for(auto c:{run,copy,usbButtonView,stress})EnableWindow(c,FALSE);
  SetWindowTextW(exit,L"Остановить");SetFocus(exit);
  SetWindowTextW(header,usbMode?L"Проверка USB":L"Проверяем микрофон");
  SetWindowTextW(sub,L"Проверка установленного эффекта…");
  SetWindowTextW(output,usbMode?L"\r\nПока не отключай микрофон. Дождись надписи «Отключи микрофон».":L"\r\nA — основной процесс. B — второй процесс.\r\n\r\nВ контроле B получит метки от 1 до 5 мс. В остальных сценариях ему нельзя получать сигнал из A.\r\n\r\nОставь USB подключённым. Отчёт появится здесь.");
  SetWindowTextW(hint,L"Не переключай окна. Для остановки нажми Esc.");
  auto seed=unsigned(now())^GetCurrentProcessId();
  plans=schedule(seed,SendMessageW(stress,BM_GETCHECK,0,0)==BST_CHECKED);
  SendMessageW(meter,PBM_SETRANGE32,0,usbMode?unsigned(UsbStage::Done):plans.size());
  SendMessageW(meter,PBM_SETPOS,0,0);
  try{
   if(usbMode)worker=std::thread(runUsb,window,std::cref(cancel),std::ref(result),std::cref(previous));
   else worker=std::thread(runAll,window,std::cref(cancel),std::ref(result),std::cref(plans),seed);
  }catch(...){result.heading=L"Не удалось начать тест";finish();}
 }
 void advance(UsbStage stage,unsigned left){
  if(cancel.load())return;
  SendMessageW(meter,PBM_SETPOS,WPARAM(stage),0);
  auto show=[&](const wchar_t* msg,const wchar_t* help){
   SetWindowTextW(header,msg);SetWindowTextW(sub,help);SetWindowTextW(output,(wstring(L"\r\n")+msg+L"\r\n\r\n"+help).c_str());
  };
  switch(stage){
   case UsbStage::Initial:show(L"Микрофон пока подключён",L"Проверяем контрольный сигнал. Дождись инструкции.");break;
   case UsbStage::Unplug:show(L"Отключи микрофон сейчас",L"Вынь USB-кабель в течение 10 секунд. Пока не подключай обратно.");break;
   case UsbStage::Checking:show(L"Проверяем отключение",L"Подожди подтверждения Windows.");break;
   case UsbStage::Reconnect:show(L"Подключи микрофон обратно",L"Используй тот же порт. Ждём прежний вход до 60 секунд.");break;
   case UsbStage::Dry:show(L"Windows видит прежний вход",L"Проверяем первые пакеты и ищем остаток предыдущей метки.");break;
   case UsbStage::Waiting:{
    auto message=L"Ждём сигнал микрофона · "+number(left)+L" с";
    show(message.c_str(),L"Можно щёлкнуть пальцами рядом с микрофоном. Говорить не нужно.");
    break;
   }
   case UsbStage::Analyse:show(L"Анализ записи в памяти",L"Проверяем пакеты и остаток метки. Аудиофайл не создаётся.");break;
   case UsbStage::Done:break;
   case UsbStage::Repeat:show(L"Повторная проверка",L"Проверяем метку через эффект и изоляцию. Сохраняй тишину.");break;
  }
 }
 void finish(){
  if(worker.joinable())worker.join();
  busy=false;
  if(!isUsb)previous=result;
  SetWindowTextW(header,result.heading.c_str());
  SetWindowTextW(sub,!isUsb&&!result.halt?L"Можно проверить USB. Для этого входа получится общий отчёт.":L"Пришли TXT или скопируй текст отчёта в чат.");
  SetWindowTextW(output,result.report.c_str());
  SendMessageW(output,EM_SETSEL,0,0);SendMessageW(output,EM_SCROLLCARET,0,0);
  SetWindowTextW(hint,result.path.empty()?L"Файл не записан. Нажми «Скопировать отчёт».":(L"Отчёт сохранён\r\n"+result.path).c_str());
  if(!isUsb||result.done)SendMessageW(meter,PBM_SETPOS,result.done,0);
  SetWindowTextW(run,L"Тест изоляции");SetWindowTextW(exit,L"Закрыть");
  SetWindowTextW(copy,L"Скопировать отчёт");
  for(auto c:{run,copy,exit,stress})EnableWindow(c,TRUE);
  EnableWindow(usbButtonView,!result.halt);SetFocus(copy);
 }
 void close(){
  if(busy){cancel=true;EnableWindow(exit,FALSE);SetWindowTextW(sub,L"Останавливаем запись…");}
  else DestroyWindow(window);
 }
 ~Screen(){
  cancel=true;
  if(worker.joinable())worker.join();
  DeleteObject(normal);DeleteObject(large);DeleteObject(small);
 }
};
LRESULT CALLBACK proc(HWND h,UINT msg,WPARAM w,LPARAM l){
 auto* s=reinterpret_cast<Screen*>(GetWindowLongPtrW(h,GWLP_USERDATA));
 if(msg==WM_CREATE){
  s=static_cast<Screen*>(reinterpret_cast<CREATESTRUCTW*>(l)->lpCreateParams);
  s->window=h;SetWindowLongPtrW(h,GWLP_USERDATA,LONG_PTR(s));s->init();return 0;
 }
 if(!s)return DefWindowProcW(h,msg,w,l);
 switch(msg){
 case WM_COMMAND:
  if(LOWORD(w)==runButton)s->begin();
  if(LOWORD(w)==usbButton)s->begin(true);
  if(LOWORD(w)==stressButton&&!s->busy)SetWindowTextW(s->sub,SendMessageW(s->stress,BM_GETCHECK,0,0)==BST_CHECKED?
   L"USB можно проверить сразу. Полный тест занимает около 3–5 минут.":L"Быстрый режим · 16 проверок · около 30 секунд");
  if(LOWORD(w)==copyButton&&!s->busy)SetWindowTextW(s->copy,copyText(h,s->result.report)?L"Скопировано":L"Повторить копию");
  if(LOWORD(w)==closeButton||LOWORD(w)==IDCANCEL)s->close();
  return 0;
 case usbProgress:if(s->busy&&s->isUsb)s->advance(UsbStage(w),unsigned(l));return 0;
 case progress:
  if(s->busy&&!s->isUsb&&!s->cancel.load()&&w<s->plans.size()){
   auto& step=s->plans[w];
   auto total=s->plans.size();
   auto text=number(w+1)+L" / "+number(total)+L"    "+(step.random?wstring(L"Стресс"):wstring(name(step.kind)))+(step.comm?L" · связь":L" · обычный режим");
   if(step.trigger)text+=L" · "+number(step.trigger)+L" мс";
   SetWindowTextW(s->sub,text.c_str());SendMessageW(s->meter,PBM_SETPOS,w,0);
  }
  return 0;
 case finished:if(s->busy)s->finish();return 0;
 case WM_CLOSE:s->close();return 0;
 case WM_DESTROY:PostQuitMessage(0);return 0;
 }
 return DefWindowProcW(h,msg,w,l);
}
int gui(HINSTANCE instance){
 INITCOMMONCONTROLSEX init{sizeof(init),ICC_PROGRESS_CLASS};
 InitCommonControlsEx(&init);
 Screen s;
 HDC dc=GetDC(nullptr);s.dpi=GetDeviceCaps(dc,LOGPIXELSX);ReleaseDC(nullptr,dc);
 WNDCLASSW wc{};wc.hInstance=instance;wc.lpszClassName=L"MorphWheelsIsolation";
 wc.hbrBackground=GetSysColorBrush(COLOR_BTNFACE);wc.lpfnWndProc=proc;
 wc.hCursor=LoadCursorW(nullptr,IDC_ARROW);wc.hIcon=LoadIconW(instance,MAKEINTRESOURCEW(1));
 if(!RegisterClassW(&wc))error(L"Регистрация окна");
 RECT rect{0,0,s.scale(658),s.scale(516)};
 auto style=WS_OVERLAPPED|WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX;
 AdjustWindowRect(&rect,style,FALSE);
 int w=rect.right-rect.left,h=rect.bottom-rect.top;
 HWND window=CreateWindowW(wc.lpszClassName,title,style,(GetSystemMetrics(SM_CXSCREEN)-w)/2,
    (GetSystemMetrics(SM_CYSCREEN)-h)/2,w,h,nullptr,nullptr,instance,&s);
 if(!window)error(L"Создание окна");
 ShowWindow(window,SW_SHOW);UpdateWindow(window);
 MSG msg;
 while(GetMessageW(&msg,nullptr,0,0)>0){
  if(msg.message==WM_KEYDOWN&&msg.wParam==VK_ESCAPE){s.close();continue;}
  if(!IsDialogMessageW(window,&msg)){TranslateMessage(&msg);DispatchMessageW(&msg);}
 }
 return 0;
}
}
int WINAPI wWinMain(HINSTANCE instance,HINSTANCE,LPWSTR,int){
 SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_SYSTEM32);
 int count=0;auto args=CommandLineToArgvW(GetCommandLineW(),&count);
 if(!args)return 2;
 try{
  if(count==4&&wstring(args[1])==L"--observer"){
   HANDLE shared=(HANDLE)wcstoull(args[2],nullptr,10),parent=(HANDLE)wcstoull(args[3],nullptr,10);
   LocalFree(args);
   return iso::observer(shared,parent);
  }
  LocalFree(args);
  if(count!=1)return 2;
  return iso::gui(instance);
 }catch(const Problem& e){
  if(count==1)MessageBoxW(nullptr,e.message.c_str(),iso::title,MB_ICONERROR);
 }catch(...){}
 return 1;
}
