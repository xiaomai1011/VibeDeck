# Windows MyGo quit acceptance using the offline `-tags=e2e -debug` build.
# -Baseline runs the same dirty-close assertion against the preserved Stage A EXE (expected to fail).
[CmdletBinding()]
param([switch]$Baseline, [switch]$AllowTraySimulation)

$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT' -or $PSVersionTable.PSVersion -lt [version]'5.1' -or ![Environment]::UserInteractive) {
    throw 'Run this smoke on an interactive Windows desktop with PowerShell 5.1 or later and WebView2.'
}
$repo = Split-Path -Parent $PSScriptRoot
$build = Join-Path $repo 'build/r2-smoke'
$exe = if ($Baseline) { Join-Path $repo 'build/stage-a-smoke/windows-amd64/VibeDeck.exe' } else { Join-Path $build 'windows-amd64/VibeDeck.exe' }
if (!(Test-Path -LiteralPath $exe -PathType Leaf)) {
    if ($Baseline) { throw 'The preserved Stage A e2e executable is missing.' }
    throw 'Build with GOFLAGS=-tags=e2e and: go tool mygo build -debug -platform windows/amd64 -skip-installer -o build/r2-smoke'
}
$runID = [Guid]::NewGuid().ToString('N')
$run = Join-Path $build "runs/$runID"
# MyGo uses an AF_UNIX path of fewer than 100 UTF-8 bytes. Keep each run's runtime separate.
$runtimeName = 'r2q-' + $runID.Substring(0, 8)
$runtime = Join-Path (Join-Path $repo 'build') $runtimeName
if ([Text.Encoding]::UTF8.GetByteCount($runtime) + 27 -ge 100) {
    $runtime = Join-Path ([IO.Path]::GetTempPath()) $runtimeName
}
if ([Text.Encoding]::UTF8.GetByteCount($runtime) + 27 -ge 100) { throw 'No short runtime directory for the MyGo singleton socket.' }
$null = New-Item -ItemType Directory -Path $run, $runtime
$utf8 = [Text.UTF8Encoding]::new($false)
$children = [Collections.Generic.List[Diagnostics.Process]]::new()

function Assert-Smoke([bool]$Pass, [string]$Message) {
    if (!$Pass) { throw $Message }
}

function File-Hash([string]$Path) { (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash }

function Read-SharedText([string]$Path) {
    $share = [IO.FileShare]::ReadWrite -bor [IO.FileShare]::Delete
    $stream = [IO.File]::Open($Path, [IO.FileMode]::Open, [IO.FileAccess]::Read, $share)
    try { $reader = [IO.StreamReader]::new($stream, $utf8); return $reader.ReadToEnd() }
    finally { if ($reader) { $reader.Dispose() }; $stream.Dispose() }
}

function New-Fixture([string]$Name, [switch]$Tray) {
    $workspace = Join-Path $run $Name
    $null = New-Item -ItemType Directory -Path $workspace
    $fixture = @{
        version = 2; accountID = 81; user = @{ login = 'vibedeck-af5' }
        settings = @{ username = 'vibedeck-af5'; includeForks = $true; syncOnStart = $false; closeToTray = $Tray.IsPresent }
        projects = @(@{
            id = 29; github = @{ name = 'draft'; fullName = 'vibedeck-af5/draft' }
            content = @{ readme = '# Synthetic quit fixture' }; sync = @{}
            manual = @{ stage = 'building'; tags = @('fixture'); notes = 'Initial fixture note'; nextStep = 'Initial fixture next step'; pinned = $false }
        })
    }
    [IO.File]::WriteAllText((Join-Path $workspace 'vibedeck.json'), ($fixture | ConvertTo-Json -Depth 12), $utf8)
    $workspace
}

function Start-SmokeApp([string]$Workspace, [switch]$SimulateTray) {
    $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
    $listener.Start()
    try { $port = $listener.LocalEndpoint.Port } finally { $listener.Stop() }
    $temp = Join-Path $Workspace 'temp'
    $null = New-Item -ItemType Directory -Path $temp -Force
    $info = [Diagnostics.ProcessStartInfo]::new($exe)
    $info.UseShellExecute = $false
    $info.WorkingDirectory = $Workspace
    # The explicit flag wins even if a workspace locator is beside the binary.
    $info.Arguments = '--data-dir "{0}"' -f $Workspace
    $settings = @{
        VIBEDECK_DATA_DIR = $Workspace
        WEBVIEW2_USER_DATA_FOLDER = (Join-Path $Workspace 'webview2')
        WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS = $null
        MYGO_AUTOMATION = "tcp:127.0.0.1:$port"
        VIBEDECK_E2E_TRAY = $(if ($SimulateTray) { 'simulate' })
        XDG_RUNTIME_DIR = $runtime
        TEMP = $temp; TMP = $temp
    }
    $previous = @{}
    try {
        foreach ($name in $settings.Keys) {
            $previous[$name] = [Environment]::GetEnvironmentVariable($name)
            [Environment]::SetEnvironmentVariable($name, $settings[$name])
        }
        $process = [Diagnostics.Process]::Start($info)
    } finally {
        foreach ($name in $previous.Keys) { [Environment]::SetEnvironmentVariable($name, $previous[$name]) }
    }
    $children.Add($process)
    [pscustomobject]@{
        Process = $process; Port = $port; Page = $null; Window = [IntPtr]::Zero
        State = (Join-Path $Workspace 'vibedeck.json'); Log = (Join-Path $temp 'vibedeck-a-smoke.log')
    }
}

function Wait-Condition($App, [scriptblock]$Condition, [string]$Message, [int]$Seconds = 15) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    while ($timer.Elapsed.TotalSeconds -lt $Seconds) {
        if ($App.Process.HasExited) { throw "$Message (process exited $($App.Process.ExitCode))" }
        $result = & $Condition
        if ($result) { return $result }
        Start-Sleep -Milliseconds 80
    }
    throw $Message
}

