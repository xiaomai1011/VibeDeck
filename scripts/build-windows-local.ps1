#Requires -Version 5.1
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$candidate = Join-Path $root ('build/windows-local/' + [guid]::NewGuid().ToString('N'))

Push-Location -LiteralPath $root
try {
    & go tool mygo build -platform windows/amd64 -skip-installer -o $candidate
    if ($LASTEXITCODE -ne 0) { throw "MyGo build failed (exit $LASTEXITCODE)." }
} finally {
    Pop-Location
}

$appDir = Join-Path $candidate 'windows-amd64'
$exe = Join-Path $appDir 'VibeDeck.exe'
if (!(Test-Path -LiteralPath $exe -PathType Leaf)) { throw "Expected VibeDeck.exe in $appDir." }

# A candidate must never start with the real workspace, even with no arguments
# or when the Windows shell has inherited a global VIBEDECK_DATA_DIR.
$testDir = Join-Path $candidate 'smoke-workspace'
New-Item -ItemType Directory -Path $testDir | Out-Null
$fixture = @{
    version = 1
    user = @{ login = 'windows-launch-test'; name = 'Windows local preview' }
    settings = @{ username = 'windows-launch-test'; syncOnStart = $false }
    projects = @()
}
$utf8 = [System.Text.UTF8Encoding]::new($false)
[System.IO.File]::WriteAllText((Join-Path $testDir 'vibedeck.json'), ($fixture | ConvertTo-Json -Depth 4), $utf8)
[System.IO.File]::WriteAllText((Join-Path $appDir 'VibeDeck.workspace'), "..\smoke-workspace`r`n", $utf8)

# This shortcut is for the candidate directory only. It is not a launcher and
# does not replace or add anything on the Windows desktop.
$link = Join-Path $candidate 'VibeDeck Local Test.lnk'
$shell = New-Object -ComObject WScript.Shell
$shortcut = $shell.CreateShortcut($link)
$shortcut.TargetPath = $exe
$shortcut.WorkingDirectory = $appDir
$shortcut.IconLocation = "$exe,0"
$shortcut.Description = 'VibeDeck local startup test (isolated workspace)'
$shortcut.Save()

[pscustomobject]@{
    Executable = $exe
    Shortcut = $link
    Workspace = $testDir
    SHA256 = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash
}
