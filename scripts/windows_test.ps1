# Offline lifecycle test. Uses a temporary LOCALAPPDATA and no PATH/keyring changes.
param([switch]$InstallerOnly)
$ErrorActionPreference='Stop'
$Scripts=$PSScriptRoot
$Temp=Join-Path ([IO.Path]::GetTempPath()) ('tofa test '+[Guid]::NewGuid().ToString('N'))
$OriginalLocal=$env:LOCALAPPDATA
$OriginalBase=$env:TOFA_RELEASE_BASE_URL
$OriginalRoot=$env:TOFA_INSTALL_DIR
$OriginalArch=$env:PROCESSOR_ARCHITECTURE
$OriginalNativeArch=$env:PROCESSOR_ARCHITEW6432
# Independent host observation: the download assertion must not repeat the
# installer's architecture detection or trust the emulated process environment.
$HostArchitectures=@(Get-CimInstance Win32_Processor | Select-Object -ExpandProperty Architecture -Unique)
if($HostArchitectures.Count -ne 1){throw 'Expected one native processor architecture'}
$HostArch=switch($HostArchitectures[0]) {9 {'amd64'} 12 {'arm64'} default {throw 'Unsupported test host architecture'}}
function Assert($Condition,[string]$Message){if(!$Condition){throw $Message}}
New-Item -ItemType Directory -Path $Temp | Out-Null
$global:TofaFixtureBytes=[Text.Encoding]::UTF8.GetBytes('fixture executable')
$global:TofaFixtureCorrupt=$false
$global:TofaFixtureChecksum='valid'
$global:TofaFixtureAsset="tofa_v0.0.0-test_windows_${HostArch}.exe"
$global:TofaDownloadFailures=0
function global:Invoke-WebRequest {
 param([switch]$UseBasicParsing,[string]$Uri,[string]$OutFile)
 $Asset=$global:TofaFixtureAsset
 if ($Uri -notin @("$env:TOFA_RELEASE_BASE_URL/$Asset", "$env:TOFA_RELEASE_BASE_URL/SHA256SUMS")) {throw "Unexpected download: $Uri"}
 if($global:TofaDownloadFailures -gt 0){
  $global:TofaDownloadFailures--
  [IO.File]::WriteAllText($OutFile,'partial response')
  throw [Net.WebException]::new('Fixture download timed out')
 }
 if($Uri.EndsWith('/SHA256SUMS')){
  $Hash=[Security.Cryptography.SHA256]::Create()
  try{$Sum=([BitConverter]::ToString($Hash.ComputeHash($global:TofaFixtureBytes))).Replace('-','').ToLower()}finally{$Hash.Dispose()}
  $Line="$Sum  $Asset"
  $Content=switch($global:TofaFixtureChecksum) {
   'valid' {$Line}
   'missing' {''}
   'other asset' {"$Sum  another-binary.exe"}
   'duplicate' {"$Line`n$Line"}
   'malformed duplicate' {"$Line`ninvalid  $Asset"}
   'incorrect' {('0'*64)+"  $Asset"}
   'extra fields' {"$Line unexpected"}
   default {throw 'Unknown checksum fixture'}
  }
  Set-Content -LiteralPath $OutFile -Value $Content -Encoding Ascii
 }else{
  if($global:TofaFixtureCorrupt){[IO.File]::WriteAllText($OutFile,'corrupt')}else{[IO.File]::WriteAllBytes($OutFile,$global:TofaFixtureBytes)}
 }
}
try {
 # Reproduce missing ARCHITEW6432 under emulation; misleading env cannot select
 # a foreign asset, including on AMD64 CI exercising the inverse case.
 $env:PROCESSOR_ARCHITECTURE=if($HostArch -eq 'arm64'){'AMD64'}else{'ARM64'}
 $env:PROCESSOR_ARCHITEW6432=$null
 $env:LOCALAPPDATA=$Temp;$env:TOFA_INSTALL_DIR=$null;$env:TOFA_RELEASE_BASE_URL='https://fixture.invalid/releases/download/v0.0.0-test'
 $OriginalPath=$env:Path
 $global:TofaDownloadFailures=1
 & (Join-Path $Scripts 'install.ps1') -Version v0.0.0-test -NoModifyPath
 Assert ($env:Path -ceq $OriginalPath) '-NoModifyPath changed the current shell'
 $Binary=Join-Path $Temp 'tofa\install\bin\tofa.exe'
 Assert (Test-Path -LiteralPath $Binary) 'Binary not installed'
 $Manifest=Join-Path $Temp 'tofa/install/.tofa-install'
 $global:TofaDownloadFailures=4
 $DownloadError=''
 try{& (Join-Path $Scripts 'install.ps1') -Version v0.0.0-test -NoModifyPath}catch{$DownloadError=$_.Exception.Message}
 Assert ($DownloadError.Contains($global:TofaFixtureAsset) -and $DownloadError.Contains('timed out')) 'Download failure must identify the asset and cause'
 Assert ($global:TofaDownloadFailures -eq 1) 'Expected three download attempts'
 Assert ((Get-Content -Raw -LiteralPath $Binary) -eq 'fixture executable') 'Failed download changed installed executable'
 $global:TofaDownloadFailures=0
 $OriginalManifest=Get-Content -Raw -LiteralPath $Manifest
 $global:TofaFixtureBytes=[Text.Encoding]::UTF8.GetBytes('replacement executable')
 foreach($Case in @('missing','other asset','duplicate','malformed duplicate','incorrect','extra fields')) {
  $global:TofaFixtureChecksum=$Case;$Rejected=$false
  try{& (Join-Path $Scripts 'install.ps1') -Version v0.0.0-test -NoModifyPath}catch{
   Assert ($_.Exception.Message -match 'checksum') "Unexpected failure for ${Case}: $_"
   $Rejected=$true
  }
  Assert $Rejected "Invalid checksum accepted: $Case"
  Assert ((Get-Content -Raw -LiteralPath $Binary) -eq 'fixture executable') "Failed upgrade changed binary: $Case"
  Assert ((Get-Content -Raw -LiteralPath $Manifest) -eq $OriginalManifest) "Failed upgrade changed ownership: $Case"
 }
 $global:TofaFixtureChecksum='valid'
 $global:TofaFixtureBytes=[Text.Encoding]::UTF8.GetBytes('fixture executable')
 & (Join-Path $Scripts 'install.ps1') -Version v0.0.0-test -NoModifyPath
 $global:TofaFixtureCorrupt=$true;$Rejected=$false
 try{& (Join-Path $Scripts 'install.ps1') -Version v0.0.0-test -NoModifyPath}catch{$Rejected=$true}
 Assert $Rejected 'Corrupt upgrade accepted'
 Assert ((Get-Content -Raw -LiteralPath $Binary) -eq 'fixture executable') 'Failed upgrade changed binary'
 if ($InstallerOnly) {Write-Host 'Offline PowerShell installer checks passed (uninstall not exercised).'; return}
 $Config=Join-Path $Temp 'tofa'
 Set-Content -LiteralPath (Join-Path $Config 'config.yml') -Value 'version: 1'
 Set-Content -LiteralPath (Join-Path $Config 'credentials.yml') -Value 'fixture: synthetic-key'
 Set-Content -LiteralPath (Join-Path $Config 'unrelated.txt') -Value 'keep'
 Set-Content -LiteralPath (Join-Path $Temp 'tofa/install/unrelated.txt') -Value 'keep installation neighbor'
 & (Join-Path $Scripts 'uninstall.ps1')
 Assert (!(Test-Path -LiteralPath $Binary)) 'Binary retained'
 Assert (Test-Path -LiteralPath (Join-Path $Config 'credentials.yml')) 'Default uninstall deleted credential'
 $global:TofaFixtureCorrupt=$false
 & (Join-Path $Scripts 'install.ps1') -Version v0.0.0-test -NoModifyPath
 Assert (Test-Path -LiteralPath $Binary) 'Retained installation cannot be reused'
 Assert ((Get-Content -Raw -LiteralPath (Join-Path $Temp 'tofa/install/unrelated.txt')).Trim() -eq 'keep installation neighbor') 'Reinstall changed unrelated file'
 Assert ((Get-Content -Raw -LiteralPath (Join-Path $Config 'credentials.yml')).Trim() -eq 'fixture: synthetic-key') 'Reinstall changed saved credential'
 & (Join-Path $Scripts 'uninstall.ps1') -Purge
 Assert (!(Test-Path -LiteralPath (Join-Path $Config 'credentials.yml'))) 'Purge retained credential'
 Assert (Test-Path -LiteralPath (Join-Path $Config 'unrelated.txt')) 'Purge deleted unrelated file'
 Assert (Test-Path -LiteralPath (Join-Path $Temp 'tofa/install/unrelated.txt')) 'Purge deleted installation neighbor'
 Assert (!(Test-Path -LiteralPath $Manifest)) 'Purge retained ownership marker'
 Write-Host 'Offline Windows installer lifecycle passed.'
}finally{
 Remove-Item Function:\Invoke-WebRequest
 Remove-Variable TofaFixtureBytes,TofaFixtureCorrupt,TofaFixtureChecksum,TofaFixtureAsset,TofaDownloadFailures -Scope Global
 $env:PROCESSOR_ARCHITECTURE=$OriginalArch;$env:PROCESSOR_ARCHITEW6432=$OriginalNativeArch
 $env:LOCALAPPDATA=$OriginalLocal;$env:TOFA_RELEASE_BASE_URL=$OriginalBase;$env:TOFA_INSTALL_DIR=$OriginalRoot
 Remove-Item -LiteralPath $Temp -Recurse -Force
}