function Request-Automation($App, [string]$Method, $Parameters) {
    $client = [Net.Sockets.TcpClient]::new()
    try {
        $client.Connect([Net.IPAddress]::Loopback, $App.Port)
        $stream = $client.GetStream()
        $stream.ReadTimeout = 2500; $stream.WriteTimeout = 2500
        $reader = [IO.StreamReader]::new($stream, $utf8)
        $writer = [IO.StreamWriter]::new($stream, $utf8)
        $writer.AutoFlush = $true
        $writer.WriteLine((@{ id = 1; method = $Method; params = $Parameters } | ConvertTo-Json -Compress -Depth 6))
        $line = $reader.ReadLine()
        if (!$line) { throw "MyGo automation $Method closed without a response." }
        $reply = $line | ConvertFrom-Json
        if ($reply.error) { throw "MyGo automation $Method failed ($($reply.error.code)): $($reply.error.message)" }
        $reply.result
    } finally { $client.Dispose() }
}

function Invoke-Renderer($App, [string]$Expression) {
    (Request-Automation $App 'eval' @{ window = $App.Page; script = $Expression }).value
}

function Wait-Renderer($App, [string]$Predicate, [string]$Message) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    $lastError = ''
    while ($timer.Elapsed.TotalSeconds -lt 15) {
        if ($App.Process.HasExited) { throw "$Message (process exited $($App.Process.ExitCode))" }
        try {
            if ((Invoke-Renderer $App $Predicate) -eq $true) { return }
        } catch { $lastError = $_.Exception.Message }
        Start-Sleep -Milliseconds 80
    }
    throw "$Message $lastError"
}

