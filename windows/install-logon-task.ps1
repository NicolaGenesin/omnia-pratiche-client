# Run as the same signed-in Windows user as the companion. No password or SYSTEM task.
[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)] [string] $Executable,
    [Parameter(Mandatory=$true)] [string] $Config,
    [switch] $ManagedReleases
)
$ErrorActionPreference = 'Stop'
$taskName = 'Omnia Step 2 Companion'
$exeItem = Get-Item -LiteralPath $Executable
$configItem = Get-Item -LiteralPath $Config
if ($exeItem.PSIsContainer -or $exeItem.Extension -ine '.exe' -or $configItem.PSIsContainer) {
    throw 'Supply existing companion executable and configuration files.'
}
$exePath = $exeItem.FullName
$configPath = $configItem.FullName
if ($exePath.StartsWith('\\') -or $configPath.StartsWith('\\') -or $configPath.Contains('"')) {
    throw 'Use local Windows paths.'
}
$who = [System.Security.Principal.WindowsIdentity]::GetCurrent()
if ($who.IsSystem -or [Diagnostics.Process]::GetCurrentProcess().SessionId -eq 0) {
    throw 'Run from the intended signed-in desktop user, not SYSTEM or Session 0.'
}
$user = $who.Name
$arguments = '-config "' + $configPath + '"'
if ($ManagedReleases) {
    $installed = & $exePath -config $configPath -list-releases
    if ($LASTEXITCODE -ne 0 -or -not ($installed | Where-Object { $_ -match '^selected=v[0-9]+\.[0-9]+\.[0-9]+ ' })) {
        throw 'Open the release picker and select a local release before enabling managed logon.'
    }
    $arguments += ' -launch'
}
$oldTask = Get-ScheduledTask -TaskName $taskName -ErrorAction SilentlyContinue
if ($oldTask -and $oldTask.State -eq 'Running') { throw 'Do not reconfigure a running companion. Migrate at an idle maintenance window.' }
$action = New-ScheduledTaskAction -Execute $exePath -Argument $arguments -WorkingDirectory $exeItem.DirectoryName
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
$principal = New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
Register-ScheduledTask -TaskName $taskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
Get-ScheduledTask -TaskName $taskName
