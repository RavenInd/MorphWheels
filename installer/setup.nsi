Target amd64-unicode
Unicode true
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "Sections.nsh"
!define VER "0.22.0"
; Successful prepare exit codes, shared with preview_upgrade.go.
!define UPDATE_CLOSED 10
!define UPDATE_TRAY 11
!define UPDATE_WINDOW 12
!define DEST "$LOCALAPPDATA\MorphWheels\${VER}"
!define ARP "Software\Microsoft\Windows\CurrentVersion\Uninstall\MorphWheels"
Name "MorphWheels"
OutFile "..\dist\MorphWheels-${VER}-Setup.exe"
; Resolve the per-user destination only when installation starts.
SpaceTexts none
RequestExecutionLevel user
ManifestDPIAware true
SetCompressor lzma
SetCompressorDictSize 8
SetCompress auto
SetDateSave off
CRCCheck force
ShowInstDetails nevershow
ShowUninstDetails nevershow
BrandingText "MorphWheels  ${VER}   •   Build 34   •   Windows x64"
VIProductVersion "${VER}.34"
VIAddVersionKey "ProductName" "MorphWheels"
VIAddVersionKey "CompanyName" "MorphWheels"
VIAddVersionKey "FileDescription" "MorphWheels Setup"
VIAddVersionKey "LegalCopyright" "MorphWheels"
VIAddVersionKey "FileVersion" "${VER}.34"
VIAddVersionKey "ProductVersion" "${VER}"
Var Mic
Var Startup
Var Steam
Var Rejoin
Var ReadyMs
Var Link
Var ResultText
Var Lock
Var RemovalLock
Var UpdateLock
Var ResumeMode
Var InstallResult
Var Restarted
!define MUI_ICON "..\brand\MorphWheels.ico"
!define MUI_UNICON "..\brand\MorphWheels.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "panel.bmp"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "panel.bmp"
!define MUI_ABORTWARNING
!define MUI_PAGE_HEADER_TEXT "Установка MorphWheels"
!define MUI_PAGE_HEADER_SUBTEXT "По умолчанию выбор фразы отправляет текст или открывает микрофон."
!define MUI_COMPONENTSPAGE_TEXT_TOP "Сохрани изменения и закрой Dota 2. Если MorphWheels запущен, мастер закроет его и запустит снова после обновления. Паки и настройки сохранятся."
!define MUI_COMPONENTSPAGE_TEXT_COMPLIST "Компоненты"
!define MUI_PAGE_CUSTOMFUNCTION_SHOW ChoicesReady
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "MorphWheels установлен"
!define MUI_FINISHPAGE_TEXT "$ResultText"
!define MUI_FINISHPAGE_RUN "$INSTDIR\MorphWheels.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Запустить MorphWheels"
!define MUI_PAGE_CUSTOMFUNCTION_SHOW FinishReady
!insertmacro MUI_PAGE_FINISH
!define MUI_UNCONFIRMPAGE_TEXT_TOP "Сохрани изменения и закрой Dota 2. Мастер сам закроет MorphWheels и уберёт эту версию, её ярлыки и автозапуск. Паки и настройки сохранятся. Для снятия эффекта микрофона потребуется подтверждение Windows."
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "MorphWheels удалён"
!define MUI_FINISHPAGE_TEXT "Стандартные паки удалены. Личные паки и настройки сохранены."
!insertmacro MUI_UNPAGE_FINISH
!insertmacro MUI_LANGUAGE "Russian"

!macro scope
  ${If} ${Silent}
    SetErrorLevel 2
    Abort
  ${EndIf}
  SetShellVarContext current
  SetRegView 64
!macroend
!macro single
  System::Call 'kernel32::CreateMutexW(p 0, i 0, w "Local\MorphWheels.Setup") p .r0 ?e'
  Pop $1
  StrCpy $Lock $0
  ${If} $Lock == 0
  ${OrIf} $1 == 183
    MessageBox MB_ICONEXCLAMATION "Другой мастер уже открыт. Заверши его и повтори попытку."
    Abort
  ${EndIf}