# Only send messages to an owned process/window. No global mouse/keyboard input.
if (!('VibeDeckQuitSmokeNative' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
using System.Text;

public static class VibeDeckQuitSmokeNative {
    [DllImport("user32.dll", CharSet=CharSet.Unicode)]
    private static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string cls, string title);
    [DllImport("user32.dll")]
    private static extern uint GetWindowThreadProcessId(IntPtr window, out int owner);
    [DllImport("user32.dll")]
    public static extern bool IsWindowVisible(IntPtr window);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)]
    private static extern bool PostMessage(IntPtr window, uint message, UIntPtr wParam, IntPtr lParam);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)]
    private static extern IntPtr SendMessageTimeout(IntPtr window, uint message, UIntPtr wParam,
        IntPtr lParam, uint flags, uint timeout, out IntPtr result);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)]
    private static extern int GetMenuString(IntPtr menu, uint item, StringBuilder label, int size, uint flags);
    [DllImport("user32.dll")]
    private static extern uint GetMenuState(IntPtr menu, uint item, uint flags);

    private static bool Owns(int process, IntPtr window) {
        int owner;
        return window != IntPtr.Zero && GetWindowThreadProcessId(window, out owner) != 0 && owner == process;
    }

    public static IntPtr FindOwned(int process, string cls) {
        IntPtr window = IntPtr.Zero;
        while ((window = FindWindowEx(IntPtr.Zero, window, cls, null)) != IntPtr.Zero) {
            if (Owns(process, window) && IsWindowVisible(window)) return window;
        }
        return IntPtr.Zero;
    }

    public static bool SystemClose(int process, IntPtr window) {
        // WM_SYSCOMMAND / SC_CLOSE, the native close command used by Alt+F4.
        return Owns(process, window) && IsWindowVisible(window)
            && PostMessage(window, 0x0112, (UIntPtr)0xf060, new IntPtr(-1));
    }

    public static bool NotifyTray(int process, IntPtr window, uint modernEvent, uint legacyEvent) {
        // Exercise the actual callback, sending both valid notification layouts.
        return Owns(process, window)
            && PostMessage(window, 0x80d0, UIntPtr.Zero, new IntPtr((1 << 16) | modernEvent))
            && PostMessage(window, 0x80d0, (UIntPtr)1, new IntPtr(legacyEvent));
    }

    public static bool ChooseTrayExit(int process) {
        IntPtr popup = FindOwned(process, "#32768");
        if (popup == IntPtr.Zero) return false;
        IntPtr menu;
        if (SendMessageTimeout(popup, 0x01e1, UIntPtr.Zero, IntPtr.Zero, 2, 200, out menu) == IntPtr.Zero || menu == IntPtr.Zero) return false;
        const uint byPosition = 0x0400, highlighted = 0x0080;
        var label = new StringBuilder(64);
        if (GetMenuString(menu, 2, label, label.Capacity, byPosition) == 0 || label.ToString() != "\u9000\u51fa VibeDeck") return false;
        if (!Owns(process, popup)) return false;
        if ((GetMenuState(menu, 2, byPosition) & highlighted) == 0) {
            if ((GetMenuState(menu, 0, byPosition) & highlighted) == 0 && !PostMessage(popup, 0x0100, (UIntPtr)0x28, IntPtr.Zero)) return false;
            if (!PostMessage(popup, 0x0100, (UIntPtr)0x28, IntPtr.Zero)) return false;
        }
        return PostMessage(popup, 0x0100, (UIntPtr)0x0d, IntPtr.Zero);
    }
}
'@
}

function Open-Editor([string]$Workspace, [switch]$SimulateTray) {
    $app = Start-SmokeApp $Workspace -SimulateTray:$SimulateTray
    $null = Wait-Condition $app {
        $socket = Get-NetTCPConnection -LocalAddress '127.0.0.1' -LocalPort $app.Port -State Listen -ErrorAction SilentlyContinue
        if ($socket) {
            Assert-Smoke ($socket.OwningProcess -eq $app.Process.Id) 'MyGo loopback socket belongs to another process.'
            $true
        }
    } 'The e2e EXE did not open its MyGo loopback socket.'
    $app.Page = Wait-Condition $app {
        $windows = @((Request-Automation $app 'windows' @{}).windows | Where-Object { $_.visible -and $_.kind -eq 'page' -and $_.title -like '*VibeDeck*' })
        if ($windows.Count -eq 1) { $windows[0].id }
    } 'MyGo did not report exactly one visible VibeDeck page.'
    $app.Window = Wait-Condition $app {
        $window = [VibeDeckQuitSmokeNative]::FindOwned($app.Process.Id, 'MyGoWindow')
        if ($window -ne [IntPtr]::Zero) { $window }
    } 'The process did not open its own native VibeDeck window.'
    Wait-Renderer $app 'Boolean(document.querySelector(".page h1")) && !document.querySelector(".error-page, .skeleton")' 'The isolated workspace did not load.'
    $null = Invoke-Renderer $app 'location.hash = "#/project/29"'
    Wait-Renderer $app 'location.hash === "#/project/29" && Boolean(document.querySelector("#meta-form button[type=submit]:not(:disabled)"))' 'Synthetic project editor did not open writable.'
    $app
}

