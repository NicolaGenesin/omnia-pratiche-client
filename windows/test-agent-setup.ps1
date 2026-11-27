# Offline contract test: a forged archive must be rejected before extracting or installing anything.
$ErrorActionPreference = 'Stop'
$stage = Join-Path ([IO.Path]::GetTempPath()) ('omnia-contract-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $stage | Out-Null
try {
    $fake = Join-Path $stage 'fake.tar.gz'
    $destination = Join-Path $stage 'destination'
    [IO.File]::WriteAllText($fake, 'synthetic invalid archive')
    $rejected = $false
    try {
        & (Join-Path $PSScriptRoot 'install-agent-desktop.ps1') -ArchivePath $fake -Destination $destination | Out-Null
    } catch {
        if ($_ -notlike '*SHA256 mismatch*') { throw }
        $rejected = $true
    }
    if (-not $rejected -or (Test-Path -LiteralPath $destination)) { throw 'Invalid dependency was not rejected safely.' }
    Write-Output 'PASS: invalid dependency digest rejected before installation.'
} finally {
    Remove-Item -LiteralPath $stage -Recurse -Force
}
