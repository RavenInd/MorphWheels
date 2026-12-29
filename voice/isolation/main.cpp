// SPDX-License-Identifier: MIT
#include "run.hpp"
#include <commctrl.h>
namespace iso {
constexpr UINT progress=WM_APP+1,finished=WM_APP+2;
constexpr unsigned total=sizeof(plan)/sizeof(plan[0]);
constexpr int runButton=101,copyButton=102,closeButton=103;
struct Outcome{
 wstring heading,report,path;
};
wstring save(const wstring& report){
 SYSTEMTIME t{};GetLocalTime(&t);
 wchar_t file[128]{};
 swprintf(file,128,L"MorphWheels-Isolation-%04u%02u%02u-%02u%02u%02u-%03u.txt",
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
void runAll(HWND window,const std::atomic_bool& cancel,Outcome& result){
 wstring details;
 unsigned completed=0,good=0,leaks=0,unsafe=0;
 try{
  Apartment apartment;
  ClockResolution resolution;
  auto d=resolve(details);
  Trial trial{d,cancel,details};
  for(unsigned i=0;i<total;++i){
   trial.active();
   const auto spec=plan[i];
   PostMessageW(window,progress,i,0);
   details+=L"\r\n"+number(i+1)+L". "+name(spec.kind)+(spec.comm?L" · связь":L" · обычный");
   if(spec.trigger)details+=L" · цель "+number(spec.trigger)+L" мс";
   details+=L"\r\n";
   Verdict verdict;
   try{verdict=trial.run(spec);}
   catch(const Problem& e){
    if(!spec.comm||cancel.load())throw;
    details+=L"  Режим связи не проверен · "+e.message+L"\r\n";
    trial.active();
    // On an unavailable Communications endpoint, still test A's recovery.
    i=total-2;
    continue;
   }
   ++completed;
   good+=verdict==Verdict::Clear;leaks+=verdict==Verdict::Leak;unsafe+=verdict==Verdict::Blocked;
   if(leaks||unsafe)break;
   if((spec.kind==Test::Primary||spec.kind==Test::Observer)&&verdict!=Verdict::Clear){
    details+=L"  Контроль не пройден. Проверь вход, mute, улучшения и уровень фонового шума.\r\n";
    if(!spec.comm)break;
    i=total-2;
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
 result.report=wstring(build)+L"\r\n"+result.heading+L"\r\nПройдено "+number(good)+L" из "+number(total)+
  L" · выполнено "+number(completed)+L" · утечек "+number(leaks)+L" · сбоев остановки "+number(unsafe)+L"\r\n"+details+
  L"\r\nA — основной процесс. B — второй процесс. В контроле B он единственный получатель.\r\n"
  L"Коды передачи · 0 завершена, 1 фокус, 2 вход, 3 общий доступ, 4 другой процесс, 5 mute, 6 ошибка APO, 7 нет APO, 8 смена графа или тайм-аут, 9 отмена.\r\n"
  L"Метка 850 мс. Корреляция от 760/1000, сомнение от 580. Окна 6 мс, шаг 1 мс. Их сумма не равна точной длительности утечки.\r\n"
  L"Время от Start B указано по часам QPC. Это локальный тест WASAPI без Dota, PTT и отправки данных. Короткие фрагменты можно пропустить.\r\n";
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
 Outcome result;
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
  control(L"STATIC",L"MorphWheels    /    0.22.0 Alpha    /    Windows x64",0,24,15,610,21,0,small);
  header=control(L"STATIC",L"Изоляция микрофона",0,24,41,618,36,0,large);
  sub=control(L"STATIC",L"14 проверок · около 25 секунд · без Dota и голосового чата",0,24,83,610,25);
  meter=control(PROGRESS_CLASSW,L"",PBS_SMOOTH,24,117,610,8);
  SendMessageW(meter,PBM_SETRANGE32,0,total);
  output=control(L"EDIT",L"",ES_MULTILINE|ES_READONLY|ES_AUTOVSCROLL|WS_VSCROLL|WS_TABSTOP|WS_BORDER,24,143,610,235);
  SendMessageW(output,EM_SETMARGINS,EC_LEFTMARGIN|EC_RIGHTMARGIN,MAKELPARAM(scale(11),scale(11)));
  wstring instructions=L"\r\n";
  try{
   Apartment apartment;wstring log;
   auto d=resolve(log);
   instructions+=L"Микрофон · "+d.name.substr(0,140)+L"\r\n\r\n";
  }catch(const Problem& e){instructions+=e.message+L"\r\n\r\n";}
  instructions+=L"Закрой MorphWheels через трей, Dota, Discord и другие программы записи. Оставь микрофон включённым.\r\n\r\n"
   L"Нажми «Начать тест». Оставь окно активным и не говори. Программа подаст короткий тестовый сигнал в микрофон и проверит его в двух процессах. В наушниках сигнала не будет.\r\n\r\n"
   L"Звук анализируется в памяти. В отчёте только имя входа, результаты и технические данные. Ничего не отправляется автоматически.";
  SetWindowTextW(output,instructions.c_str());
  hint=control(L"STATIC",L"Отчёт TXT сохранится рядом с программой или на рабочем столе.\r\nМожно также скопировать текст.",SS_NOPREFIX,24,391,610,55,0,small);
  run=control(L"BUTTON",L"Начать тест",BS_DEFPUSHBUTTON|WS_TABSTOP,24,453,172,38,runButton);
  copy=control(L"BUTTON",L"Скопировать отчёт",WS_TABSTOP,208,453,195,38,copyButton);
  exit=control(L"BUTTON",L"Закрыть",WS_TABSTOP,511,453,123,38,closeButton);
  EnableWindow(copy,FALSE);SetFocus(run);
 }
 void begin(){
  if(busy)return;
  busy=true;cancel=false;result={};
  EnableWindow(run,FALSE);EnableWindow(copy,FALSE);
  SetWindowTextW(exit,L"Остановить");
  SetWindowTextW(header,L"Проверяем микрофон");
  SetWindowTextW(sub,L"Проверка установленного эффекта…");
  SetWindowTextW(output,L"\r\nA — основной процесс. B — второй процесс.\r\n\r\nСначала они по очереди проверяют контрольный сигнал. Затем B подключается до начала передачи, во время неё и после завершения.\r\n\r\nКогда тест закончится, здесь появится отчёт.");
  SetWindowTextW(hint,L"Не переключай окна. Для остановки нажми Esc.");
  SendMessageW(meter,PBM_SETPOS,0,0);
  try{worker=std::thread(runAll,window,std::cref(cancel),std::ref(result));}
  catch(...){result.heading=L"Не удалось начать тест";finish();}
 }
 void finish(){
  if(worker.joinable())worker.join();
  busy=false;
  SetWindowTextW(header,result.heading.c_str());
  SetWindowTextW(sub,L"Пришли TXT или скопируй текст отчёта в чат.");
  SetWindowTextW(output,result.report.c_str());
  SendMessageW(output,EM_SETSEL,0,0);
  SendMessageW(output,EM_SCROLLCARET,0,0);
  SetWindowTextW(hint,result.path.empty()?L"Файл не записан. Нажми «Скопировать отчёт».":(L"Отчёт сохранён\r\n"+result.path).c_str());
  SendMessageW(meter,PBM_SETPOS,total,0);
  SetWindowTextW(run,L"Повторить");SetWindowTextW(exit,L"Закрыть");
  SetWindowTextW(copy,L"Скопировать отчёт");
  EnableWindow(run,TRUE);EnableWindow(copy,TRUE);EnableWindow(exit,TRUE);SetFocus(copy);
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
  if(LOWORD(w)==copyButton&&!s->busy)SetWindowTextW(s->copy,copyText(h,s->result.report)?L"Скопировано":L"Повторить копию");
  if(LOWORD(w)==closeButton||LOWORD(w)==IDCANCEL)s->close();
  return 0;
 case progress:
  if(w<total){
   auto& step=plan[w];
   auto text=number(w+1)+L" / "+number(total)+L"    "+name(step.kind)+(step.comm?L" · связь":L" · обычный режим");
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
