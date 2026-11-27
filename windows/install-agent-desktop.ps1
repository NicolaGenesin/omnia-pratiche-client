[CmdletBinding()]
param(
    [string] $Destination = (Join-Path $env:LOCALAPPDATA 'OmniaStep2\tools\v1.3.1'),
    [string] $ArchivePath
)
$ErrorActionPreference = 'Stop'
$uri = 'https://github.com/vercel-labs/agent-desktop/releases/download/v1.3.1/agent-desktop-v1.3.1-x86_64-pc-windows-msvc.tar.gz'
$archiveHash = '6ee4b1e078f4e78792e79f16e32e4a78b9919464aa3c55629b7e27ed53a08c13'
$exeHash = 'a7ef5e539fb97287a35eb9ed49d3803b4d6bd705bc4106eb28617229f9be679e'
$stage = Join-Path ([IO.Path]::GetTempPath()) ('omnia-agent-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $stage | Out-Null
try {
    $archive = $ArchivePath
    if (-not $archive) {
        $archive = Join-Path $stage 'agent-desktop.tar.gz'
        Invoke-WebRequest -Uri $uri -OutFile $archive -UseBasicParsing
    }
    if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ine $archiveHash) {
        throw 'Agent archive SHA256 mismatch. No executable installed.'
    }
    $tar = Join-Path $env:SystemRoot 'System32\tar.exe'
    & $tar -xzf $archive -C $stage agent-desktop.exe
    if ($LASTEXITCODE -ne 0) { throw 'Could not extract the pinned agent archive.' }
    $exe = Join-Path $stage 'agent-desktop.exe'
    if ((Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash -ine $exeHash) {
        throw 'Agent executable SHA256 mismatch. No executable installed.'
    }
    New-Item -ItemType Directory -Path $Destination -Force | Out-Null
    $target = Join-Path $Destination 'agent-desktop.exe'
    Copy-Item -LiteralPath $exe -Destination $target -Force
    if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ine $exeHash) { throw 'Installed file SHA256 mismatch.' }
    (Resolve-Path -LiteralPath $target).Path
} finally {
    Remove-Item -LiteralPath $stage -Recurse -Force
}
