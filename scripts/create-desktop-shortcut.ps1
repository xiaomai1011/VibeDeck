#Requires -Version 5.1
<#
.SYNOPSIS
  Build VibeDeck's Go WASM desktop host bundle and create a Desktop shortcut
  that launches strictly through Microsoft/OpenJS-signed runtimes (wscript.exe
  -> node.exe -> msedge.exe --app) so Windows SmartScreen never warns about an
  unsigned custom executable.
#>
[CmdletBinding()]
param(
    [string]$ShortcutName = 'VibeDeck.lnk',
    [switch]$SkipWebBuild,
    [switch]$SkipBackendBuild,
    [switch]$SkipShortcut
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$stage = Join-Path $root 'build\desktop-host'
New-Item -ItemType Directory -Force -Path $stage | Out-Null

Push-Location -LiteralPath $root
try {
    if (-not $SkipWebBuild) {
        & npm.cmd run build:web
        if ($LASTEXITCODE -ne 0) { throw "Frontend build failed (exit $LASTEXITCODE)." }
    }

    if (-not $SkipBackendBuild) {
        # Locate Go (prefer GOROOT, sibling tools/goroot, PATH, or default Windows install).
        $goCandidates = @()
        if ($env:GOROOT) { $goCandidates += (Join-Path $env:GOROOT 'bin\go.exe') }
        $goCandidates += (Join-Path (Split-Path -Parent $root) 'tools\goroot\bin\go.exe')
        $goExe = $goCandidates | Where-Object { Test-Path -LiteralPath $_ -PathType Leaf } | Select-Object -First 1
        if (-not $goExe) {
            $cmd = Get-Command go -ErrorAction SilentlyContinue
            if ($cmd) { $goExe = $cmd.Source }
        }
        if (-not $goExe -and (Test-Path -LiteralPath 'C:\Program Files\Go\bin\go.exe' -PathType Leaf)) {
            $goExe = 'C:\Program Files\Go\bin\go.exe'
        }
        if (-not $goExe) { throw 'Go executable not found. Set GOROOT or add go to PATH.' }
        $goRoot = Split-Path -Parent (Split-Path -Parent $goExe)
        $prevEnv = @{
            GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED
            GOROOT = $env:GOROOT; GOTOOLCHAIN = $env:GOTOOLCHAIN
        }
        try {
            $env:GOOS = 'js'
            $env:GOARCH = 'wasm'
            $env:CGO_ENABLED = '0'
            $env:GOROOT = $goRoot
            $env:GOTOOLCHAIN = 'local'
            & $goExe build -buildvcs=false -mod=readonly -trimpath -o (Join-Path $stage 'backend.wasm') .
            if ($LASTEXITCODE -ne 0) { throw "Go WASM build failed (exit $LASTEXITCODE)." }
        } finally {
            foreach ($k in $prevEnv.Keys) { [Environment]::SetEnvironmentVariable($k, $prevEnv[$k], 'Process') }
        }

        $wasmExec = Join-Path $goRoot 'lib\wasm\wasm_exec.js'
        if (!(Test-Path -LiteralPath $wasmExec -PathType Leaf)) {
            $wasmExec = Join-Path $goRoot 'misc\wasm\wasm_exec.js'
        }
        Copy-Item -LiteralPath $wasmExec -Destination (Join-Path $stage 'wasm_exec.cjs') -Force
    }
} finally {
    Pop-Location
}

$shortcutPath = ''
$iconLocation = ''
$iconHashFull = ''
if (-not $SkipShortcut) {
    $desktop = [Environment]::GetFolderPath('Desktop')
    $shortcutPath = Join-Path $desktop $ShortcutName
    $vbs = Join-Path $root 'scripts\launch-desktop.vbs'
    $srcIco = Join-Path $root 'resources\VibeDeck.ico'
    $localIconDir = Join-Path $env:LOCALAPPDATA 'VibeDeck'
    New-Item -ItemType Directory -Force -Path $localIconDir | Out-Null
    $localIco = Join-Path $localIconDir 'VibeDeck.ico'
    $shortcutIco = $localIco
    if (Test-Path -LiteralPath $srcIco -PathType Leaf) {
        $iconHashFull = (Get-FileHash -LiteralPath $srcIco -Algorithm SHA256).Hash
        $iconTag = $iconHashFull.Substring(0, 8).ToLowerInvariant()
        $versionedIco = Join-Path $localIconDir "VibeDeck-$iconTag.ico"

        Copy-Item -LiteralPath $srcIco -Destination $localIco -Force
        Copy-Item -LiteralPath $srcIco -Destination $versionedIco -Force

        # Clean up stale content-hashed icon files so %LOCALAPPDATA%\VibeDeck stays tidy.
        Get-ChildItem -LiteralPath $localIconDir -Filter 'VibeDeck-*.ico' -File -ErrorAction SilentlyContinue |
            Where-Object { $_.FullName -ne $versionedIco } |
            Remove-Item -Force -ErrorAction SilentlyContinue

        # Use the content-hashed path for the shortcut so Windows Explorer's icon cache
        # (keyed by IconLocation path + index) always renders the updated icon immediately.
        $shortcutIco = $versionedIco
    }
    $wscript = Join-Path $env:SystemRoot 'System32\wscript.exe'

    $shell = New-Object -ComObject WScript.Shell
    $sc = $shell.CreateShortcut($shortcutPath)
    $sc.TargetPath = $wscript
    $sc.Arguments = '"' + $vbs + '"'
    $sc.WorkingDirectory = $root
    $sc.Description = 'VibeDeck - MyGO!!!!! Personal GitHub Workbench'
    if (Test-Path -LiteralPath $shortcutIco -PathType Leaf) {
        $iconLocation = "$shortcutIco,0"
        $sc.IconLocation = $iconLocation
    }
    $sc.Save()

    # Stamp the matching AppUserModelID ("VibeDeck.Desktop.App") into the .lnk
    # so Windows 11 pairs the Desktop shortcut, Start/Taskbar pin, and running
    # VibeDeck window under one unified VibeDeck identity (never PowerShell).
    if (-not ('VibeDeckShellNotify' -as [type])) {
        Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;

[StructLayout(LayoutKind.Sequential, Pack = 4)]
public struct VD_PROPERTYKEY {
    public Guid fmtid;
    public uint pid;
}

[StructLayout(LayoutKind.Sequential)]
public struct VD_PROPVARIANT {
    public ushort vt;
    public ushort r1;
    public ushort r2;
    public ushort r3;
    public IntPtr ptr;
    public IntPtr pad;
}

[ComImport, Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
public interface IVDPropertyStore {
    [PreserveSig] int GetCount(out uint cProps);
    [PreserveSig] int GetAt(uint iProp, out VD_PROPERTYKEY pkey);
    [PreserveSig] int GetValue(ref VD_PROPERTYKEY key, out VD_PROPVARIANT pv);
    [PreserveSig] int SetValue(ref VD_PROPERTYKEY key, ref VD_PROPVARIANT pv);
    [PreserveSig] int Commit();
}

[ComImport, Guid("0000010b-0000-0000-C000-000000000046"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
public interface IVDPersistFile {
    [PreserveSig] int GetClassID(out Guid pClassID);
    [PreserveSig] int IsDirty();
    [PreserveSig] int Load([MarshalAs(UnmanagedType.LPWStr)] string pszFileName, uint dwMode);
    [PreserveSig] int Save([MarshalAs(UnmanagedType.LPWStr)] string pszFileName, [MarshalAs(UnmanagedType.Bool)] bool fRemember);
    [PreserveSig] int SaveCompleted([MarshalAs(UnmanagedType.LPWStr)] string pszFileName);
    [PreserveSig] int GetCurFile([MarshalAs(UnmanagedType.LPWStr)] out string ppszFileName);
}

[ComImport, Guid("00021401-0000-0000-C000-000000000046")]
public class VDShellLink {}

public static class VibeDeckShellNotify {
    [DllImport("shell32.dll", CharSet = CharSet.Unicode)]
    public static extern void SHChangeNotify(int wEventId, uint uFlags, string dwItem1, IntPtr dwItem2);

    [DllImport("shell32.dll")]
    public static extern void SHChangeNotify(int wEventId, uint uFlags, IntPtr dwItem1, IntPtr dwItem2);

    [DllImport("ole32.dll")]
    private static extern int PropVariantClear(ref VD_PROPVARIANT pvar);

    public static void SetShortcutAppId(string lnkPath, string appId) {
        object linkObj = new VDShellLink();
        try {
            IVDPersistFile persist = (IVDPersistFile)linkObj;
            persist.Load(lnkPath, 2); // STGM_READWRITE
            IVDPropertyStore store = (IVDPropertyStore)linkObj;
            VD_PROPERTYKEY key = new VD_PROPERTYKEY {
                fmtid = new Guid("9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3"),
                pid = 5
            };
            VD_PROPVARIANT pv = new VD_PROPVARIANT {
                vt = 31, // VT_LPWSTR
                ptr = Marshal.StringToCoTaskMemUni(appId)
            };
            try {
                store.SetValue(ref key, ref pv);
                store.Commit();
                persist.Save(lnkPath, true);
            } finally {
                PropVariantClear(ref pv);
            }
        } finally {
            Marshal.ReleaseComObject(linkObj);
        }
    }
}
'@
    }
    try {
        [VibeDeckShellNotify]::SetShortcutAppId($shortcutPath, 'VibeDeck.Desktop.App')
    } catch {
        Write-Warning ("Could not stamp shortcut AppUserModelID: " + $_.Exception.Message)
    }
    (Get-Item -LiteralPath $shortcutPath).LastWriteTime = Get-Date

    # Notify Windows Explorer to refresh this specific shortcut and the shell icon cache immediately.
    # SHCNE_UPDATEITEM (0x00002000) + SHCNF_PATHW (0x0005) | SHCNF_FLUSH (0x1000)
    [VibeDeckShellNotify]::SHChangeNotify(0x00002000, 0x1005, $shortcutPath, [IntPtr]::Zero)
    # SHCNE_ASSOCCHANGED (0x08000000) + SHCNF_IDLIST (0x0000) | SHCNF_FLUSH (0x1000)
    [VibeDeckShellNotify]::SHChangeNotify(0x08000000, 0x1000, [IntPtr]::Zero, [IntPtr]::Zero)

    $ie4uinit = Join-Path $env:SystemRoot 'System32\ie4uinit.exe'
    if (Test-Path -LiteralPath $ie4uinit -PathType Leaf) {
        Start-Process -FilePath $ie4uinit -ArgumentList '-show' -WindowStyle Hidden -Wait -ErrorAction SilentlyContinue
    }
}

$wasmPath = Join-Path $stage 'backend.wasm'
[pscustomobject]@{
    WasmBackend  = $wasmPath
    WasmSHA256   = if (Test-Path -LiteralPath $wasmPath -PathType Leaf) { (Get-FileHash -LiteralPath $wasmPath -Algorithm SHA256).Hash } else { '' }
    Shortcut     = $shortcutPath
    IconLocation = $iconLocation
    IconSHA256   = $iconHashFull
    Launcher     = Join-Path $root 'scripts\launch-desktop.vbs'
    HostScript   = Join-Path $root 'scripts\desktop-host.mjs'
}