!macroend

Function .onInit
  !insertmacro scope
  StrCpy $UpdateLock 0
  StrCpy $Restarted 0
  StrCpy $Mic ""
  StrCpy $Startup 0
  StrCpy $Steam 0
  StrCpy $Rejoin ""
  StrCpy $Link ""
FunctionEnd

; Keep the existing first-install checkbox. An update may already have
; launched the client, including in tray mode. Never run it a second time.
Function FinishReady
  ${If} $ResumeMode != 0
  ${OrIf} $InstallResult != 0
    SendMessage $mui.FinishPage.Run ${BM_SETCHECK} ${BST_UNCHECKED} 0
  ${EndIf}
  ${If} $Restarted == 1
    ShowWindow $mui.FinishPage.Run ${SW_HIDE}
    GetDlgItem $0 $HWNDPARENT 1
    ${NSD_SetFocus} $0
  ${EndIf}
FunctionEnd

Function ResumeClient
  ${If} $InstallResult != 0
  ${OrIf} $Restarted == 1
    Return
  ${EndIf}
  ClearErrors
  ${If} $ResumeMode == ${UPDATE_TRAY}
    Exec '"$INSTDIR\MorphWheels.exe" -background'
  ${ElseIf} $ResumeMode == ${UPDATE_WINDOW}
    Exec '"$INSTDIR\MorphWheels.exe"'
  ${Else}
    Return
  ${EndIf}
  ${If} ${Errors}
    StrCpy $ResultText "Обновление завершено. Не удалось запустить MorphWheels. Повтори запуск с помощью галочки ниже или через меню «Пуск»."
    Return
  ${EndIf}
  StrCpy $Restarted 1
  ${If} $ResumeMode == ${UPDATE_TRAY}
    StrCpy $ResultText "Обновление завершено. Мастер запустил MorphWheels в трее."
  ${Else}
    StrCpy $ResultText "Обновление завершено. Мастер запустил MorphWheels снова."
  ${EndIf}
FunctionEnd

Function ChoicesReady
  ; Show the native controls without loading a plug-in or decompressing files.
  ShowWindow $HWNDPARENT ${SW_SHOW}
  ; Flush the first paint before the optional timestamp touches the disk.
  SendMessage $HWNDPARENT ${WM_PAINT} 0 0
  StrCpy $ReadyMs ""
  ; A zero-byte marker lets us read the wall clock later, on Install.
  InitPluginsDir
  ClearErrors
  FileOpen $0 "$PLUGINSDIR\page.time" w
  ${IfNot} ${Errors}
    FileClose $0
  ${EndIf}
  ClearErrors
FunctionEnd

Function ReadTiming
  System::Call 'kernel32::CreateFileW(w "$PLUGINSDIR\page.time", i 128, i 7, p 0, i 3, i 128, p 0) p .r4'
  ${If} $4 != -1
    System::Call 'kernel32::GetFileTime(p r4, p 0, p 0, *l .r1) i .r5'
    System::Call 'kernel32::CloseHandle(p r4)'
    ${If} $5 != 0
      System::Call 'kernel32::GetProcessTimes(p -1, *l .r0, *l .r2, *l .r3, *l .r4) i .r5'
      ${If} $5 != 0
        System::Int64Op $1 - $0
        Pop $2
        System::Int64Op $2 / 10000
        Pop $2
        ${If} $2 >= 0
        ${AndIf} $2 < 3600000
          StrCpy $ReadyMs $2
        ${EndIf}
      ${EndIf}
    ${EndIf}
  ${EndIf}
  ClearErrors
FunctionEnd

Section "MorphWheels и определение матча" CORE
  SectionIn RO
  ; Use the native component page before touching any plugin or payload.
  ; Keep single-writer exclusion before any installation work starts.
  !insertmacro single
  Call ReadTiming
  StrCpy $INSTDIR "${DEST}"
  InitPluginsDir
  SetOutPath "$PLUGINSDIR\bundle"
  SetDetailsPrint textonly
  DetailPrint "Распаковываем приложение и паки…"
  SetDetailsPrint listonly
  File "..\dist\MorphWheels.exe"
  File "..\dist\MorphWheelsClient.exe"
  File "..\dist\MorphAudioSend.exe"
  File "..\dist\MorphSession.exe"