function Close-MainWindow($App) {
    $App.Process.Refresh()
    Assert-Smoke ($App.Process.MainWindowHandle -eq $App.Window -and [VibeDeckQuitSmokeNative]::FindOwned($App.Process.Id, 'MyGoWindow') -eq $App.Window) 'CloseMainWindow would not target the visible owned MyGo window.'
    Assert-Smoke ($App.Process.CloseMainWindow()) 'Process.CloseMainWindow did not post a close.'
}

function Assert-Exit($App, [string]$Message) {
    Assert-Smoke ($App.Process.WaitForExit(8000) -and $App.Process.ExitCode -eq 0) $Message
}

$dialogOpen = 'document.querySelectorAll("#project-draft-dialog[open]").length === 1'
$draftVisible = 'location.hash === "#/project/29" && document.querySelector("#meta-form [name=notes]")?.value === "Unsaved R2 note" && document.querySelector("#meta-form [name=nextStep]")?.value === "Unsaved R2 next step"'
$editDraft = @'
(() => {
    const form = document.querySelector("#meta-form");
    for (const [name, value] of [["notes", "Unsaved R2 note"], ["nextStep", "Unsaved R2 next step"]]) {
        const field = form.elements.namedItem(name);
        field.value = value;
        field.dispatchEvent(new Event("input", { bubbles: true }));
    }
})()
'@

function Set-Draft($App) {
    $null = Invoke-Renderer $App $editDraft
    Assert-Smoke ((Invoke-Renderer $App $draftVisible) -eq $true) 'Both unsettled draft fields must exist before the native action.'
}

function Choose-Draft($App, [ValidateSet('stay', 'discard', 'save')][string]$Choice) {
    $selector = "#project-draft-dialog[open] button[data-leave=$Choice]:not(:disabled)"
    Assert-Smoke ((Invoke-Renderer $App "(() => { const button = document.querySelector('$selector'); if (!button) return false; button.click(); return true; })()") -eq $true) "The prompt did not allow $Choice."
}

function Wait-QuitDialog($App) {
    Wait-Renderer $App $dialogOpen 'Native close did not guard a dirty project draft.'
    Assert-Smoke ([VibeDeckQuitSmokeNative]::FindOwned($App.Process.Id, 'MyGoWindow') -eq $App.Window) 'The native exit prompt must be on the original visible window.'
    Assert-Smoke ((Invoke-Renderer $App $draftVisible) -eq $true) 'Opening the exit dialog changed the route or draft.'
}

function Wait-Editing($App, [string]$Message, [string]$Extra = 'true') {
    Wait-Renderer $App "!document.querySelector('#project-draft-dialog') && ($draftVisible) && ($Extra)" $Message
    Assert-Smoke ([VibeDeckQuitSmokeNative]::FindOwned($App.Process.Id, 'MyGoWindow') -eq $App.Window) 'Cancel or failed save did not leave the original window visible.'
}

function Hide-TowardTray($App) {
    Close-MainWindow $App
    Wait-Condition $App {
        if (![VibeDeckQuitSmokeNative]::IsWindowVisible($App.Window)) { return 'hidden' }
        if ((Invoke-Renderer $App 'Boolean(document.querySelector(".toast-error"))') -eq $true -and (Test-Path -LiteralPath $App.Log)) {
            if ((Read-SharedText $App.Log).Contains([regex]::Unescape('Windows \u62d2\u7edd\u6ce8\u518c\u56fe\u6807'))) { return 'refused' }
        }
    } 'Close-to-tray neither hid the running window nor reported a Windows registration refusal.' 8
}

function Choose-TrayExit($App) {
    Assert-Smoke ([VibeDeckQuitSmokeNative]::NotifyTray($App.Process.Id, $App.Window, 0x007b, 0x0205)) 'Could not send the tray context-menu callback to the owned window.'
    $null = Wait-Condition $App { [VibeDeckQuitSmokeNative]::ChooseTrayExit($App.Process.Id) } 'Could not choose the labeled Exit item in the owned native tray menu.' 5
    Wait-QuitDialog $App
}

