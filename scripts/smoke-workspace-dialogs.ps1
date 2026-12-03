# Windows native workspace chooser smoke using the offline Stage A e2e build.
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT' -or $PSVersionTable.PSVersion -lt [version]'5.1' -or ![Environment]::UserInteractive) {
    throw 'Run this test on an interactive Windows desktop with PowerShell 5.1 or later and WebView2.'
}
$repo = Split-Path -Parent $PSScriptRoot
$build = Join-Path $repo 'build/stage-a-smoke'
$exe = Join-Path $build 'windows-amd64/VibeDeck.exe'
if (!(Test-Path -LiteralPath $exe -PathType Leaf)) {
    throw 'Build the offline Stage A smoke application as documented in README.md.'
}
# MyGo needs a short AF_UNIX socket path. Its socket name includes the unique workspace.
$runtimeDir = Join-Path $repo 'build'
if ([Text.Encoding]::UTF8.GetByteCount($runtimeDir) + 27 -ge 100) {
    $runtimeDir = [IO.Path]::GetTempPath()
}
$run = Join-Path $build ('dialog-runs/' + [Guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $run
$utf8 = [Text.UTF8Encoding]::new($false)
$fixtureSelector = 'slot-00000000000000000000000000000000'

function Assert-Smoke([bool]$Pass, [string]$Message) {
    if (!$Pass) { throw $Message }
}

function Start-DialogApp([string]$Workspace) {
    $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
    $listener.Start()
    try { $port = $listener.LocalEndpoint.Port }
    finally { $listener.Stop() }

    $temp = Join-Path $Workspace 'temp'
    $null = New-Item -ItemType Directory -Path $temp
    $info = [Diagnostics.ProcessStartInfo]::new($exe)
    $info.UseShellExecute = $false
    $info.WorkingDirectory = $Workspace
    # The explicit flag wins over any workspace locator beside the binary.
    $info.Arguments = '--data-dir "{0}"' -f $Workspace
    $settings = @{
        VIBEDECK_DATA_DIR = $Workspace
        WEBVIEW2_USER_DATA_FOLDER = (Join-Path $Workspace 'webview2')
        MYGO_AUTOMATION = "tcp:127.0.0.1:$port"
        VIBEDECK_E2E_TRAY = $null
        WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS = $null
        XDG_RUNTIME_DIR = $runtimeDir
        TMP = $temp
        TEMP = $temp
    }
    $previous = @{}
    try {
        foreach ($name in $settings.Keys) {
            $previous[$name] = [Environment]::GetEnvironmentVariable($name)
            [Environment]::SetEnvironmentVariable($name, $settings[$name])
        }
        [pscustomobject]@{ Process = [Diagnostics.Process]::Start($info); Port = $port; Window = $null; Workspace = $Workspace }
    } finally {
        foreach ($name in $previous.Keys) { [Environment]::SetEnvironmentVariable($name, $previous[$name]) }
    }
}

function Stop-DialogApp($App) {
    if ($null -eq $App) { return }
    try {
        if (!$App.Process.HasExited) {
            $App.Process.Kill()
            Assert-Smoke ($App.Process.WaitForExit(5000)) 'The launched smoke process did not exit.'
        }
    } finally { $App.Process.Dispose() }
}

function Wait-Condition([scriptblock]$Condition, [string]$Message, [int]$Seconds = 20) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    while ($timer.Elapsed.TotalSeconds -lt $Seconds) {
        $result = & $Condition
        if ($result) { return $result }
        Start-Sleep -Milliseconds 120
    }
    throw $Message
}

function Request-Automation($App, [string]$Method, $Params) {
    Assert-Smoke (!$App.Process.HasExited) 'The launched smoke process exited unexpectedly.'
    $client = [Net.Sockets.TcpClient]::new()
    try {
        $client.Connect([Net.IPAddress]::Loopback, $App.Port)
        $stream = $client.GetStream()
        $stream.ReadTimeout = 3000
        $stream.WriteTimeout = 3000
        $reader = [IO.StreamReader]::new($stream, $utf8)
        $writer = [IO.StreamWriter]::new($stream, $utf8)
        $writer.AutoFlush = $true
        $writer.WriteLine((@{ id = 1; method = $Method; params = $Params } | ConvertTo-Json -Compress -Depth 6))
        $line = $reader.ReadLine()
        if (!$line) { throw 'MyGo automation closed without a response.' }
        $reply = $line | ConvertFrom-Json
        if ($reply.error) { throw "MyGo automation $Method failed ($($reply.error.code))." }
        $reply.result
    } finally { $client.Dispose() }
}

function Connect-Renderer($App) {
    $null = Wait-Condition {
        Assert-Smoke (!$App.Process.HasExited) 'The launched smoke process exited before opening its automation socket.'
        $socket = Get-NetTCPConnection -LocalAddress '127.0.0.1' -LocalPort $App.Port -State Listen -ErrorAction SilentlyContinue
        if ($socket) {
            Assert-Smoke ($socket.OwningProcess -eq $App.Process.Id) 'The loopback socket is owned by another process.'
            $true
        }
    } 'The launched process did not open its MyGo loopback socket.'
    $App.Window = Wait-Condition {
        $windows = @((Request-Automation $App 'windows' @{}).windows | Where-Object { $_.visible -and $_.kind -eq 'page' -and $_.title -like '*VibeDeck*' })
        if ($windows.Count -eq 1) { $windows[0].id }
    } 'The launched process did not register one visible VibeDeck page.'
}

function Invoke-Renderer($App, [string]$Expression) {
    (Request-Automation $App 'eval' @{ window = $App.Window; script = $Expression }).value
}

# Scope all Win32 inspection and messages to the launched PID and its native dialog.
if (!('VibeDeckDialogSmokeNative' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;

public static class VibeDeckDialogSmokeNative {
    private delegate bool EnumChildProc(IntPtr hwnd, IntPtr data);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    private static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string cls, string title);
    [DllImport("user32.dll")]
    private static extern bool EnumChildWindows(IntPtr parent, EnumChildProc callback, IntPtr data);
    [DllImport("user32.dll")]
    private static extern uint GetWindowThreadProcessId(IntPtr hwnd, out int pid);
    [DllImport("user32.dll")]
    private static extern IntPtr GetWindow(IntPtr hwnd, uint command);
    [DllImport("user32.dll")]
    private static extern IntPtr GetParent(IntPtr hwnd);
    [DllImport("user32.dll")]
    private static extern bool IsChild(IntPtr parent, IntPtr child);
    [DllImport("user32.dll")]
    private static extern bool IsWindowVisible(IntPtr hwnd);
    [DllImport("user32.dll")]
    private static extern int GetDlgCtrlID(IntPtr hwnd);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    private static extern int GetClassName(IntPtr hwnd, StringBuilder name, int size);
    [DllImport("user32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern bool PostMessage(IntPtr hwnd, uint message, IntPtr wParam, IntPtr lParam);
    [DllImport("user32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern IntPtr SendMessageTimeout(IntPtr hwnd, uint message, IntPtr wParam,
        string lParam, uint flags, uint timeout, out IntPtr result);

    [DllImport("user32.dll", EntryPoint = "SendMessageTimeoutW", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern IntPtr ReadMessageText(IntPtr hwnd, uint message, IntPtr wParam,
        StringBuilder lParam, uint flags, uint timeout, out IntPtr result);

    private static bool Owns(int pid, IntPtr hwnd) {
        int owner;
        return hwnd != IntPtr.Zero && GetWindowThreadProcessId(hwnd, out owner) != 0 && owner == pid;
    }

    private static string ClassName(IntPtr hwnd) {
        var value = new StringBuilder(128);
        GetClassName(hwnd, value, value.Capacity);
        return value.ToString();
    }

    public static IntPtr FindChooser(int pid, string title) {
        IntPtr hwnd = IntPtr.Zero;
        while ((hwnd = FindWindowEx(IntPtr.Zero, hwnd, "#32770", title)) != IntPtr.Zero) {
            if (IsChooser(pid, hwnd)) return hwnd;
        }
        return IntPtr.Zero;
    }

    private static bool IsChooser(int pid, IntPtr dialog) {
        const uint gwOwner = 4;
        if (!Owns(pid, dialog) || !IsWindowVisible(dialog) || ClassName(dialog) != "#32770") return false;
        IntPtr owner = GetWindow(dialog, gwOwner);
        return Owns(pid, owner) && ClassName(owner) == "MyGoWindow";
    }

    public static string[] Controls(int pid, IntPtr dialog) {
        var controls = new List<string>();
        if (!IsChooser(pid, dialog)) return controls.ToArray();
        EnumChildWindows(dialog, delegate(IntPtr child, IntPtr unused) {
            if (Owns(pid, child) && IsWindowVisible(child)) {
                controls.Add(ClassName(child) + " " + GetDlgCtrlID(child) + " under " +
                    ClassName(GetParent(child)) + " " + GetDlgCtrlID(GetParent(child)));
            }
            return true;
        }, IntPtr.Zero);
        return controls.ToArray();
    }

    public static void ChoosePath(int pid, IntPtr dialog, string path) {
        if (!IsChooser(pid, dialog)) throw new InvalidOperationException("The file chooser is no longer owned by the test process.");
        const int directFileNameEdit = 1001;
        const int classicFileNameEdit = 1148;
        const int idOk = 1;
        IntPtr edit = IntPtr.Zero;
        IntPtr button = IntPtr.Zero;
        EnumChildWindows(dialog, delegate(IntPtr child, IntPtr unused) {
            if (!Owns(pid, child) || !IsWindowVisible(child)) return true;
            string cls = ClassName(child);
            IntPtr parent = GetParent(child);
            int id = GetDlgCtrlID(child);
            if (cls == "Edit" && (id == directFileNameEdit || id == classicFileNameEdit) && Owns(pid, parent) && ClassName(parent) == "ComboBox") {
                edit = child;
            }
            if (cls == "Button" && GetDlgCtrlID(child) == idOk && parent == dialog) button = child;
            return true;
        }, IntPtr.Zero);
        if (!Owns(pid, edit) || !IsChild(dialog, edit) || !Owns(pid, button) || !IsChild(dialog, button)) {
            throw new InvalidOperationException("The filename edit or confirmation button was not found in the test chooser.");
        }
        const uint wmSetText = 0x000C;
        const uint wmGetText = 0x000D;
        const uint smtoAbortIfHung = 0x0002;
        IntPtr result;
        if (SendMessageTimeout(edit, wmSetText, IntPtr.Zero, path, smtoAbortIfHung, 2000, out result) == IntPtr.Zero || result == IntPtr.Zero) {
            throw new InvalidOperationException("The test chooser refused WM_SETTEXT (Win32 error " + Marshal.GetLastWin32Error() + ").");
        }
        var entered = new StringBuilder(path.Length + 2);
        if (!Owns(pid, edit) || !IsChild(dialog, edit) ||
            ReadMessageText(edit, wmGetText, (IntPtr)entered.Capacity, entered, smtoAbortIfHung, 2000, out result) == IntPtr.Zero || entered.ToString() != path) {
            throw new InvalidOperationException("The test chooser did not retain the exact fixture path.");
        }
        const uint wmCommand = 0x0111;
        if (!IsChooser(pid, dialog) || !Owns(pid, button) || !IsChild(dialog, button) || !PostMessage(dialog, wmCommand, (IntPtr)idOk, button)) {
            throw new InvalidOperationException("The test chooser refused its confirmation command (Win32 error " + Marshal.GetLastWin32Error() + ").");
        }
    }
}
'@
}

function Wait-Chooser($App, [string]$Title, [string]$Kind) {
    $dialog = Wait-Condition {
        Assert-Smoke (!$App.Process.HasExited) "The launched smoke process exited before opening $Kind."
        $candidate = [VibeDeckDialogSmokeNative]::FindChooser($App.Process.Id, $Title)
        if ($candidate -ne [IntPtr]::Zero) { $candidate }
    } "The launched process did not display its owned $Kind chooser."
    Write-Host ('PASS visible native {0} chooser (#32770 HWND 0x{1:X}, VibeDeck PID {2})' -f $Kind, $dialog.ToInt64(), $App.Process.Id)
    $dialog
}

function New-Workspace([string]$Name, [int]$Id, [string]$Note, [switch]$ExportSource) {
    $path = Join-Path $run $Name
    $null = New-Item -ItemType Directory -Path $path
    $login = 'vibedeck-af6'
    $data = @{
        version = 2; user = @{ login = $login }; examplesClassified = $true
        settings = @{ username = $login; includeForks = $true; syncOnStart = $false }
        projects = @(@{
            id = $Id
            github = @{ name = $Name; fullName = "$login/$Name" }
            content = @{ readme = "# $Note" }
            manual = @{ stage = 'building'; tags = @('synthetic'); notes = $Note; nextStep = 'Review the fixture' }
            sync = @{}
        })
    }
    if ($ExportSource) {
        $data.credentialSelection = 'external'
        $data.settings.allowExternalToken = $true
        $data.settings.closeToTray = $true
        $data.settings.preferredEditor = 'cursor'
        $data.settings.preferredTerminal = 'wt'
    } else {
        # The offline build does not resolve this synthetic credential selector.
        $data.credentialSelection = $fixtureSelector
    }
    [IO.File]::WriteAllText((Join-Path $path 'vibedeck.json'), ($data | ConvertTo-Json -Depth 12), $utf8)
    $path
}

function Open-Settings($App, [string]$Selector) {
    Connect-Renderer $App
    $null = Invoke-Renderer $App 'location.hash = "#/settings"; true'
    $null = Wait-Condition {
        Invoke-Renderer $App "Boolean(document.querySelector('${Selector}:not(:disabled)'))"
    } 'The workspace transfer control did not load.'
    $snapshot = Invoke-Renderer $App '(await window.mygo.call("Service.GetSnapshot"))'
    Assert-Smoke ($snapshot.dataPath -eq $App.Workspace) 'The renderer did not load the expected synthetic workspace.'
    Assert-Smoke ($snapshot.settings.canConfigureToken -eq $false) 'The renderer did not report offline credential handling.'
}

function Select-ThroughChooser($App, [string]$Action, [string]$Title, [string]$Kind, [string]$Path) {
    $clicked = Invoke-Renderer $App "(() => { const button = document.querySelector('[data-action=$Action]:not(:disabled)'); if (!button) return false; setTimeout(() => button.click(), 0); return true; })()"
    Assert-Smoke $clicked "The Settings $Action action was unavailable."
    $dialog = Wait-Chooser $App $Title $Kind
    try { [VibeDeckDialogSmokeNative]::ChoosePath($App.Process.Id, $dialog, $Path) }
    catch {
        Write-Host ([VibeDeckDialogSmokeNative]::Controls($App.Process.Id, $dialog) -join "`n")
        throw
    }
    $null = Wait-Condition {
        [VibeDeckDialogSmokeNative]::FindChooser($App.Process.Id, $Title) -eq [IntPtr]::Zero
    } "The $Kind chooser did not close after selecting the fixture path."
}

function Set-ImportConfirmation($App, [string]$ApprovedPrompt = '') {
    # Keep the real app handler and native chooser. Supply the dialog response inside the test renderer.
    $quoted = ConvertTo-Json -InputObject $ApprovedPrompt -Compress
    $installed = Invoke-Renderer $App @"
(() => {
    const approvedPrompt = $quoted;
    window.workspaceSmokeConfirmation = null;
    const respond = (message) => {
        const accepted = approvedPrompt !== '' && message === approvedPrompt;
        window.workspaceSmokeConfirmation = { message, accepted };
        return accepted;
    };
    window.confirm = respond;
    return window.confirm === respond;
})()
"@
    Assert-Smoke $installed 'Could not install the confirmation response in the test renderer.'
}

function Wait-ImportConfirmation($App) {
    Wait-Condition {
        $prompt = Invoke-Renderer $App 'window.workspaceSmokeConfirmation || { error: document.querySelector(".toast-error")?.textContent }'
        if ($prompt.error) { throw "The selected import reported an error: $($prompt.error.Trim())" }
        if ($prompt.message) { $prompt }
    } 'The selected import did not show a confirmation prompt.'
}

function Assert-UnchangedWorkspace([string]$Path, [string]$Hash) {
    Assert-Smoke ((Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash -eq $Hash) 'The workspace changed without an accepted import.'
    Assert-Smoke (!(Get-ChildItem -LiteralPath (Split-Path -Parent $Path) -Filter 'vibedeck.json.import.bak-*' -File)) 'The preview created an import backup before acceptance.'
}

function Read-CheckedJson([string]$Path, [switch]$Portable) {
    $text = [IO.File]::ReadAllText($Path, $utf8)
    $secretKey = '"(?:authorization|token|access[_-]?token|refresh[_-]?token|github[_-]?token|gh[_-]?token|vibedeck[_-]?github[_-]?token|etags?|auth[_-]?id)"\s*:'
    $tokenPrefix = '\b(?:github_pat_|gh[pousr]_)'
    Assert-Smoke ($text -notmatch $secretKey -and $text -notmatch $tokenPrefix) ('Secret or cache material in the synthetic {0} fixture.' -f [IO.Path]::GetFileName($Path))
    if ($Portable) {
        Assert-Smoke ($text -notmatch '"(?:credentialSelection|allowExternalToken|publicListProof|closeToTray|closeAction|preferredEditor|preferredTerminal)"\s*:') 'The export included local credential, cache, or desktop preferences.'
    }
    $text | ConvertFrom-Json
}

$saveTitle = [regex]::Unescape('\u5bfc\u51fa VibeDeck \u6570\u636e')
$openTitle = [regex]::Unescape('\u9009\u62e9 VibeDeck v2 \u5bfc\u51fa')
$source = New-Workspace 'export-source' 611 'Synthetic exported note' -ExportSource
$destination = New-Workspace 'import-target' 612 'Original synthetic note'
$export = Join-Path $run 'workspace-export.json'
$state = Join-Path $destination 'vibedeck.json'
$backupPattern = 'vibedeck.json.import.bak-*'
$app = $null
try {
    $app = Start-DialogApp $source
    Open-Settings $app '[data-action=export]'
    Select-ThroughChooser $app 'export' $saveTitle 'SaveFile' $export
    $null = Wait-Condition { Invoke-Renderer $app 'Boolean(document.querySelector(".toast-success"))' } 'The native save did not report a successful export.'
    $portable = Read-CheckedJson $export -Portable
    Assert-Smoke ($portable.schemaVersion -eq 2 -and $portable.state.version -eq 2 -and $portable.state.projects.Count -eq 1 -and
        $portable.state.projects[0].id -eq 611 -and $portable.state.projects[0].manual.notes -eq 'Synthetic exported note') 'The selected export lost its version or fixture data.'
    Write-Host 'PASS selected export contains the expected v2 project and no credential or cache material'
    Stop-DialogApp $app
    $app = $null

    $readerSource = New-Workspace 'readonly-export-source' 611 'Synthetic exported note' -ExportSource
    $sourceState = Join-Path $readerSource 'vibedeck.json'
    $sourceHash = (Get-FileHash -LiteralPath $sourceState -Algorithm SHA256).Hash
    $readOnlyExport = Join-Path $run 'readonly-export.json'
    $held = [IO.File]::Open((Join-Path $readerSource '.vibedeck.lock'), 'OpenOrCreate', 'ReadWrite', 'ReadWrite')
    try {
        $held.Lock(0, 1)
        $app = Start-DialogApp $readerSource
        Open-Settings $app '[data-action=export]'
        Assert-Smoke (Invoke-Renderer $app 'Boolean(document.querySelector("#workspace-read-only"))') 'The exporter did not open in read-only mode.'
        Select-ThroughChooser $app 'export' $saveTitle 'SaveFile' $readOnlyExport
        $null = Wait-Condition { Invoke-Renderer $app 'Boolean(document.querySelector(".toast-success"))' } 'The read-only export did not report success.'
        $readerExport = Read-CheckedJson $readOnlyExport -Portable
        Assert-Smoke ($readerExport.state.projects[0].id -eq 611 -and (Get-FileHash -LiteralPath $sourceState -Algorithm SHA256).Hash -eq $sourceHash) 'Read-only export lost the fixture or modified the workspace.'
        Stop-DialogApp $app
        $app = $null
        Write-Host 'PASS native read-only export writes the selected destination and leaves the workspace byte-identical'
    } finally { $held.Dispose() }

    $app = Start-DialogApp $destination
    Open-Settings $app '[data-action=import-workspace]'
    $beforeHash = (Get-FileHash -LiteralPath $state -Algorithm SHA256).Hash
    Set-ImportConfirmation $app
    Select-ThroughChooser $app 'import-workspace' $openTitle 'OpenFile' $export
    $prompt = Wait-ImportConfirmation $app
    $summary = '{0}{1}{2} 1 {3}' -f [regex]::Unescape('\u4ece\u300c'), [IO.Path]::GetFileName($export), [regex]::Unescape('\u300d\u5bfc\u5165'), [regex]::Unescape('\u4e2a\u9879\u76ee')
    $replace = [regex]::Unescape('\u66ff\u6362')
    $backup = [regex]::Unescape('\u5907\u4efd')
    Assert-Smoke (!$prompt.accepted -and $prompt.message.Contains($summary) -and $prompt.message.Contains($replace) -and
        $prompt.message.Contains($backup)) 'The import prompt did not show the selected filename, project count, replacement, and backup.'
    Assert-UnchangedWorkspace $state $beforeHash
    Write-Host 'PASS preview displays the selected filename, one project, replacement and backup; declining leaves the workspace unchanged'

    # Approve only the same prompt that was checked in the cancel case.
    Set-ImportConfirmation $app -ApprovedPrompt $prompt.message
    Select-ThroughChooser $app 'import-workspace' $openTitle 'OpenFile' $export
    $approved = Wait-ImportConfirmation $app
    Assert-Smoke $approved.accepted 'The second import did not reach the approved confirmation prompt.'
    $null = Wait-Condition {
        $toast = Invoke-Renderer $app '({ success: Boolean(document.querySelector(".toast-success")), error: document.querySelector(".toast-error")?.textContent })'
        if ($toast.error) { throw "The confirmed import reported an error: $($toast.error.Trim())" }
        $toast.success
    } 'The confirmed import did not report success.'

    $backups = @(Get-ChildItem -LiteralPath $destination -Filter $backupPattern -File)
    Assert-Smoke ($backups.Count -eq 1) 'The confirmed import did not create exactly one backup.'
    Assert-Smoke ((Get-FileHash -LiteralPath $backups[0].FullName -Algorithm SHA256).Hash -eq $beforeHash) 'The import backup differs from the prior workspace.'
    $previous = Read-CheckedJson $backups[0].FullName
    $imported = Read-CheckedJson $state
    Assert-Smoke ($previous.projects[0].id -eq 612 -and $previous.credentialSelection -eq $fixtureSelector) 'The backup lost the original fixture state.'
    Assert-Smoke ($imported.version -eq 2 -and $imported.projects.Count -eq 1 -and $imported.projects[0].id -eq 611 -and
        $imported.projects[0].manual.notes -eq 'Synthetic exported note' -and $imported.credentialSelection -eq 'disconnected' -and
        !$imported.settings.allowExternalToken) 'The confirmed import did not replace the workspace with the portable project and disconnected credentials.'
    Write-Host 'PASS explicit acceptance replaces the workspace and creates one byte-identical backup; checked JSON contains no tokens or cache keys'
} finally {
    Stop-DialogApp $app
    Write-Host "Synthetic workspace chooser fixtures: $run"
}