!ifdef MORPHAUDIO_STAGE
  ; Verified files for offline staging only. The Go installer checks its
  ; linked pin again before publishing the versioned directory.
  File "..\dist\apo\MorphAudioCapture.dll"
  File "..\dist\apo\MorphAudioCapture.inf"
  File "..\dist\apo\MorphAudioCapture.cat"
  File "..\dist\apo\MorphAudioExtension.inf"
  File "..\dist\apo\MorphAudioExtension.cat"
!else
  File "..\dist\MorphAudioCapture.dll"
!endif
  File "..\README.md"
  File "..\THIRD_PARTY_NOTICES.txt"
  SetDetailsPrint both
SectionEnd
Section "Эффект микрофона (нужны права администратора)" MICROPHONE
  StrCpy $Mic "mic"
SectionEnd
Section /o "Настроить микрофон заново" RECHECK
  StrCmp $Mic "mic" 0 +2
    StrCpy $Mic "micforce"
SectionEnd
Function .onSelChange
  ${IfNot} ${SectionIsSelected} ${MICROPHONE}
    SectionSetFlags ${RECHECK} ${SF_RO}
  ${Else}
    SectionGetFlags ${RECHECK} $0
    IntOp $0 $0 & ${SF_SELECTED}
    SectionSetFlags ${RECHECK} $0
  ${EndIf}
FunctionEnd
Section "Автозапуск с Dota 2" AUTO
  StrCpy $Startup 1
SectionEnd
Section "Параметры запуска в Steam" GAME
  StrCpy $Steam 1
SectionEnd
Section "Переподключение через Dota (Insert)" REJOIN
  StrCmp $Steam 1 0 +3
  StrCmp $Mic "" +2
  StrCpy $Rejoin "dota"
SectionEnd
Section "Ярлык на рабочем столе" DESK
  StrCpy $Link "desk"
SectionEnd
; The launcher and watcher must stay idle between both ExecWait calls.
Function ReleaseUpdate
  ${If} $UpdateLock != 0
    System::Call 'kernel32::CloseHandle(p $UpdateLock)'
    StrCpy $UpdateLock 0
  ${EndIf}