try {
    Write-Host "Testing $exe (SHA-256 $(File-Hash $exe))"
    $clean = Open-Editor (New-Fixture 'clean')
    $cleanHash = File-Hash $clean.State
    Close-MainWindow $clean
    Assert-Exit $clean 'A normal close on a clean project should exit with code 0.'
    Assert-Smoke ((File-Hash $clean.State) -eq $cleanHash) 'Clean close changed the fixture.'
    'PASS clean native CloseMainWindow exits without a write'

    $editor = Open-Editor (New-Fixture 'choices')
    $initialHash = File-Hash $editor.State
    Set-Draft $editor
    # Control: prove the running build recognizes these inputs as dirty before native close.
    $null = Invoke-Renderer $editor 'location.hash = "#/settings"'
    Wait-Renderer $editor $dialogOpen 'Route control did not recognize the draft before the native close.'
    $routeCopy = Invoke-Renderer $editor 'document.querySelector("#project-draft-dialog [data-leave=save]").textContent.trim()'
    Choose-Draft $editor 'stay'
    Wait-Editing $editor 'Route control did not return to the recognized draft.'
    Assert-Smoke ((File-Hash $editor.State) -eq $initialHash) 'Editing or staying on-route changed JSON.'
    'PASS dirty note and next step recognized by the route guard before native close'

    Close-MainWindow $editor
    try { Wait-QuitDialog $editor } catch {
        if ($editor.Process.HasExited) {
            $afterClose = File-Hash $editor.State
            throw "Native dirty CloseMainWindow exited $($editor.Process.ExitCode) instead of prompting; workspace SHA-256 unchanged: $($afterClose -eq $initialHash) ($afterClose). Both draft inputs were present and previously triggered the route guard."
        }
        throw
    }
    $exitCopy = Invoke-Renderer $editor 'document.querySelector("#project-draft-dialog [data-leave=save]").textContent.trim()'
    Assert-Smoke ($exitCopy -ne $routeCopy -and $exitCopy -match '\u9000\u51fa') 'The native dialog did not use exit-specific Save copy.'
    $null = Invoke-Renderer $editor @'
(() => {
    const dialog = document.querySelector("#project-draft-dialog[open]");
    window.r2OriginalQuitDialog = dialog;
    window.r2ExtraQuitDialogs = 0;
    window.r2QuitObserver = new MutationObserver((events) => {
        for (const event of events) for (const node of event.addedNodes) {
            if (node.id === dialog.id) setTimeout(() => {
                if (node.isConnected && node.open) window.r2ExtraQuitDialogs++;
            }, 0);
        }
    });
    window.r2QuitObserver.observe(document.body, { childList: true, subtree: true });
})()
'@
    Close-MainWindow $editor
    for ($i = 0; $i -lt 3; $i++) {
        Assert-Smoke ([VibeDeckQuitSmokeNative]::SystemClose($editor.Process.Id, $editor.Window)) 'Could not post WM_SYSCOMMAND/SC_CLOSE to the owned window.'
    }
    Assert-Smoke ((Invoke-Renderer $editor "($dialogOpen) && document.querySelector('#project-draft-dialog[open]') === window.r2OriginalQuitDialog && window.r2ExtraQuitDialogs === 0") -eq $true) 'Repeated native close requests stacked or replaced the pending dialog.'
    Choose-Draft $editor 'stay'
    Wait-Editing $editor 'Cancel did not keep both inputs and the same project.'
    $quitDebug = Invoke-Renderer $editor 'JSON.stringify({extra: window.r2ExtraQuitDialogs})'
    Assert-Smoke ((Invoke-Renderer $editor '(() => { window.r2QuitObserver.disconnect(); return window.r2ExtraQuitDialogs === 0; })()') -eq $true) "A repeated native close appeared after cancel. $quitDebug"
    Assert-Smoke ((File-Hash $editor.State) -eq $initialHash) 'Cancel changed workspace JSON.'
    'PASS dirty CloseMainWindow and repeated WM_SYSCOMMAND/SC_CLOSE (Alt+F4 path) coalesced; Cancel preserved both draft values and disk'

    Assert-Smoke ([VibeDeckQuitSmokeNative]::SystemClose($editor.Process.Id, $editor.Window)) 'Could not request a fresh SC_CLOSE after cancel.'
    Wait-QuitDialog $editor
    Choose-Draft $editor 'discard'
    Assert-Exit $editor 'Discard and exit did not exit normally.'
    Assert-Smoke ((File-Hash $editor.State) -eq $initialHash) 'Discard and exit wrote the dirty project.'
    'PASS Discard and exit preserves exact workspace bytes'

    $workspace = New-Fixture 'save-failure-and-retry'
    $editor = Open-Editor $workspace
    $beforeFailure = File-Hash $editor.State
    Set-Draft $editor
    Close-MainWindow $editor
    Wait-QuitDialog $editor
    # Hold the existing JSON open without FILE_SHARE_DELETE, so atomic replacement fails on Windows.
    $held = [IO.File]::Open($editor.State, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
    try {
        Choose-Draft $editor 'save'
        Wait-Editing $editor 'Save refused by Windows should report an error and keep the original project open.' 'Boolean(document.querySelector(".toast-error")) && Boolean(document.querySelector("#meta-form button[type=submit]:not(:disabled)"))'
        Assert-Smoke ((File-Hash $editor.State) -eq $beforeFailure) 'Failed Save and exit modified the old JSON.'
    } finally { $held.Dispose() }
    'PASS Save and exit failure keeps window, draft and exact JSON intact'
    Close-MainWindow $editor
    Wait-QuitDialog $editor
    Choose-Draft $editor 'save'
    Assert-Exit $editor 'Save and exit retry did not exit normally.'
    $saved = ([IO.File]::ReadAllText($editor.State) | ConvertFrom-Json).projects[0].manual
    Assert-Smoke ($saved.notes -eq 'Unsaved R2 note' -and $saved.nextStep -eq 'Unsaved R2 next step') 'Save and exit did not persist both fields.'
    $editor = Open-Editor $workspace
    Assert-Smoke ((Invoke-Renderer $editor $draftVisible) -eq $true) 'Saved fields did not reopen from disk.'
    Close-MainWindow $editor
    Assert-Exit $editor 'Reopened saved project did not close normally.'
    'PASS explicit retry saves both draft fields before exiting; values reopen from disk'

    $editor = Open-Editor (New-Fixture 'stale-intent')
    Set-Draft $editor
    Close-MainWindow $editor
    Wait-QuitDialog $editor
    # A synthetic peer writes through the real setter while the prompt is open.
    $null = Invoke-Renderer $editor @'
(() => {
    window.r2PeerSave = "pending";
    globalThis.mygo.call("Service.GetProject", 29).then(({project: p}) =>
        globalThis.mygo.call("Service.SaveProjectMeta", {
            id: p.id, stage: p.stage, tags: ["peer"], pinned: p.pinned,
            notes: "Peer note", nextStep: "Peer next step", ifUnchanged: p.manualRevision
        })
    ).then(() => { window.r2PeerSave = "saved"; }, () => { window.r2PeerSave = "failed"; });
})()
'@
    Wait-Renderer $editor 'window.r2PeerSave === "saved"' 'The synthetic peer did not save while quit was pending.'
    $peerHash = File-Hash $editor.State
    $saved = ([IO.File]::ReadAllText($editor.State) | ConvertFrom-Json).projects[0].manual
    Assert-Smoke ($saved.notes -eq 'Peer note' -and $saved.nextStep -eq 'Peer next step') 'The synthetic peer change did not reach disk.'
    Choose-Draft $editor 'save'
    Wait-Editing $editor 'Stale Save and exit did not return to the conflict with the draft intact.' 'Boolean(document.querySelector("[data-action=resolve-project-keep]")) && document.querySelector("#meta-form button[type=submit]")?.disabled === true'
    Assert-Smoke ((File-Hash $editor.State) -eq $peerHash) 'Stale Save and exit overwrote the peer JSON.'
    Close-MainWindow $editor
    Wait-QuitDialog $editor
    Assert-Smoke ((Invoke-Renderer $editor 'document.querySelector("#project-draft-dialog[open] [data-leave=save]")?.disabled === true') -eq $true) 'Save and exit was available on a known conflict.'
    Choose-Draft $editor 'stay'
    Wait-Editing $editor 'Staying on the conflicted project lost the draft.'
    $null = Invoke-Renderer $editor 'document.querySelector("[data-action=resolve-project-keep]").click()'
    Wait-Editing $editor 'Keeping edits did not rebase onto the peer revision.' 'document.querySelector("#meta-form [name=tags]")?.value === "peer" && Boolean(document.querySelector("#meta-form button[type=submit]:not(:disabled)"))'
    Assert-Smoke ((File-Hash $editor.State) -eq $peerHash) 'Conflict resolution wrote before explicit Save.'
    Close-MainWindow $editor
    Wait-QuitDialog $editor
    Choose-Draft $editor 'save'
    Assert-Exit $editor 'Rebased Save and exit did not exit normally.'
    $saved = ([IO.File]::ReadAllText($editor.State) | ConvertFrom-Json).projects[0].manual
    Assert-Smoke ($saved.notes -eq 'Unsaved R2 note' -and $saved.nextStep -eq 'Unsaved R2 next step' -and $saved.tags[0] -eq 'peer') 'Rebased save lost the local fields or the peer tag.'
    'PASS stale quit intent preserved draft and peer JSON; only explicit rebase and fresh Save committed'

    $trayWorkspace = New-Fixture 'tray' -Tray
    $tray = Open-Editor $trayWorkspace
    $trayHash = File-Hash $tray.State
    Set-Draft $tray
    $trayMode = Hide-TowardTray $tray
    if ($trayMode -eq 'refused') {
        Wait-Editing $tray 'Windows tray registration refusal lost the draft or opened a quit dialog.'
        Assert-Smoke ((File-Hash $tray.State) -eq $trayHash) 'Tray refusal modified the workspace.'
        Close-MainWindow $tray
        Wait-QuitDialog $tray
        Choose-Draft $tray 'discard'
        Assert-Exit $tray 'After tray registration failed, explicit Discard did not exit.'
        Assert-Smoke ((File-Hash $tray.State) -eq $trayHash) 'Discard after tray refusal changed the workspace.'
        'PASS Windows refused tray registration; the subsequent close was still guarded'
        Assert-Smoke $AllowTraySimulation.IsPresent 'Windows refused Explorer notification registration. Use -AllowTraySimulation to test the native callback/menu without Explorer registration.'
        $tray = Open-Editor (New-Fixture 'tray-simulation' -Tray) -SimulateTray
        $trayHash = File-Hash $tray.State
        Set-Draft $tray
        Assert-Smoke ((Hide-TowardTray $tray) -eq 'hidden') 'Emulating shell registration did not hide the native window.'
    }
    Assert-Smoke ((Invoke-Renderer $tray "!document.querySelector('#project-draft-dialog') && ($draftVisible)") -eq $true) 'Hide-to-tray opened a quit prompt or lost the draft.'
    Assert-Smoke ([VibeDeckQuitSmokeNative]::NotifyTray($tray.Process.Id, $tray.Window, 0x0400, 0x0202)) 'Could not send a tray restore notification to the owned window.'
    $null = Wait-Condition $tray { [VibeDeckQuitSmokeNative]::IsWindowVisible($tray.Window) } 'Tray activation did not restore the same window.' 8
    Wait-Editing $tray 'Tray activation did not resume the same route and both dirty fields.'
    Assert-Smoke ((Hide-TowardTray $tray) -eq 'hidden') 'The restored draft window did not hide again.'
    Choose-TrayExit $tray
    Choose-Draft $tray 'stay'
    Wait-Editing $tray 'Canceling formal tray exit did not leave the original draft window visible.'
    Assert-Smoke ((File-Hash $tray.State) -eq $trayHash) 'Tray hide/resume or cancel wrote the draft.'
    Assert-Smoke ((Hide-TowardTray $tray) -eq 'hidden') 'The window would not hide after canceling formal tray exit.'
    Choose-TrayExit $tray
    Choose-Draft $tray 'discard'
    Assert-Exit $tray 'Formal tray Discard and exit did not exit normally.'
    Assert-Smoke ((File-Hash $tray.State) -eq $trayHash) 'Formal tray Discard wrote the draft.'
    if ($trayMode -eq 'refused') {
        'PASS native tray callback/menu, hide/resume, Cancel and Discard with simulated registration only (not Explorer icon visibility)'
    } else {
        'PASS real Windows tray registration, native callback/menu, hide/resume, Cancel and Discard (icon visibility not asserted)'
    }
} finally {
    foreach ($child in $children) {
        try {
            if (!$child.HasExited) {
                $child.Kill()
                if (!$child.WaitForExit(5000)) { Write-Warning "Smoke process $($child.Id) did not stop." }
            }
        } catch { Write-Warning "Smoke cleanup: $($_.Exception.Message)" }
        finally { $child.Dispose() }
    }
    Write-Host "Synthetic fixtures and startup logs: $run"
}
