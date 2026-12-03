# Windows desktop acceptance using the offline `-tags=e2e -debug` build.
[CmdletBinding()]
param([switch]$AllowTraySimulation)

$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT' -or $PSVersionTable.PSVersion -lt [version]'5.1') {
    throw 'This smoke test requires Windows, PowerShell 5.1 or later, and WebView2.'
}
$utf8NoBOM = [Text.UTF8Encoding]::new($false)
$repo = Split-Path -Parent $PSScriptRoot
$build = Join-Path $repo 'build/stage-a-smoke'
# MyGo uses a short AF_UNIX socket path for second-instance handoff.
$runtimeDir = Join-Path $repo 'build'
if ([Text.Encoding]::UTF8.GetByteCount($runtimeDir) + 27 -ge 100) {
    $runtimeDir = [IO.Path]::GetTempPath()
}
$exe = Join-Path $build 'windows-amd64/VibeDeck.exe'
if (!(Test-Path -LiteralPath $exe -PathType Leaf)) {
    throw 'Build the offline Stage A smoke application as documented in README.md.'
}
$run = Join-Path $build ('runs/' + [Guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $run
$children = [Collections.Generic.List[Diagnostics.Process]]::new()

function Assert-Smoke([bool]$Pass, [string]$Message) {
    if (!$Pass) { throw $Message }
}

function New-Workspace([string]$Name) {
    $path = Join-Path $run $Name
    $null = New-Item -ItemType Directory -Path $path
    $path
}

function Start-SmokeApp([string]$Workspace, [string[]]$AppArgs = @(), [switch]$SimulateTray) {
    $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
    $listener.Start()
    try { $port = $listener.LocalEndpoint.Port }
    finally { $listener.Stop() }
    $temp = Join-Path $Workspace 'temp'
    $null = New-Item -ItemType Directory -Path $temp -Force
    $settings = @{
        VIBEDECK_DATA_DIR = $Workspace
        WEBVIEW2_USER_DATA_FOLDER = (Join-Path $Workspace 'webview2')
        MYGO_AUTOMATION = "tcp:127.0.0.1:$port"
        VIBEDECK_E2E_TRAY = $(if ($SimulateTray) { 'simulate' })
        XDG_RUNTIME_DIR = $runtimeDir
        TMP = $temp
        TEMP = $temp
    }
    $previous = @{}
    foreach ($name in $settings.Keys) {
        $previous[$name] = [Environment]::GetEnvironmentVariable($name)
        [Environment]::SetEnvironmentVariable($name, $settings[$name])
    }
    try {
        $info = [Diagnostics.ProcessStartInfo]::new($exe)
        $info.UseShellExecute = $false
        $info.WorkingDirectory = Split-Path -Parent $exe
        # AppArgs is either empty or the two literal, space-free canaries below.
        $info.Arguments = $AppArgs -join ' '
        $process = [Diagnostics.Process]::Start($info)
        $children.Add($process)
        [pscustomobject]@{ Process = $process; Port = $port; Log = (Join-Path $temp 'vibedeck-a-smoke.log') }
    } finally {
        foreach ($name in $settings.Keys) { [Environment]::SetEnvironmentVariable($name, $previous[$name]) }
    }
}

function Stop-SmokeApp([Diagnostics.Process]$Process) {
    if (!$Process.HasExited) {
        $Process.Kill()
        Assert-Smoke ($Process.WaitForExit(5000)) 'A smoke test process did not exit.'
    }
}

function Request-Automation($Connection, [string]$Method, $Params) {
    $message = @{ id = 1; method = $Method; params = $Params } | ConvertTo-Json -Compress -Depth 6
    $Connection.Writer.WriteLine($message)
    $line = $Connection.Reader.ReadLine()
    if (!$line) { throw 'Automation closed without a response.' }
    $reply = $line | ConvertFrom-Json
    if ($reply.error) { throw "Automation $Method failed ($($reply.error.code))." }
    $reply.result
}

function Invoke-Renderer($App, [string]$Expression) {
    $client = [Net.Sockets.TcpClient]::new()
    try {
        $client.Connect([Net.IPAddress]::Loopback, $App.Port)
        $stream = $client.GetStream()
        $stream.ReadTimeout = 2000
        $stream.WriteTimeout = 2000
        $utf8 = [Text.UTF8Encoding]::new($false)
        $connection = @{
            Reader = [IO.StreamReader]::new($stream, $utf8)
            Writer = [IO.StreamWriter]::new($stream, $utf8)
        }
        $connection.Writer.AutoFlush = $true
        $reported = @((Request-Automation $connection 'windows' @{}).windows)
        $windows = @($reported | Where-Object { $_.visible -and $_.kind -eq 'page' -and $_.title -like '*VibeDeck*' })
        if ($windows.Count -ne 1) {
            $summary = ($reported | Select-Object id, title, visible, kind | ConvertTo-Json -Compress)
            throw "Expected one visible VibeDeck window, found $($windows.Count). Windows: $summary"
        }
        (Request-Automation $connection 'eval' @{ window = $windows[0].id; script = $Expression }).value
    } finally { $client.Dispose() }
}

function Wait-Renderer($App, [string]$Predicate, [string]$Message) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    $lastError = ''
    while ($timer.Elapsed.TotalSeconds -lt 20) {
        if ($App.Process.HasExited) { throw "$Message (process exited $($App.Process.ExitCode))" }
        try {
            if ((Invoke-Renderer $App $Predicate) -eq $true) { return }
        } catch { $lastError = $_.Exception.Message }
        Start-Sleep -Milliseconds 120
    }
    throw "$Message $lastError"
}

function File-Hash([string]$Path) { (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash }

# Drive only the smoke process, without moving the desktop mouse or sending keys globally.
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;

public static class VibeDeckTraySmoke {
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
    private static extern int GetMenuString(IntPtr menu, uint item, System.Text.StringBuilder label, int size, uint flags);
    [DllImport("user32.dll")]
    private static extern uint GetMenuState(IntPtr menu, uint item, uint flags);

    public static IntPtr FindOwned(int process, string cls) {
        IntPtr window = IntPtr.Zero;
        while ((window = FindWindowEx(IntPtr.Zero, window, cls, null)) != IntPtr.Zero) {
            int owner;
            if (GetWindowThreadProcessId(window, out owner) != 0 && owner == process) return window;
        }
        return IntPtr.Zero;
    }

    public static bool Notify(int process, uint modernEvent, uint legacyEvent) {
        IntPtr window = FindOwned(process, "MyGoWindow");
        if (window == IntPtr.Zero) return false;
        // Exercise the actual callback. Windows may use its legacy packing.
        return PostMessage(window, 0x80d0, UIntPtr.Zero, new IntPtr((1 << 16) | modernEvent))
            && PostMessage(window, 0x80d0, (UIntPtr)1, new IntPtr(legacyEvent));
    }

    public static bool ChooseMenuExit(int process) {
        IntPtr popup = FindOwned(process, "#32768");
        if (popup == IntPtr.Zero || !IsWindowVisible(popup)) return false;
        IntPtr menu;
        if (SendMessageTimeout(popup, 0x01e1, UIntPtr.Zero, IntPtr.Zero, 2, 200, out menu) == IntPtr.Zero || menu == IntPtr.Zero) return false;
        const uint byPosition = 0x0400;
        var label = new System.Text.StringBuilder(64);
        if (GetMenuString(menu, 2, label, label.Capacity, byPosition) == 0 || label.ToString() != "\u9000\u51fa VibeDeck") return false;
        if ((GetMenuState(menu, 2, byPosition) & 0x0080) == 0) {
            if ((GetMenuState(menu, 0, byPosition) & 0x0080) == 0 && !PostMessage(popup, 0x0100, (UIntPtr)0x28, IntPtr.Zero)) return false;
            if (!PostMessage(popup, 0x0100, (UIntPtr)0x28, IntPtr.Zero)) return false;
        }
        return PostMessage(popup, 0x0100, (UIntPtr)0x0d, IntPtr.Zero);
    }
}
'@

function Close-TowardTray($App, [IntPtr]$Window, [switch]$AllowRegistrationDenied) {
    $App.Process.Refresh()
    Assert-Smoke ($App.Process.CloseMainWindow()) 'Could not request a normal window close.'
    $timer = [Diagnostics.Stopwatch]::StartNew()
    while ($timer.Elapsed.TotalSeconds -lt 5) {
        Assert-Smoke (!$App.Process.HasExited) 'Tray mode exited instead of keeping the process alive.'
        if (![VibeDeckTraySmoke]::IsWindowVisible($Window)) { return $true }
        if ($AllowRegistrationDenied) {
            $showedFailure = $false
            try {
                $showedFailure = (Invoke-Renderer $App 'Boolean(document.querySelector(".toast-error")?.textContent.includes("\u518d\u6b21\u5173\u95ed"))') -eq $true
            } catch { }
            if ($showedFailure) {
                $entry = [regex]::Unescape('Windows \u62d2\u7edd\u6ce8\u518c\u56fe\u6807')
                $log = Get-Content -LiteralPath $App.Log -Raw -Encoding utf8
                Assert-Smoke ($log.Contains($entry)) 'The tray failed before Windows refused registration.'
                return $false
            }
        }
        Start-Sleep -Milliseconds 60
    }
    throw 'Tray mode must hide the window and keep its process alive.'
}

try {
    $fresh = New-Workspace 'first-launch'
    $first = Start-SmokeApp $fresh
    $cards = 'document.querySelectorAll(".project-row .project-score").length === 8'
    Wait-Renderer $first 'Boolean(document.querySelector(".notice"))' 'The first-launch demo was not displayed.'
    $null = Invoke-Renderer $first 'location.hash = "#/projects"'
    Wait-Renderer $first $cards 'Eight project scores were not displayed.'
    $state = Join-Path $fresh 'vibedeck.json'
    $seed = Get-Content -LiteralPath $state -Raw -Encoding utf8 | ConvertFrom-Json
    Assert-Smoke ($seed.version -eq 2 -and $seed.user.login -eq 'vibedeck-example' -and !$seed.user.avatarURL -and !$seed.settings.syncOnStart) 'First launch did not create the offline v2 sample.'
    $seedHash = File-Hash $state
    $second = Start-SmokeApp $fresh
    Assert-Smoke ($second.Process.WaitForExit(5000) -and $second.Process.ExitCode -eq 0) 'The duplicate launch did not exit successfully.'
    Assert-Smoke ((Invoke-Renderer $first $cards) -eq $true) 'The original window was lost after the duplicate launch.'
    Assert-Smoke ((File-Hash $state) -eq $seedHash) 'Duplicate launch modified the workspace.'
    $independent = New-Workspace 'independent-workspace'
    $parallel = Start-SmokeApp $independent
    Wait-Renderer $parallel 'Boolean(document.querySelector(".notice"))' 'A different workspace could not open while the first was running.'
    $parallelState = Join-Path $independent 'vibedeck.json'
    Assert-Smoke ((Test-Path -LiteralPath $parallelState -PathType Leaf) -and !$first.Process.HasExited) 'Both workspaces must hold independent writable state.'
    $junction = Join-Path $run 'same-workspace-junction'
    $null = New-Item -ItemType Junction -Path $junction -Target $fresh
    $alias = Start-SmokeApp $junction
    Assert-Smoke ($alias.Process.WaitForExit(5000) -and $alias.Process.ExitCode -eq 0) 'A junction to the same workspace did not activate its existing window.'
    Assert-Smoke ((File-Hash $state) -eq $seedHash) 'Opening a junction modified the original workspace.'
    Stop-SmokeApp $parallel.Process
    'PASS independent workspaces, same-workspace junction, original workspace unchanged'
    $null = Invoke-Renderer $first 'location.hash = "#/settings"'
    Wait-Renderer $first 'document.querySelector("#close-to-tray")?.checked === false' 'Close-to-tray must default to off.'
    $first.Process.Refresh()
    Assert-Smoke ($first.Process.CloseMainWindow() -and $first.Process.WaitForExit(5000) -and $first.Process.ExitCode -eq 0) 'With the preference off, a regular close must exit.'
    'PASS first-launch WebView2, eight scored projects, duplicate launch, default window close'

    $trayApp = Start-SmokeApp $fresh
    Wait-Renderer $trayApp 'Boolean(document.querySelector(".notice"))' 'The tray test workspace did not open.'
    $null = Invoke-Renderer $trayApp 'location.hash = "#/settings"'
    Wait-Renderer $trayApp 'document.querySelector("#close-to-tray")?.checked === false' 'The tray setting is missing.'
    $null = Invoke-Renderer $trayApp 'document.querySelector("[name=username]").value = "unsaved-offline-draft"; document.querySelector("#close-to-tray").click(); true'
    $trayWithDraft = 'document.querySelector("#close-to-tray")?.checked && !document.querySelector("#close-to-tray").hasAttribute("aria-disabled") && document.querySelector("[name=username]").value === "unsaved-offline-draft"'
    Wait-Renderer $trayApp $trayWithDraft 'Tray settings did not save in place with the GitHub draft intact.'
    $saved = Get-Content -LiteralPath $state -Raw -Encoding utf8 | ConvertFrom-Json
    Assert-Smoke ($saved.settings.closeToTray -and !$saved.settings.username) 'Toggling close-to-tray must save only the requested form.'
    $nativeWindow = [VibeDeckTraySmoke]::FindOwned($trayApp.Process.Id, 'MyGoWindow')
    Assert-Smoke ($nativeWindow -ne [IntPtr]::Zero -and [VibeDeckTraySmoke]::IsWindowVisible($nativeWindow)) 'The native test window was not found.'
    $isRealTray = Close-TowardTray $trayApp $nativeWindow -AllowRegistrationDenied:$AllowTraySimulation
    if (!$isRealTray) {
        $trayApp.Process.Refresh()
        Assert-Smoke ($trayApp.Process.CloseMainWindow() -and $trayApp.Process.WaitForExit(5000) -and $trayApp.Process.ExitCode -eq 0) 'After a tray registration refusal, the next close must exit.'
        'PASS Windows tray registration refused, window remained visible and next close exited'
        $trayApp = Start-SmokeApp $fresh -SimulateTray
        Wait-Renderer $trayApp 'Boolean(document.querySelector(".notice"))' 'The tray workspace did not reopen.'
        $null = Invoke-Renderer $trayApp 'location.hash = "#/settings"'
        Wait-Renderer $trayApp 'document.querySelector("#close-to-tray")?.checked === true' 'The enabled tray preference was not restored on restart.'
        $null = Invoke-Renderer $trayApp 'document.querySelector("[name=username]").value = "unsaved-offline-draft"; true'
        $nativeWindow = [VibeDeckTraySmoke]::FindOwned($trayApp.Process.Id, 'MyGoWindow')
        $null = Close-TowardTray $trayApp $nativeWindow
    }
    Assert-Smoke ([VibeDeckTraySmoke]::Notify($trayApp.Process.Id, 0x0400, 0x0202)) 'Could not send the Windows tray click to the smoke process.'
    Wait-Renderer $trayApp $trayWithDraft 'Clicking the tray icon did not restore the existing window.'
    Assert-Smoke (([VibeDeckTraySmoke]::FindOwned($trayApp.Process.Id, 'MyGoWindow')) -eq $nativeWindow) 'Tray restoration replaced the native window.'
    $null = Close-TowardTray $trayApp $nativeWindow
    $duplicate = Start-SmokeApp $fresh
    Assert-Smoke ($duplicate.Process.WaitForExit(5000) -and $duplicate.Process.ExitCode -eq 0) 'A launch with the original in the tray did not exit as a duplicate.'
    Wait-Renderer $trayApp $trayWithDraft 'Launching again did not restore the window from the tray.'
    $null = Close-TowardTray $trayApp $nativeWindow
    Assert-Smoke ([VibeDeckTraySmoke]::Notify($trayApp.Process.Id, 0x007b, 0x0205)) 'Could not open the tray context menu.'
    $timer = [Diagnostics.Stopwatch]::StartNew()
    $selected = $false
    while (!$selected -and $timer.Elapsed.TotalSeconds -lt 4) {
        $selected = [VibeDeckTraySmoke]::ChooseMenuExit($trayApp.Process.Id)
        if (!$selected) { Start-Sleep -Milliseconds 60 }
    }
    Assert-Smoke $selected 'The VibeDeck tray menu did not show an Exit item.'
    Assert-Smoke ($trayApp.Process.WaitForExit(5000) -and $trayApp.Process.ExitCode -eq 0) 'Choosing Exit in the tray menu did not exit normally.'

    $trayApp = Start-SmokeApp $fresh
    Wait-Renderer $trayApp 'Boolean(document.querySelector(".notice"))' 'The workspace did not open after tray exit.'
    $null = Invoke-Renderer $trayApp 'location.hash = "#/settings"'
    Wait-Renderer $trayApp 'document.querySelector("#close-to-tray")?.checked === true' 'The enabled tray preference was not restored on restart.'
    $null = Invoke-Renderer $trayApp 'document.querySelector("#close-to-tray").click(); true'
    Wait-Renderer $trayApp 'document.querySelector("#close-to-tray")?.checked === false && !document.querySelector("#close-to-tray").hasAttribute("aria-disabled")' 'The tray setting could not be turned off.'
    $trayApp.Process.Refresh()
    Assert-Smoke ($trayApp.Process.CloseMainWindow() -and $trayApp.Process.WaitForExit(5000) -and $trayApp.Process.ExitCode -eq 0) 'A regular close must exit again after disabling tray mode.'
    if ($isRealTray) { 'PASS Windows tray registration, same-window restore, second launch, menu exit and disable' }
    else { 'PASS same-window restore, second launch, menu exit and disable with simulated Explorer registration' }

    $legacy = New-Workspace 'legacy-v1'
    $state = Join-Path $legacy 'vibedeck.json'
    $fixture = Get-Content -LiteralPath (Join-Path $repo 'seed/repos.json') -Raw -Encoding utf8 | ConvertFrom-Json
    $project = $fixture.projects[0]
    $project | Add-Member -NotePropertyName notes -NotePropertyValue 'Synthetic note carried through v1 migration' -Force
    $project.readme = @'
# Previously saved synthetic README

[Jump to details](#fixture-details)

![Offline image](https://example.invalid/readme-offline-probe.png)

## Fixture details

| Name | Value |
| --- | --- |
| Fixture | Preserved |

```text
normal code fence
```
'@
    $fields = @{}
    foreach ($field in @('repo', 'readme', 'commits', 'languages', 'releases')) {
        $fields[$field] = @{ quality = 'stale'; applicable = $true }
    }
    $fields.readme.httpStatus = 404
    $fields.readme.fetchStatus = 'unavailable'
    $project | Add-Member -NotePropertyName fields -NotePropertyValue $fields -Force
    $legacyState = @{
        version = 1; user = @{ login = 'vibedeck-example' }; syncStatus = 'ok'; syncError = ''
        settings = @{ username = ''; includeForks = $true; syncOnStart = $false }
        projects = $fixture.projects
    }
    [IO.File]::WriteAllText($state, ($legacyState | ConvertTo-Json -Depth 50), $utf8NoBOM)
    $legacyHash = File-Hash $state

    # An independent process owns the byte range. This exercises data locking
    # even when the application's singleton sees no other app instance.
    $lockPath = Join-Path $legacy '.vibedeck.lock'
    $lock = [IO.File]::Open($lockPath, 'OpenOrCreate', 'ReadWrite', 'ReadWrite')
    try {
        $lock.Lock(0, 1)
        $reader = Start-SmokeApp $legacy
        Wait-Renderer $reader 'Boolean(document.querySelector("#workspace-read-only"))' 'The locked workspace did not display the read-only notice.'
        $null = Invoke-Renderer $reader 'location.hash = "#/settings"'
        Wait-Renderer $reader 'Boolean(document.querySelector("#settings-form")) && document.querySelector("#sync-button").disabled && !document.querySelector("[data-action=export]").disabled && document.querySelector("#settings-form button[type=submit]").disabled' 'Read-only Settings did not keep export available and disable writes.'
        Assert-Smoke ((File-Hash $state) -eq $legacyHash) 'A read-only launch migrated the v1 workspace.'
        Assert-Smoke (@(Get-ChildItem -LiteralPath $legacy -Filter 'vibedeck.json.v1.bak-*').Count -eq 0) 'A read-only launch created a migration backup.'
        Stop-SmokeApp $reader.Process
    } finally { $lock.Dispose() }
    'PASS read-only v1 opening, export enabled and writes disabled'

    $writer = Start-SmokeApp $legacy
    Wait-Renderer $writer 'Boolean(document.querySelector(".page h1")) && !document.querySelector(".error-page, .skeleton")' 'The migrated workspace did not open.'
    $backup = @(Get-ChildItem -LiteralPath $legacy -File -Filter 'vibedeck.json.v1.bak-*')
    Assert-Smoke ($backup.Count -eq 1 -and (File-Hash $backup[0].FullName) -eq $legacyHash) 'Migration backup did not match the original bytes.'
    $v2 = Get-Content -LiteralPath $state -Raw -Encoding utf8 | ConvertFrom-Json
    Assert-Smoke ($v2.version -eq 2 -and $v2.projects.Count -eq 8 -and $v2.projects[0].manual.notes -eq $project.notes) 'Migration lost project data.'
    $null = Invoke-Renderer $writer "location.hash = '#/project/$($project.id)'"
    Wait-Renderer $writer 'Boolean(document.querySelector(".readme-card [role=status]")) && document.querySelector("#readme").textContent.includes("Previously saved synthetic README")' 'The README notice and saved content were not displayed together.'
    $readmeBehavior = @'
(() => {
    const root = document.querySelector("#readme");
    const hash = location.hash;
    const jump = [...root.querySelectorAll(".readme-link")].find((button) => button.textContent === "Jump to details");
    if (!jump || !root.querySelector("table") || !root.querySelector("pre code")) return false;
    jump.click();
    return location.hash === hash && document.activeElement?.textContent === "Fixture details" &&
      Boolean(root.querySelector(".readme-image-link")) && !root.querySelector("img, iframe, style, [style], a[href]") &&
      !performance.getEntriesByType("resource").some((entry) => entry.name.includes("readme-offline-probe"));
})()
'@
    Assert-Smoke ((Invoke-Renderer $writer $readmeBehavior) -eq $true) 'README anchor, Markdown rendering, or offline resource isolation failed.'
    'PASS README scoped anchors, table, code, and no automatic remote resources'
    $startDraft = @'
(() => {
    const form = document.querySelector("#meta-form");
    for (const [name, value] of [["notes", "Synthetic unsaved note"], ["nextStep", "Synthetic unsaved next step"]]) {
        const field = form.elements.namedItem(name);
        field.value = value;
        field.dispatchEvent(new Event("input", { bubbles: true }));
    }
    document.querySelector(".detail-pin").click();
    return true;
})()
'@
    $draftStillVisible = 'document.querySelector("#meta-form [name=notes]")?.value === "Synthetic unsaved note" && document.querySelector("#meta-form [name=nextStep]")?.value === "Synthetic unsaved next step"'
    $null = Invoke-Renderer $writer $startDraft
    Wait-Renderer $writer 'Boolean(document.querySelector(".toast-success"))' 'The draft pin operation did not finish.'
    Assert-Smoke ((Invoke-Renderer $writer $draftStillVisible) -eq $true) 'Changing the pin reverted the unsaved project note or next step.'
    Stop-SmokeApp $writer.Process
    $migratedHash = File-Hash $state
    $reopened = Start-SmokeApp $legacy
    Wait-Renderer $reopened 'Boolean(document.querySelector(".page h1")) && !document.querySelector(".error-page, .skeleton")' 'The second open failed after v1 migration.'
    Assert-Smoke ((File-Hash $state) -eq $migratedHash -and @(Get-ChildItem -LiteralPath $legacy -Filter 'vibedeck.json.v1.bak-*').Count -eq 1) 'Reopening v2 rewrote the workspace or repeated migration.'
    Stop-SmokeApp $reopened.Process
    'PASS v1 backup and migration, README 404 detail, v2 reopen'

    $editing = New-Workspace 'manual-draft'
    $editState = Join-Path $editing 'vibedeck.json'
    $draftFixture = @{
        version = 2; accountID = 81; user = @{ login = 'vibedeck-af5' }
        settings = @{ username = 'vibedeck-af5'; includeForks = $true; syncOnStart = $false }
        projects = @(@{
            id = 29
            github = @{ name = 'draft'; fullName = 'vibedeck-af5/draft' }
            content = @{ readme = '# Before synthetic sync' }
            manual = @{ stage = 'building'; tags = @('fixture'); notes = 'Initial fixture note'; nextStep = 'Initial fixture next step'; pinned = $false }
            sync = @{}
        })
    }
    [IO.File]::WriteAllText($editState, ($draftFixture | ConvertTo-Json -Depth 12), $utf8NoBOM)
    $editor = Start-SmokeApp $editing
    Wait-Renderer $editor 'Boolean(document.querySelector(".page h1")) && !document.querySelector(".error-page, .skeleton")' 'The v2 editor fixture did not open.'
    $null = Invoke-Renderer $editor 'location.hash = "#/project/29"'
    Wait-Renderer $editor 'Boolean(document.querySelector("#meta-form"))' 'Project editor did not open.'
    $null = Invoke-Renderer $editor $startDraft
    Wait-Renderer $editor 'Boolean(document.querySelector(".toast-success"))' 'Pin failed in the v2 fixture.'
    $null = Invoke-Renderer $editor 'window.af5Theme = document.documentElement.dataset.theme; document.querySelector("[data-action=toggle-theme]").click()'
    Assert-Smoke ((Invoke-Renderer $editor "document.documentElement.dataset.theme !== window.af5Theme && ($draftStillVisible)") -eq $true) 'Changing theme lost the draft.'
    $null = Invoke-Renderer $editor 'document.querySelector("#sync-button").click()'
    Wait-Renderer $editor 'Boolean(document.querySelector("#readme")?.textContent.includes("Refreshed synthetic README"))' 'A complete mock sync did not refresh the project detail.'
    Assert-Smoke ((Invoke-Renderer $editor $draftStillVisible) -eq $true) 'A complete mock sync lost the draft.'
    $saved = Get-Content -LiteralPath $editState -Raw -Encoding utf8 | ConvertFrom-Json
    Assert-Smoke ($saved.syncStatus -eq 'complete' -and $saved.projects[0].manual.notes -eq 'Initial fixture note' -and $saved.projects[0].github.stars -eq 5) 'Mock sync did not publish the expected remote update while preserving manual fields.'

    $null = Invoke-Renderer $editor 'location.hash = "#/settings"'
    Wait-Renderer $editor 'Boolean(document.querySelector("#project-draft-dialog[open]"))' 'Changing route did not ask about the draft.'
    $null = Invoke-Renderer $editor 'document.querySelector("[data-leave=stay]").click()'
    Wait-Renderer $editor '!document.querySelector("#project-draft-dialog") && location.hash === "#/project/29"' 'Continue editing did not keep the project selected.'
    Assert-Smoke ((Invoke-Renderer $editor $draftStillVisible) -eq $true) 'Continue editing lost the draft.'

    $beforeSaveFailure = File-Hash $editState
    $held = [IO.File]::Open($editState, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
    try {
        $null = Invoke-Renderer $editor 'document.querySelector("#meta-form").requestSubmit()'
        Wait-Renderer $editor 'Boolean(document.querySelector(".toast-error"))' 'A refused native replacement did not report a save failure.'
        Assert-Smoke ((File-Hash $editState) -eq $beforeSaveFailure -and (Invoke-Renderer $editor $draftStillVisible) -eq $true) 'Save failure modified the old workspace or draft.'
    } finally { $held.Dispose() }

    $updateManual = @'
(() => {
    window.af5PeerSave = "pending";
    globalThis.mygo.call("Service.GetProject", 29).then(({project: p}) =>
        globalThis.mygo.call("Service.SaveProjectMeta", {
            id: p.id, stage: p.stage, tags: p.tags, pinned: p.pinned,
            notes: "Peer saved fixture note", nextStep: p.nextStep, ifUnchanged: p.manualRevision
        })
    ).then(() => { window.af5PeerSave = "saved"; }, () => { window.af5PeerSave = "failed"; });
    return true;
})()
'@
    $null = Invoke-Renderer $editor $updateManual
    Wait-Renderer $editor 'window.af5PeerSave === "saved"' 'The second editor did not save its synthetic change.'
    $null = Invoke-Renderer $editor 'document.querySelector("#meta-form").requestSubmit()'
    Wait-Renderer $editor 'Boolean(document.querySelector("[data-action=resolve-project-keep]")) && document.querySelector("#meta-form button[type=submit]").disabled' 'Stale editor did not show an explicit conflict.'
    Assert-Smoke ((Invoke-Renderer $editor $draftStillVisible) -eq $true) 'Detecting a conflict lost the draft.'
    $saved = Get-Content -LiteralPath $editState -Raw -Encoding utf8 | ConvertFrom-Json
    Assert-Smoke ($saved.projects[0].manual.notes -eq 'Peer saved fixture note') 'The stale editor already overwrote the peer save.'
    $null = Invoke-Renderer $editor 'document.querySelector("[data-action=resolve-project-keep]").click(); location.hash = "#/settings"'
    Wait-Renderer $editor 'Boolean(document.querySelector("#project-draft-dialog[open] button[data-leave=save]:not(:disabled)"))' 'The rebased draft could not be saved on leaving.'
    $null = Invoke-Renderer $editor 'document.querySelector("[data-leave=save]").click()'
    Wait-Renderer $editor 'location.hash === "#/settings" && Boolean(document.querySelector("#settings-form"))' 'Save and leave did not open Settings.'
    $saved = Get-Content -LiteralPath $editState -Raw -Encoding utf8 | ConvertFrom-Json
    Assert-Smoke ($saved.projects[0].manual.notes -eq 'Synthetic unsaved note' -and $saved.projects[0].manual.nextStep -eq 'Synthetic unsaved next step') 'Saving the resolved draft did not persist both fields.'
    $null = Invoke-Renderer $editor 'location.hash = "#/project/29"'
    Wait-Renderer $editor 'Boolean(document.querySelector("#meta-form"))' 'The project did not reopen after saving.'
    $savedDraftHash = File-Hash $editState
    $null = Invoke-Renderer $editor 'const field = document.querySelector("#meta-form [name=notes]"); field.value = "Discard this draft"; field.dispatchEvent(new Event("input", {bubbles:true})); location.hash = "#/projects"'
    Wait-Renderer $editor 'Boolean(document.querySelector("#project-draft-dialog[open]"))' 'Leaving with another unsaved edit did not open the confirmation.'
    $null = Invoke-Renderer $editor 'document.querySelector("[data-leave=discard]").click()'
    Wait-Renderer $editor 'location.hash === "#/projects" && Boolean(document.querySelector("#project-count"))' 'Discard and leave did not open the project list.'
    Assert-Smoke ((File-Hash $editState) -eq $savedDraftHash) 'Discarding an edit modified the workspace.'
    Stop-SmokeApp $editor.Process
    'PASS draft survives pin, theme, successful mock sync and save failure; conflict, stay, save and discard verified'

    $corrupt = New-Workspace 'corrupt'
    $state = Join-Path $corrupt 'vibedeck.json'
    [IO.File]::WriteAllText($state, '{broken synthetic JSON', $utf8NoBOM)
    $corruptHash = File-Hash $state
    $app = Start-SmokeApp $corrupt
    Wait-Renderer $app 'Boolean(document.querySelector(".error-page .error-copy")?.textContent.includes("\u539f\u6587\u4ef6\u672a\u4fee\u6539"))' 'The corrupt workspace did not display a recoverable error.'
    $backup = @(Get-ChildItem -LiteralPath $corrupt -File -Filter 'vibedeck.json.corrupt-*')
    Assert-Smoke ($backup.Count -eq 1 -and (File-Hash $backup[0].FullName) -eq $corruptHash -and (File-Hash $state) -eq $corruptHash) 'Corruption recovery modified the original or lost its backup.'
    Stop-SmokeApp $app.Process
    'PASS corrupt file preserved and exact backup created'

    $invalid = New-Workspace 'log-redaction'
    $canary = 'github_pat_synthetic_log_canary'
    $app = Start-SmokeApp $invalid @('--unknown-fixture-option', $canary)
    Assert-Smoke ($app.Process.WaitForExit(5000) -and $app.Process.ExitCode -ne 0) 'The invalid startup argument was not rejected.'
    $log = Join-Path $invalid 'temp/vibedeck-a-smoke.log'
    $logged = Get-Content -LiteralPath $log -Raw -Encoding utf8
    Assert-Smoke ($logged -match '\u542f\u52a8\u5931\u8d25' -and !$logged.Contains($canary) -and !$logged.Contains('--unknown-fixture-option')) 'Startup logging included raw arguments.'
    'PASS startup argument redaction'
} finally {
    foreach ($child in $children) {
        try { Stop-SmokeApp $child } finally { $child.Dispose() }
    }
    Write-Host "Synthetic fixtures and startup logs: $run"
}
