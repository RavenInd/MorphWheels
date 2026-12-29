# Use a clean Windows x64 build directory with a matching MorphAudio sender.
[CmdletBinding(DefaultParameterSetName='Preview')]
param(
 [Parameter(Mandatory,ParameterSetName='Staged')][string]$Package,
 [Parameter(Mandatory,ParameterSetName='Staged')][string]$Approval,
 [Parameter(Mandatory,ParameterSetName='Staged')][string]$SignTool
)
$ErrorActionPreference='Stop'
$flags='-s -w -H windowsgui'
$options=@('-INPUTCHARSET','UTF8')
if ($PSCmdlet.ParameterSetName -eq 'Staged') {
    $pin=& "$PSScriptRoot/Stage-MorphAudio.ps1" -Package $Package -Approval $Approval -SignTool $SignTool
    if ($pin -isnot [string] -or $pin -cnotmatch '^[a-f0-9]{64}$'){throw 'Invalid verifier output'}
    $flags+=" -X main.audioPackagePin=$pin"
    $options+='-DMORPHAUDIO_STAGE'
}
$old=@($env:GOOS,$env:GOARCH,$env:CGO_ENABLED)
Push-Location "$PSScriptRoot/.."
try {
    $env:GOOS='windows';$env:GOARCH='amd64';$env:CGO_ENABLED='0'
    $helper=(Get-FileHash -Algorithm SHA256 -LiteralPath 'dist/MorphSession.exe').Hash.ToLowerInvariant()
    $flags+=" -X main.quadHash=$helper"
    & go build -mod=vendor -trimpath -buildvcs=false -ldflags $flags -o dist/MorphWheels.exe .
    if ($LASTEXITCODE -ne 0) {throw 'App build failed'}
    & go build -mod=vendor -trimpath -buildvcs=false -ldflags '-s -w -H windowsgui' -o dist/MorphWheelsClient.exe ./cmd/client
    if ($LASTEXITCODE -ne 0){throw 'Client build failed'}
    & makensis @options installer/setup.nsi
    if ($LASTEXITCODE -ne 0){throw 'Setup build failed'}
} finally {
    $env:GOOS,$env:GOARCH,$env:CGO_ENABLED=$old
    Pop-Location
}