FunctionEnd
Section "-Setup"
  System::Call 'kernel32::CreateMutexW(p 0, i 0, w "Local\MorphWheels.Updating.${VER}") p .r0'
  StrCpy $UpdateLock $0
  ${If} $UpdateLock == 0
    SetErrorLevel 1
    Abort "Не удалось приостановить запуск MorphWheels. Повтори установку."
  ${EndIf}
  DetailPrint "Проверяем файлы и закрываем MorphWheels…"
  ClearErrors
  ExecWait '"$PLUGINSDIR\bundle\MorphWheels.exe" -wizard=prepare' $0
  IfErrors cannotRun
  StrCpy $ResumeMode $0
  StrCmp $ResumeMode 0 success
  StrCmp $ResumeMode ${UPDATE_CLOSED} success
  StrCmp $ResumeMode ${UPDATE_TRAY} success
  StrCmp $ResumeMode ${UPDATE_WINDOW} success
  SetErrorLevel 1
  Call ReleaseUpdate
  Abort "Установка не завершена. Устрани причину ошибки и запусти мастер снова."
  cannotRun:
  MessageBox MB_ICONSTOP "Не удалось запустить модуль установки."
  SetErrorLevel 1
  Call ReleaseUpdate
  Abort
  success:
  SetOutPath "$INSTDIR"
  DetailPrint "Регистрируем удаление до изменения настроек…"
  ClearErrors
  WriteRegDWORD HKCU "${ARP}" "SetupPending" 1
  IfErrors regerror
  WriteRegDWORD HKCU "${ARP}" "RemovalReady" 0
  IfErrors regerror
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  IfErrors regerror
  WriteRegStr HKCU "${ARP}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${ARP}" "DisplayName" "MorphWheels"
  WriteRegStr HKCU "${ARP}" "DisplayVersion" "${VER}"
  WriteRegStr HKCU "${ARP}" "Publisher" "MorphWheels"
  WriteRegStr HKCU "${ARP}" "DisplayIcon" "$INSTDIR\MorphWheels.exe,-101"
  WriteRegStr HKCU "${ARP}" "InstallLocation" "$INSTDIR"
  WriteRegDWORD HKCU "${ARP}" "NoModify" 1
  WriteRegDWORD HKCU "${ARP}" "NoRepair" 1
  IfErrors regerror
  ; This diagnostic is optional and must never fail installation.
  DeleteRegValue HKCU "${ARP}" "SetupProcessToPageMs"
  ${If} $ReadyMs != ""
    WriteRegDWORD HKCU "${ARP}" "SetupProcessToPageMs" $ReadyMs
  ${EndIf}
  ClearErrors
  ExecWait '"$PLUGINSDIR\bundle\MorphWheels.exe" -wizard=$Link$Mic$Rejoin$Startup$Steam' $0
  IfErrors cannotRun
  StrCpy $InstallResult $0
  StrCpy $ResultText "Клиент установлен. Параметры чата и PTT доступны в разделе «Дополнительно». Для настройки микрофона открой меню «Пуск»."
  ${If} $0 == 3
    StrCpy $ResultText "Клиент установлен. Настройка микрофона не завершена. Закрой клиент и открой «Пуск → Настройка микрофона MorphWheels»."
  ${ElseIf} $0 != 0
    SetErrorLevel 1
    Call ReleaseUpdate
    Abort "Пакет зарегистрирован. Повтори установку для завершения настройки или удали приложение через параметры Windows."
  ${ElseIf} $Mic != ""
    StrCpy $ResultText "Клиент и эффект установлены. В Dota 2 выбери тот же микрофон. Авто-PTT управляется в разделе «Дополнительно → Чат и PTT»."
  ${EndIf}
  ; Do not report success before the library and the package have committed.
  ClearErrors
  ExecWait '"$PLUGINSDIR\bundle\MorphWheels.exe" -wizard=commit' $1
  IfErrors cannotRun
  StrCmp $1 0 done
  SetErrorLevel 1
  Call ReleaseUpdate
  Abort "Не удалось завершить обновление. Повтори установку тем же установщиком."
  regerror:
    MessageBox MB_ICONSTOP "Файлы установлены, но не удалось зарегистрировать удаление в Windows. Повтори установку."
    SetErrorLevel 1
    Call ReleaseUpdate
    Abort
  done:
  ClearErrors
  WriteRegDWORD HKCU "${ARP}" "SetupPending" $InstallResult
  IfErrors regerror
  Call ReleaseUpdate
  Call ResumeClient
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${CORE} "Приложение, три стандартных пака, два дополнительных и локальный файл GSI для определения матча. При необходимости установится WebView2."
  !insertmacro MUI_DESCRIPTION_TEXT ${MICROPHONE} "Микрофон подключается при запуске. При обновлении эффекта подтверди запрос Windows и проверь выбранный вход. Звук ненадолго прервётся."
  !insertmacro MUI_DESCRIPTION_TEXT ${RECHECK} "Повторно выбрать вход при обновлении. Если микрофон занят, мастер покажет приложения и дождётся освобождения. Нужны права администратора."
  !insertmacro MUI_DESCRIPTION_TEXT ${AUTO} "Запускает фоновый процесс при входе в Windows. Колёса активируются в матче."
  !insertmacro MUI_DESCRIPTION_TEXT ${REJOIN} "Требует микрофон и настройку Steam. Добавляет +exec и резервирует Insert в Dota. Сними флажок, если используешь эту клавишу. При общем микрофоне клиент проверяет вход через игру и запрашивает возврат прежнего выбора."
  !insertmacro MUI_DESCRIPTION_TEXT ${GAME} "Добавляет -gamestateintegration для определения матча. Перезапуск Steam требует подтверждения."
  !insertmacro MUI_DESCRIPTION_TEXT ${DESK} "Добавляет ярлык для запуска MorphWheels."
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Function un.onInit
  !insertmacro scope
  !insertmacro single
  StrCmp $INSTDIR "${DEST}" locationOK
  MessageBox MB_ICONSTOP "Запусти удаление из параметров Windows."
  Abort
  locationOK:
  ReadRegStr $0 HKCU "${ARP}" "InstallLocation"
  ${If} $0 != ""
  ${AndIf} $0 != $INSTDIR
    MessageBox MB_ICONSTOP "Обнаружена другая установленная версия. Открой список приложений Windows."
    Abort
  ${EndIf}
