# Run from a permanent installation directory after testing sim.conf.
$ErrorActionPreference = 'Stop'
$exe = Join-Path $PSScriptRoot 'SimRegister.exe'
if (!(Test-Path $exe) -or !(Test-Path (Join-Path $PSScriptRoot 'sim.conf'))) {throw 'Expected SimRegister.exe and sim.conf'}
if (Get-Service -Name SimRegister -ErrorAction SilentlyContinue) {throw 'Service already exists'}
$account = Get-Credential -Message 'Dedicated Windows account with Log on as a service right'
if (!$account) {throw 'No service account selected'}
New-Service -Name SimRegister -DisplayName 'SIM Register 3' -BinaryPathName ('"'+$exe+'"') -StartupType Automatic -Credential $account
Start-Service -Name SimRegister
