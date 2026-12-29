# Микрофоны Windows x64

Системный эффект из установщика описан в [session/README.md](session/README.md). Далее описана отдельная диагностика и интеграция постоянного пакета.

# Голосовой модуль

Для Windows нужна отдельная сборка [MorphAudio v0.1.0](https://github.com/RavenInd/MorphAudio) для x64. В x64 Native Tools собери модуль из соседнего каталога командой `tools\build.cmd`. Затем в PowerShell из корня MorphWheels запусти

```powershell
New-Item -Type Directory -Force dist | Out-Null
Copy-Item ..\MorphAudio\build\MorphAudioSend.exe, ..\MorphAudio\build\MorphAudioCapture.dll dist
& .\dist\MorphAudioSend.exe --offline-test
if ($LASTEXITCODE -ne 0) { throw 'MorphAudio offline test failed' }
```

Обе программы должны происходить из одной версии. Сверь контрольные суммы скачанных сборок. Собери клиент и NSIS по инструкции в корне. Лицензия отдельного модуля включена в THIRD_PARTY_NOTICES.txt.

DLL рядом с программой служит для автономной диагностики. Живой режим требует отдельного доверенного пакета APO, привязки к микрофону и явного разрешения на конкретный SID пользователя. До такой проверки передача отключена. Этот установщик не меняет доверенные сертификаты и не добавляет аудиоустройства. Не совмещай с предыдущим модулем на одном микрофоне. Отдельный запуск старого стенда не подтверждает работоспособность новой версии.

Для NixOS оставлен локальный клиент PipeWire из linux/pipewire.cpp. Windows-библиотека ему не нужна.

Порядок подготовки подписанного пакета и границы автоматизации описаны в [инструкции для сборки](../installer/INTEGRATION.md).
