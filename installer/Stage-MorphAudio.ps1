# Windows release engineering only. Does not register, trust or activate an APO.
[CmdletBinding()]
param(
 [Parameter(Mandatory)][string]$Package,
 [Parameter(Mandatory)][string]$Approval,
 [Parameter(Mandatory)][string]$SignTool
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$names = @('MorphAudioCapture.dll','MorphAudioCapture.inf','MorphAudioCapture.cat','MorphAudioExtension.inf','MorphAudioExtension.cat')
function Assert-Plain([string]$Path,[bool]$Directory=$false) {
    $item=Get-Item -LiteralPath $Path -Force
    if ($item.PSIsContainer -ne $Directory -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw "Refusing link or wrong type: $Path" }
    if (!$Directory -and ($item.Length -lt 1 -or $item.Length -gt 32MB)) { throw "Bad length: $Path" }
}
function Verify-Signature([string[]]$Arguments) {
    & $SignTool verify @Arguments | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "SignTool verification failed ($LASTEXITCODE)" }
}
function SHA256Hex([byte[]]$Bytes) {
    $sha=[Security.Cryptography.SHA256]::Create()
    try { return [BitConverter]::ToString($sha.ComputeHash($Bytes)).Replace('-','').ToLowerInvariant() } finally { $sha.Dispose() }
}
function Read-Pin([string]$Root) {
    [byte[]]$hashes=@()
    foreach($name in $names) {
        $path=Join-Path $Root $name
        Assert-Plain $path
        $expected=$approved.files.$name
        $actual=(Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash
        if ($expected -notmatch '^[a-fA-F0-9]{64}$' -or $expected -ne $actual) {throw "Unapproved release hash: $name"}
        for($i=0;$i -lt 64;$i+=2){$hashes += [Convert]::ToByte($actual.Substring($i,2),16)}
    }
    return SHA256Hex $hashes
}
Assert-Plain $Package $true
Assert-Plain $Approval
$source=(Get-Item -LiteralPath $Package).FullName
$approvalPath=(Get-Item -LiteralPath $Approval).FullName
if ($approvalPath.StartsWith($source+[IO.Path]::DirectorySeparatorChar,[StringComparison]::OrdinalIgnoreCase)) {throw 'Use an independent, reviewed release approval outside the package'}
$approved=Get-Content -LiteralPath $approvalPath -Raw | ConvertFrom-Json
if ($approved.schema -ne 1 -or $approved.hardwareId -cne 'USB\VID_03F0&PID_0294&REV_4101&MI_00') {throw 'Unsupported release profile'}
$entries=@(Get-ChildItem -LiteralPath $source -Force)
if ($entries.Count -ne $names.Count -or @($entries | Where-Object {$_.Name -cnotin $names}).Count -ne 0) { throw 'Expected exactly the five reviewed APO files' }
$pin=Read-Pin $source
foreach($name in @($names[0],$names[2],$names[4])) {
    if ($approved.signers.$name -notmatch '^[a-fA-F0-9]{64}$') {throw "Missing approved certificate digest for $name"}
}
$capture=[IO.File]::ReadAllText((Join-Path $source $names[1]))
$extension=[IO.File]::ReadAllText((Join-Path $source $names[3]))
foreach ($item in @('Class=AudioProcessingObject','CatalogFile=MorphAudioCapture.cat','MorphAudioCapture.dll=SignatureAttributes.PETrust','PETrust=true','SWC\MorphAudio_QuadCastS_4101_MI00','{9464E883-BAB4-4FFD-B02D-4AE793510D33}')) {
    if (!$capture.Contains($item)){throw 'Unexpected capture INF'}
}
foreach ($item in @('Class=Extension','CatalogFile=MorphAudioExtension.cat',$approved.hardwareId,'ComponentIDs=MorphAudio_QuadCastS_4101_MI00','{9464E883-BAB4-4FFD-B02D-4AE793510D33}')) {
    if (!$extension.Contains($item)){throw 'Unexpected extension INF'}
}
if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) {throw 'Windows trust verification required'}
Assert-Plain $SignTool
$SignTool=(Get-Item -LiteralPath $SignTool).FullName
$toolSig=Get-AuthenticodeSignature -LiteralPath $SignTool
if ($toolSig.Status -ne 'Valid' -or $toolSig.SignerCertificate.Subject -notmatch 'O=Microsoft Corporation(,|$)' -or [IO.Path]::GetFileName($SignTool) -ne 'signtool.exe'){throw 'Use the trusted Microsoft SDK SignTool'}
$dist=Join-Path $PSScriptRoot '..\dist'
New-Item -Path $dist -ItemType Directory -Force | Out-Null
Assert-Plain $dist $true
$out=Join-Path $dist 'apo'
if (Test-Path -LiteralPath $out) {throw 'Review and remove the previous dist/apo first'}
$tmp=Join-Path $dist ('.apo-'+[Guid]::NewGuid().ToString('N'))
New-Item -Path $tmp -ItemType Directory | Out-Null
try {
    foreach($name in $names){[IO.File]::Copy((Join-Path $source $name),(Join-Path $tmp $name),$false)}
    if ((Read-Pin $tmp) -ne $pin){throw 'Staged bytes changed'}
    foreach($name in @($names[0],$names[2],$names[4])) {
        $file=Join-Path $tmp $name
        $signature=Get-AuthenticodeSignature -LiteralPath $file
        if ($signature.Status -ne 'Valid' -or $signature.SignatureType -ne 'Authenticode' -or (SHA256Hex $signature.SignerCertificate.RawData) -ne $approved.signers.$name) {throw "Untrusted publisher or invalid signature: $name"}
        Verify-Signature @('/pa','/v',$file)
        if ($name.EndsWith('.cat')) {Verify-Signature @('/kp','/v',$file)}
    }
    foreach($i in 0,1,3) {
        $cat=if ($i -eq 3) {$names[4]} else {$names[2]}
        Verify-Signature @('/kp','/v','/c',(Join-Path $tmp $cat),(Join-Path $tmp $names[$i]))
    }
    if ((Read-Pin $tmp) -ne $pin){throw 'Package changed during verification'}
    [IO.Directory]::Move($tmp,$out)
    return $pin
} finally {
    if (Test-Path -LiteralPath $tmp) {Remove-Item -LiteralPath $tmp -Recurse -Force}
}
