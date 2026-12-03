#Requires -Version 5.1
[CmdletBinding()]
param(
    # Directory of a locally installed, unmodified Windows x64 Electron runtime.
    [Parameter(Mandatory = $true)]
    [string] $ElectronDist
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$hostFiles = Join-Path $root 'electron'
$runtimeSource = (Resolve-Path -LiteralPath $ElectronDist).ProviderPath
$sourceExe = Join-Path $runtimeSource 'electron.exe'
if (!(Test-Path -LiteralPath $sourceExe -PathType Leaf) -or !(Test-Path -LiteralPath (Join-Path $runtimeSource 'resources/default_app.asar') -PathType Leaf)) {
    throw 'ElectronDist must contain electron.exe and resources/default_app.asar.'
}
$sourceHash = (Get-FileHash -LiteralPath $sourceExe -Algorithm SHA256).Hash
$candidate = Join-Path $root ('build/windows-electron/' + [guid]::NewGuid().ToString('N'))
$app = Join-Path $candidate 'app'
$workspace = Join-Path $app 'smoke-workspace'
New-Item -ItemType Directory -Path $workspace | Out-Null

$fixture = Join-Path $hostFiles 'fixtures/vibedeck.json'
Copy-Item -LiteralPath $fixture -Destination (Join-Path $workspace 'vibedeck.json')
Copy-Item -LiteralPath @((Join-Path $hostFiles 'main.cjs'), (Join-Path $hostFiles 'host-policy.cjs'), (Join-Path $hostFiles 'preload.cjs')) -Destination $app
Copy-Item -LiteralPath (Join-Path $root 'resources/icon.png') -Destination (Join-Path $app 'icon.png')
$ico = Join-Path $root 'resources/VibeDeck.ico'
if (Test-Path -LiteralPath $ico -PathType Leaf) {
    Copy-Item -LiteralPath $ico -Destination (Join-Path $app 'icon.ico')
}
[System.IO.File]::WriteAllText((Join-Path $app 'package.json'), '{"name":"vibedeck-preview","version":"1.0.0","private":true,"main":"main.cjs"}', [System.Text.UTF8Encoding]::new($false))

Push-Location -LiteralPath $root
try {
    $goRoot = & go env GOROOT
    if ($LASTEXITCODE -ne 0) { throw 'Go toolchain not available.' }
    Copy-Item -LiteralPath (Join-Path $goRoot 'lib/wasm/wasm_exec.js') -Destination (Join-Path $app 'wasm_exec.cjs')
    $envBefore = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
    try {
        $env:GOOS = 'js'
        $env:GOARCH = 'wasm'
        $env:CGO_ENABLED = '0'
        & go build -mod=readonly -trimpath -o (Join-Path $app 'backend.wasm') .
        if ($LASTEXITCODE -ne 0) { throw "Go WASM build failed (exit $LASTEXITCODE)." }
    } finally {
        foreach ($key in $envBefore.Keys) { [Environment]::SetEnvironmentVariable($key, $envBefore[$key], 'Process') }
    }
    & (Join-Path $root 'node_modules/.bin/vite.cmd') build --config vite.electron.config.ts --outDir (Join-Path $app 'dist')
    if ($LASTEXITCODE -ne 0) { throw "Electron renderer build failed (exit $LASTEXITCODE)." }
} finally {
    Pop-Location
}

if ((Get-FileHash -LiteralPath $sourceExe -Algorithm SHA256).Hash -ne $sourceHash) {
    throw 'The installed Electron runtime changed while this preview was being built.'
}

# Like the StudyNext development shortcut, use the installed runtime in place
# and pass only the application directory. No wrapper or native VibeDeck EXE.
$link = Join-Path $candidate 'VibeDeck Electron Preview.lnk'
$shell = New-Object -ComObject WScript.Shell
$shortcut = $shell.CreateShortcut($link)
$shortcut.TargetPath = $sourceExe
$shortcut.Arguments = '"' + $app + '"'
$shortcut.WorkingDirectory = $app
$shortcut.Description = 'VibeDeck Electron preview (isolated workspace)'
if (Test-Path -LiteralPath (Join-Path $app 'icon.ico') -PathType Leaf) {
    $shortcut.IconLocation = (Join-Path $app 'icon.ico') + ',0'
}
$shortcut.Save()

[pscustomobject]@{
    Shortcut = $link
    Executable = $sourceExe
    RuntimeSHA256 = $sourceHash
    Workspace = $workspace
}