FunctionEnd
Section "Uninstall"
  SetOutPath "$TEMP"
  DetailPrint "Закрываем MorphWheels и проверяем настройки игры…"
  ; Only signal the installed client after the user confirms removal.
  System::Call 'kernel32::CreateMutexW(p 0, i 0, w "Local\MorphWheels.Removing.${VER}") p .r0'
  StrCpy $RemovalLock $0
  StrCmp $RemovalLock 0 blocked
  ; A previous run may have removed the launcher before the wizard
  ; could delete itself. Only finish that last step for our exact entry.
  IfFileExists "$INSTDIR\MorphWheels.exe" cleanup
  ClearErrors
  ReadRegStr $1 HKCU "${ARP}" "InstallLocation"
  IfErrors blocked
  StrCmp $1 $INSTDIR 0 blocked
  ReadRegDWORD $1 HKCU "${ARP}" "RemovalReady"
  IfErrors blocked
  StrCmp $1 1 removeWizard blocked
  cleanup:
  ClearErrors
  ExecWait '"$INSTDIR\MorphWheels.exe" -uninstall' $0
  IfErrors blocked
  StrCmp $0 0 remove
  blocked:
    ${If} $RemovalLock != 0
      System::Call 'kernel32::CloseHandle(p $RemovalLock)'
    ${EndIf}
    SetErrorLevel 1
    Abort "Удаление не завершено. Проверь сообщение MorphWheels и повтори попытку."
  remove:
  ClearErrors
  Delete "$INSTDIR\MorphSession.exe"
  Delete "$INSTDIR\MorphAudioSend.exe"
  Delete "$INSTDIR\MorphAudioCapture.dll"
!ifdef MORPHAUDIO_STAGE
  Delete "$INSTDIR\MorphAudioCapture.inf"
  Delete "$INSTDIR\MorphAudioCapture.cat"
  Delete "$INSTDIR\MorphAudioExtension.inf"
  Delete "$INSTDIR\MorphAudioExtension.cat"
!endif
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\THIRD_PARTY_NOTICES.txt"
  Delete "$INSTDIR\MorphWheelsClient.exe"
  IfErrors busyApp
  ; Mark the final step only after app cleanup and all other deletes.
  WriteRegDWORD HKCU "${ARP}" "RemovalReady" 1
  IfErrors busyApp
  Delete "$INSTDIR\MorphWheels.exe"
  IfErrors busyApp
  removeWizard:
  ClearErrors
  Delete "$INSTDIR\Uninstall.exe"
  IfErrors busyApp
  DeleteRegKey HKCU "${ARP}"
  IfErrors registrationError
  RMDir "$INSTDIR"
  RMDir "$LOCALAPPDATA\MorphWheels"
  Goto finished
  registrationError:
    System::Call 'kernel32::CloseHandle(p $RemovalLock)'
    SetErrorLevel 1
    Abort "Файлы удалены, но Windows не удалось убрать запись приложения. Повтори установку и удаление."
  busyApp:
    System::Call 'kernel32::CloseHandle(p $RemovalLock)'
    MessageBox MB_ICONSTOP "Не все файлы удалены. Закрой MorphWheels, повтори удаление или восстанови приложение через установщик."
    SetErrorLevel 1
    Abort
  finished:
    System::Call 'kernel32::CloseHandle(p $RemovalLock)'
SectionEnd
