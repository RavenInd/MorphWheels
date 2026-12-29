# Windows only. Run once per sample and close the wizard manually.
# Does not confirm, install or change any settings.
param([Parameter(Mandatory=$true)][string]$Path)
$ErrorActionPreference = "Stop"
$installer = Get-Item -LiteralPath $Path
if ($installer.Name -notmatch '^MorphWheels-[0-9.]+-Setup\.exe$') {throw 'Choose a MorphWheels setup executable.'}
$clock = [Diagnostics.Stopwatch]::StartNew()
$process = Start-Process -FilePath $installer.FullName -PassThru
do {
    $process.Refresh()
    if ($process.HasExited) {throw "Setup exited before showing a window, exit code $($process.ExitCode)"}
    if ($clock.Elapsed.TotalSeconds -gt 60) {throw 'No visible wizard within 60 seconds.'}
    if ($process.MainWindowHandle -ne [IntPtr]::Zero -and $process.MainWindowTitle -match 'MorphWheels') {break}
    Start-Sleep -Milliseconds 15
} while ($true)
$clock.Stop()
[pscustomobject]@{
    File = $installer.Name
    FirstVisibleWindowMs = $clock.ElapsedMilliseconds
    Bytes = $installer.Length
    Caption = $process.MainWindowTitle
}
