#Requires -Version 5.1
<#
.SYNOPSIS
  Microsoft-signed Frameless WebView2 Window, System Tray, and MyGO!!!!!-styled
  Close-Behavior controller for VibeDeck Desktop Host.

  Runs strictly on Microsoft-signed runtimes (powershell.exe + WinForms +
  Evergreen EmbeddedBrowserWebView.dll / msedgewebview2.exe) with zero unsigned
  custom executables or third-party DLLs. Communicates with scripts/desktop-host.mjs
  via newline-delimited JSON on stdin (commands) and stdout (events).
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$IconPath,
    [string]$AppUrl = '',
    [string]$UserDataDir = '',
    [string]$InitialCloseAction = 'ask',
    [string]$InitialTheme = 'dark',
    [string]$RelaunchCommand = '',
    [string]$AppUserModelId = 'VibeDeck.Desktop.App'
)

$ErrorActionPreference = 'Stop'
[Console]::InputEncoding  = [Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)

Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing

Add-Type -ReferencedAssemblies @('System.Windows.Forms', 'System.Drawing') -TypeDefinition @'
using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Windows.Forms;
using Microsoft.Win32;

public static class VibeDeckWin32 {
    [StructLayout(LayoutKind.Sequential)]
    public struct RECT {
        public int Left;
        public int Top;
        public int Right;
        public int Bottom;
    }

    [StructLayout(LayoutKind.Sequential)]
    public struct NCCALCSIZE_PARAMS {
        public RECT rgrc0;
        public RECT rgrc1;
        public RECT rgrc2;
        public IntPtr lppos;
    }

    [StructLayout(LayoutKind.Sequential)]
    public struct MONITORINFO {
        public int cbSize;
        public RECT rcMonitor;
        public RECT rcWork;
        public uint dwFlags;
    }

    [StructLayout(LayoutKind.Sequential)]
    public struct MARGINS {
        public int cxLeftWidth;
        public int cxRightWidth;
        public int cyTopHeight;
        public int cyBottomHeight;
    }

    [StructLayout(LayoutKind.Sequential, Pack = 4)]
    public struct PROPERTYKEY {
        public Guid fmtid;
        public uint pid;
    }

    [StructLayout(LayoutKind.Sequential)]
    public struct PROPVARIANT {
        public ushort vt;
        public ushort wReserved1;
        public ushort wReserved2;
        public ushort wReserved3;
        public IntPtr pwszVal;
        public IntPtr padding;
    }

    [ComImport]
    [Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99")]
    [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    public interface IPropertyStore {
        [PreserveSig]
        int GetCount(out uint cProps);
        [PreserveSig]
        int GetAt(uint iProp, out PROPERTYKEY pkey);
        [PreserveSig]
        int GetValue(ref PROPERTYKEY key, out PROPVARIANT pv);
        [PreserveSig]
        int SetValue(ref PROPERTYKEY key, ref PROPVARIANT pv);
        [PreserveSig]
        int Commit();
    }

    public const ushort VT_LPWSTR = 31;
    public const uint IMAGE_ICON = 1;
    public const uint LR_LOADFROMFILE = 0x0010;
    public const int SM_CXICON = 11;
    public const int SM_CYICON = 12;
    public const int SM_CXSMICON = 49;
    public const int SM_CYSMICON = 50;
    public const uint WM_SETICON = 0x0080;

    public delegate bool EnumWindowsProc(IntPtr hwnd, IntPtr lParam);

    [DllImport("user32.dll")]
    public static extern bool SetProcessDpiAwarenessContext(IntPtr dpiContext);

    [DllImport("user32.dll")]
    public static extern uint GetDpiForWindow(IntPtr hwnd);

    [DllImport("user32.dll")]
    public static extern bool EnumWindows(EnumWindowsProc lpEnumFunc, IntPtr lParam);

    [DllImport("user32.dll")]
    public static extern bool IsWindowVisible(IntPtr hWnd);

    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    public static extern int GetWindowText(IntPtr hWnd, StringBuilder lpString, int nMaxCount);

    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    public static extern int GetClassName(IntPtr hWnd, StringBuilder lpClassName, int nMaxCount);

    [DllImport("user32.dll")]
    public static extern bool SetForegroundWindow(IntPtr hWnd);

    [DllImport("user32.dll")]
    public static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);

    [DllImport("user32.dll")]
    public static extern bool IsIconic(IntPtr hWnd);

    [DllImport("user32.dll")]
    public static extern bool IsZoomed(IntPtr hWnd);

    [DllImport("user32.dll")]
    public static extern bool ReleaseCapture();

    [DllImport("user32.dll")]
    public static extern IntPtr SendMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);

    [DllImport("user32.dll")]
    public static extern bool PostMessage(IntPtr hWnd, uint Msg, IntPtr wParam, IntPtr lParam);

    [DllImport("user32.dll")]
    public static extern bool SetWindowPos(IntPtr hWnd, IntPtr hWndInsertAfter, int X, int Y, int cx, int cy, uint uFlags);

    [DllImport("user32.dll")]
    public static extern IntPtr MonitorFromRect(ref RECT lprc, uint dwFlags);

    [DllImport("user32.dll", CharSet = CharSet.Auto)]
    public static extern bool GetMonitorInfo(IntPtr hMonitor, ref MONITORINFO lpmi);

    [DllImport("dwmapi.dll")]
    public static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int attrValue, int attrSize);

    [DllImport("dwmapi.dll")]
    public static extern int DwmExtendFrameIntoClientArea(IntPtr hwnd, ref MARGINS margins);

    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    public static extern IntPtr LoadLibraryW(string lpFileName);

    [DllImport("kernel32.dll", CharSet = CharSet.Ansi, SetLastError = true)]
    public static extern IntPtr GetProcAddress(IntPtr hModule, string lpProcName);

    [DllImport("shell32.dll", CharSet = CharSet.Unicode)]
    public static extern int SetCurrentProcessExplicitAppUserModelID(string AppID);

    [DllImport("shell32.dll")]
    private static extern int SHGetPropertyStoreForWindow(
        IntPtr hwnd,
        ref Guid iid,
        [MarshalAs(UnmanagedType.Interface)] out IPropertyStore propertyStore);

    [DllImport("ole32.dll")]
    private static extern int PropVariantClear(ref PROPVARIANT pvar);

    [DllImport("user32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    public static extern IntPtr LoadImageW(IntPtr hInst, string lpszName, uint uType, int cxDesired, int cyDesired, uint fuLoad);

    [DllImport("user32.dll")]
    public static extern int GetSystemMetrics(int nIndex);

    [DllImport("user32.dll", SetLastError = true)]
    public static extern bool DestroyIcon(IntPtr hIcon);

    private static void SetStoreString(IPropertyStore store, Guid fmtid, uint pid, string value) {
        if (string.IsNullOrEmpty(value)) return;
        PROPERTYKEY key = new PROPERTYKEY { fmtid = fmtid, pid = pid };
        PROPVARIANT pv = new PROPVARIANT();
        pv.vt = VT_LPWSTR;
        pv.pwszVal = Marshal.StringToCoTaskMemUni(value);
        try {
            store.SetValue(ref key, ref pv);
        } finally {
            PropVariantClear(ref pv);
        }
    }

    public static void ApplyWindowAppIdentity(IntPtr hwnd, string appId, string displayName, string iconResource, string relaunchCommand) {
        if (hwnd == IntPtr.Zero) return;
        IPropertyStore store = null;
        try {
            Guid iid = new Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99");
            int hr = SHGetPropertyStoreForWindow(hwnd, ref iid, out store);
            if (hr < 0 || store == null) return;
            Guid pkeyFmtid = new Guid("9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3");
            SetStoreString(store, pkeyFmtid, 5, appId);
            SetStoreString(store, pkeyFmtid, 4, displayName);
            SetStoreString(store, pkeyFmtid, 3, iconResource);
            SetStoreString(store, pkeyFmtid, 2, relaunchCommand);
            store.Commit();
        } catch {
            // Non-fatal on older shells or restricted environments.
        } finally {
            if (store != null) {
                try { Marshal.ReleaseComObject(store); } catch { }
            }
        }
    }

    private static readonly ConcurrentQueue<string> _cmdQueue = new ConcurrentQueue<string>();
    private static int _readerStarted = 0;

    public static void EnablePerMonitorDpi() {
        try {
            SetProcessDpiAwarenessContext(new IntPtr(-4)); // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
        } catch {
            // Older Windows build without PerMonitorV2.
        }
    }

    public static void StartStdinReader() {
        if (Interlocked.Exchange(ref _readerStarted, 1) != 0) return;
        Thread t = new Thread(delegate() {
            try {
                while (true) {
                    string line = Console.In.ReadLine();
                    if (line == null) {
                        _cmdQueue.Enqueue("{\"cmd\":\"exit\"}");
                        break;
                    }
                    string trimmed = line.Trim();
                    if (trimmed.Length > 0) {
                        _cmdQueue.Enqueue(trimmed);
                    }
                }
            } catch {
                _cmdQueue.Enqueue("{\"cmd\":\"exit\"}");
            }
        });
        t.IsBackground = true;
        t.Start();
    }

    public static bool TryDequeueCommand(out string line) {
        return _cmdQueue.TryDequeue(out line);
    }

    public static IntPtr[] FindVibeDeckWindows() {
        List<IntPtr> list = new List<IntPtr>();
        EnumWindows(delegate(IntPtr hwnd, IntPtr lParam) {
            if (!IsWindowVisible(hwnd)) return true;
            StringBuilder cls = new StringBuilder(128);
            GetClassName(hwnd, cls, cls.Capacity);
            if (!cls.ToString().StartsWith("Chrome_WidgetWin")) return true;
            StringBuilder title = new StringBuilder(256);
            GetWindowText(hwnd, title, title.Capacity);
            string t = title.ToString().Trim();
            if (t == "VibeDeck" || t.EndsWith(" \u2014 VibeDeck") || t.EndsWith(" - VibeDeck")) {
                list.Add(hwnd);
            }
            return true;
        }, IntPtr.Zero);
        return list.ToArray();
    }

    public static void ApplyCaptionColor(IntPtr hwnd, bool dark, int captionBgr, int textBgr, int borderBgr) {
        int darkVal = dark ? 1 : 0;
        DwmSetWindowAttribute(hwnd, 20, ref darkVal, sizeof(int));
        DwmSetWindowAttribute(hwnd, 35, ref captionBgr, sizeof(int));
        DwmSetWindowAttribute(hwnd, 36, ref textBgr, sizeof(int));
        DwmSetWindowAttribute(hwnd, 34, ref borderBgr, sizeof(int));
    }

    public static void ApplyFramelessDwm(IntPtr hwnd, bool dark, int borderBgr) {
        int darkVal = dark ? 1 : 0;
        int roundPref = 2; // DWMWCP_ROUND
        int noCaptionColor = unchecked((int)0xFFFFFFFE); // DWMWA_COLOR_NONE
        DwmSetWindowAttribute(hwnd, 20, ref darkVal, sizeof(int));
        DwmSetWindowAttribute(hwnd, 33, ref roundPref, sizeof(int));
        DwmSetWindowAttribute(hwnd, 35, ref noCaptionColor, sizeof(int));
        DwmSetWindowAttribute(hwnd, 34, ref borderBgr, sizeof(int));
        MARGINS margins = new MARGINS { cxLeftWidth = 0, cxRightWidth = 0, cyTopHeight = 1, cyBottomHeight = 0 };
        DwmExtendFrameIntoClientArea(hwnd, ref margins);
    }

    public static bool ApplyPopupDwm(IntPtr hwnd, bool dark, int borderBgr) {
        if (hwnd == IntPtr.Zero) return false;
        try {
            int darkVal = dark ? 1 : 0;
            int roundPref = 2; // DWMWCP_ROUND
            DwmSetWindowAttribute(hwnd, 20, ref darkVal, sizeof(int));
            int hrRound = DwmSetWindowAttribute(hwnd, 33, ref roundPref, sizeof(int));
            DwmSetWindowAttribute(hwnd, 34, ref borderBgr, sizeof(int));
            return hrRound == 0;
        } catch {
            // Non-fatal on pre-Win11 builds.
            return false;
        }
    }

    public static float GetWindowScale(IntPtr hwnd) {
        try {
            if (hwnd != IntPtr.Zero) {
                uint dpi = GetDpiForWindow(hwnd);
                if (dpi >= 72 && dpi <= 480) return dpi / 96.0f;
            }
        } catch {
            // Older Windows fallback.
        }
        return 1.0f;
    }

    public static void FocusWindow(IntPtr hwnd) {
        if (IsIconic(hwnd)) ShowWindow(hwnd, 9);
        else ShowWindow(hwnd, 5);
        SetForegroundWindow(hwnd);
    }

    public static void CloseWindow(IntPtr hwnd) {
        PostMessage(hwnd, 0x0010, IntPtr.Zero, IntPtr.Zero);
    }

    public static string FindWebView2ClientDll() {
        string arch = (IntPtr.Size == 8) ? "x64" : "x86";
        string[] channels = new string[] {
            "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}",
            "{2CD8A007-E189-409D-A2C8-9AF4EF3C72AA}",
            "{0D50BFEC-CD6A-4F9A-964C-C7416E3ACB10}",
            "{65C35B14-6C1D-4122-AC46-7148CC9D6497}"
        };
        RegistryHive[] hives = new RegistryHive[] { RegistryHive.LocalMachine, RegistryHive.CurrentUser };
        for (int c = 0; c < channels.Length; c++) {
            string bestDir = null;
            Version bestVer = null;
            for (int h = 0; h < hives.Length; h++) {
                try {
                    using (RegistryKey root = RegistryKey.OpenBaseKey(hives[h], RegistryView.Registry32))
                    using (RegistryKey key = root.OpenSubKey("SOFTWARE\\Microsoft\\EdgeUpdate\\ClientState\\" + channels[c])) {
                        if (key == null) continue;
                        string dir = key.GetValue("EBWebView") as string;
                        string dll = ValidateRuntimeDir(dir, arch);
                        if (dll == null) continue;
                        Version v = ParseVersion(Path.GetFileName(dir));
                        if (bestDir == null || CompareVersions(v, bestVer) > 0) {
                            bestDir = dll;
                            bestVer = v;
                        }
                    }
                } catch {
                    // Continue searching.
                }
            }
            if (bestDir != null) return bestDir;
        }
        string[] roots = new string[] {
            Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86), "Microsoft", "EdgeWebView", "Application"),
            Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "Microsoft", "EdgeWebView", "Application")
        };
        string fallbackDll = null;
        Version fallbackVer = null;
        for (int r = 0; r < roots.Length; r++) {
            if (string.IsNullOrEmpty(roots[r]) || !Directory.Exists(roots[r])) continue;
            string[] dirs = Directory.GetDirectories(roots[r]);
            for (int i = 0; i < dirs.Length; i++) {
                string dll = ValidateRuntimeDir(dirs[i], arch);
                if (dll == null) continue;
                Version v = ParseVersion(Path.GetFileName(dirs[i]));
                if (fallbackDll == null || CompareVersions(v, fallbackVer) > 0) {
                    fallbackDll = dll;
                    fallbackVer = v;
                }
            }
        }
        return fallbackDll;
    }

    private static string ValidateRuntimeDir(string dir, string arch) {
        if (string.IsNullOrEmpty(dir)) return null;
        string browserExe = Path.Combine(dir, "msedgewebview2.exe");
        string clientDll = Path.Combine(dir, "EBWebView", arch, "EmbeddedBrowserWebView.dll");
        if (File.Exists(browserExe) && File.Exists(clientDll)) return clientDll;
        return null;
    }

    private static Version ParseVersion(string name) {
        if (string.IsNullOrEmpty(name)) return new Version(0, 0, 0, 0);
        try { return new Version(name); } catch { return new Version(0, 0, 0, 0); }
    }

    private static int CompareVersions(Version a, Version b) {
        if (a == null && b == null) return 0;
        if (a == null) return -1;
        if (b == null) return 1;
        return a.CompareTo(b);
    }
}

public sealed class VibeDeckComHandler {
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int QiFn(IntPtr thisPtr, IntPtr riid, out IntPtr ppvObject);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate uint RefFn(IntPtr thisPtr);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int InvokeFn(IntPtr thisPtr, IntPtr a, IntPtr b);

    private static readonly Guid IID_IMarshal     = new Guid("00000003-0000-0000-c000-000000000046");
    private static readonly Guid IID_IAgileObject = new Guid("94ea2b94-e9cc-49e0-c0ff-ee64ca8f5b90");
    private static readonly Guid IID_INoMarshal   = new Guid("ecc8691b-c1db-4dc0-855e-65f6c551af49");

    private static readonly QiFn _qiDel = new QiFn(OnQueryInterface);
    private static readonly RefFn _addRefDel = new RefFn(OnAddRef);
    private static readonly RefFn _releaseDel = new RefFn(OnRelease);
    private static readonly InvokeFn _invokeDel = new InvokeFn(OnInvoke);
    private static readonly IntPtr _vtbl;
    private static readonly object _lock = new object();
    private static readonly Dictionary<IntPtr, VibeDeckComHandler> _live = new Dictionary<IntPtr, VibeDeckComHandler>();

    static VibeDeckComHandler() {
        _vtbl = Marshal.AllocHGlobal(4 * IntPtr.Size);
        Marshal.WriteIntPtr(_vtbl, 0 * IntPtr.Size, Marshal.GetFunctionPointerForDelegate(_qiDel));
        Marshal.WriteIntPtr(_vtbl, 1 * IntPtr.Size, Marshal.GetFunctionPointerForDelegate(_addRefDel));
        Marshal.WriteIntPtr(_vtbl, 2 * IntPtr.Size, Marshal.GetFunctionPointerForDelegate(_releaseDel));
        Marshal.WriteIntPtr(_vtbl, 3 * IntPtr.Size, Marshal.GetFunctionPointerForDelegate(_invokeDel));
    }

    public readonly IntPtr ComPtr;
    private int _refs;
    private bool _localReleased;
    private readonly Action<IntPtr, IntPtr> _callback;

    public VibeDeckComHandler(Action<IntPtr, IntPtr> callback) {
        _callback = callback;
        _refs = 1;
        _localReleased = false;
        ComPtr = Marshal.AllocHGlobal(IntPtr.Size);
        Marshal.WriteIntPtr(ComPtr, _vtbl);
        lock (_lock) {
            _live[ComPtr] = this;
        }
    }

    public void ReleaseLocal() {
        bool shouldRelease = false;
        lock (_lock) {
            if (!_localReleased) {
                _localReleased = true;
                shouldRelease = true;
            }
        }
        if (shouldRelease) {
            OnRelease(ComPtr);
        }
    }

    private static int OnQueryInterface(IntPtr thisPtr, IntPtr riid, out IntPtr ppvObject) {
        byte[] bytes = new byte[16];
        Marshal.Copy(riid, bytes, 0, 16);
        Guid g = new Guid(bytes);
        if (g == IID_IMarshal || g == IID_IAgileObject || g == IID_INoMarshal) {
            ppvObject = IntPtr.Zero;
            return unchecked((int)0x80004002); // E_NOINTERFACE
        }
        lock (_lock) {
            if (!_live.ContainsKey(thisPtr)) {
                ppvObject = IntPtr.Zero;
                return unchecked((int)0x80004002); // E_NOINTERFACE
            }
        }
        ppvObject = thisPtr;
        OnAddRef(thisPtr);
        return 0; // S_OK
    }

    private static uint OnAddRef(IntPtr thisPtr) {
        lock (_lock) {
            VibeDeckComHandler h;
            if (_live.TryGetValue(thisPtr, out h)) {
                h._refs++;
                return (uint)h._refs;
            }
        }
        return 0;
    }

    private static uint OnRelease(IntPtr thisPtr) {
        int remaining = 0;
        bool shouldFree = false;
        lock (_lock) {
            VibeDeckComHandler h;
            if (_live.TryGetValue(thisPtr, out h)) {
                h._refs--;
                remaining = h._refs;
                if (remaining <= 0) {
                    _live.Remove(thisPtr);
                    shouldFree = true;
                }
            }
        }
        if (shouldFree) {
            Marshal.FreeHGlobal(thisPtr);
        }
        return (uint)(remaining > 0 ? remaining : 0);
    }

    private static int OnInvoke(IntPtr thisPtr, IntPtr a, IntPtr b) {
        VibeDeckComHandler h = null;
        lock (_lock) {
            _live.TryGetValue(thisPtr, out h);
        }
        if (h != null && h._callback != null) {
            try {
                h._callback(a, b);
            } catch {
                // Keep COM callback safe.
            }
        }
        return 0;
    }
}

public sealed class VibeDeckWebViewForm : Form {
    private const int WM_NCCALCSIZE = 0x0083;
    private const uint WM_NCLBUTTONDOWN = 0x00A1;
    private const uint SWP_NOSIZE = 0x0001;
    private const uint SWP_NOMOVE = 0x0002;
    private const uint SWP_NOZORDER = 0x0004;
    private const uint SWP_NOACTIVATE = 0x0010;
    private const uint SWP_FRAMECHANGED = 0x0020;
    private const uint MONITOR_DEFAULTTONEAREST = 0x00000002;

    private static readonly Guid IID_ICoreWebView2Controller2 = new Guid("c979903e-d4ca-4228-92eb-47ee3fa96eab");

    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int CreateEnvInternalFn(int checkEdge, int runtimeType, [MarshalAs(UnmanagedType.LPWStr)] string userDataFolder, IntPtr options, IntPtr handler);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int ComQiFn(IntPtr obj, ref Guid riid, out IntPtr ppv);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate uint ComAddRefReleaseFn(IntPtr obj);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int EnvCreateControllerFn(IntPtr env, IntPtr parentHwnd, IntPtr handler);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int CtlPutIntFn(IntPtr ctl, int val);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int CtlPutBoundsFn(IntPtr ctl, VibeDeckWin32.RECT bounds);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int CtlNoArgFn(IntPtr ctl);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int CtlGetOutPtrFn(IntPtr ctl, out IntPtr ptr);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int Ctl2PutBgFn(IntPtr ctl2, uint color);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int WvNavigateFn(IntPtr wv, [MarshalAs(UnmanagedType.LPWStr)] string uri);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int WvExecScriptFn(IntPtr wv, [MarshalAs(UnmanagedType.LPWStr)] string js, IntPtr handler);
    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int WvAddEventFn(IntPtr wv, IntPtr handler, out long token);

    private readonly string _appUrl;
    private readonly string _userDataDir;
    private readonly string _iconPath;
    private readonly string _appUserModelId;
    private readonly string _relaunchCommand;
    private bool _darkTheme;
    private bool _lastMaximized;
    private IntPtr _env = IntPtr.Zero;
    private IntPtr _controller = IntPtr.Zero;
    private IntPtr _webview = IntPtr.Zero;
    private IntPtr _bigIconHandle = IntPtr.Zero;
    private IntPtr _smallIconHandle = IntPtr.Zero;
    private bool _initialized = false;

    public bool ForceClose = false;
    public Action OnWebViewReady;
    public Action<string> OnWebViewFailed;
    public Action<FormClosingEventArgs> OnUserClosing;

    public VibeDeckWebViewForm(string appUrl, string userDataDir, bool darkTheme, Icon icon, string iconPath, string appUserModelId, string relaunchCommand) {
        _appUrl = appUrl;
        _userDataDir = userDataDir;
        _iconPath = iconPath;
        _appUserModelId = appUserModelId;
        _relaunchCommand = relaunchCommand;
        _darkTheme = darkTheme;
        this.Text = "VibeDeck";
        this.FormBorderStyle = FormBorderStyle.Sizable;
        this.StartPosition = FormStartPosition.CenterScreen;
        this.Size = new Size(1320, 860);
        this.MinimumSize = new Size(920, 620);
        this.BackColor = darkTheme ? Color.FromArgb(6, 9, 17) : Color.FromArgb(244, 246, 250);
        if (icon != null) this.Icon = icon;
    }

    private static T GetVtbl<T>(IntPtr obj, int index) {
        IntPtr vtbl = Marshal.ReadIntPtr(obj);
        IntPtr fn = Marshal.ReadIntPtr(vtbl, index * IntPtr.Size);
        return (T)(object)Marshal.GetDelegateForFunctionPointer(fn, typeof(T));
    }

    private static void ComAddRef(IntPtr obj) {
        if (obj != IntPtr.Zero) GetVtbl<ComAddRefReleaseFn>(obj, 1)(obj);
    }

    private static void ComRelease(IntPtr obj) {
        if (obj != IntPtr.Zero) GetVtbl<ComAddRefReleaseFn>(obj, 2)(obj);
    }

    private static IntPtr ComQueryInterface(IntPtr obj, Guid iid) {
        if (obj == IntPtr.Zero) return IntPtr.Zero;
        IntPtr outPtr;
        int hr = GetVtbl<ComQiFn>(obj, 0)(obj, ref iid, out outPtr);
        return (hr >= 0) ? outPtr : IntPtr.Zero;
    }

    protected override void OnHandleCreated(EventArgs e) {
        base.OnHandleCreated(e);
        ApplyWindowIdentityAndIcons();
        ApplyThemeChrome();
        VibeDeckWin32.SetWindowPos(this.Handle, IntPtr.Zero, 0, 0, 0, 0, SWP_FRAMECHANGED | SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE);
    }

    private void ApplyWindowIdentityAndIcons() {
        if (!this.IsHandleCreated) return;
        string iconResource = (!string.IsNullOrEmpty(_iconPath) && File.Exists(_iconPath)) ? (_iconPath + ",0") : null;
        VibeDeckWin32.ApplyWindowAppIdentity(
            this.Handle,
            string.IsNullOrEmpty(_appUserModelId) ? "VibeDeck.Desktop.App" : _appUserModelId,
            "VibeDeck",
            iconResource,
            _relaunchCommand
        );
        if (!string.IsNullOrEmpty(_iconPath) && File.Exists(_iconPath)) {
            ReleaseNativeIcons();
            try {
                int bigW = VibeDeckWin32.GetSystemMetrics(VibeDeckWin32.SM_CXICON);
                int bigH = VibeDeckWin32.GetSystemMetrics(VibeDeckWin32.SM_CYICON);
                int smallW = VibeDeckWin32.GetSystemMetrics(VibeDeckWin32.SM_CXSMICON);
                int smallH = VibeDeckWin32.GetSystemMetrics(VibeDeckWin32.SM_CYSMICON);
                if (bigW <= 0) bigW = 32;
                if (bigH <= 0) bigH = 32;
                if (smallW <= 0) smallW = 16;
                if (smallH <= 0) smallH = 16;
                _bigIconHandle = VibeDeckWin32.LoadImageW(IntPtr.Zero, _iconPath, VibeDeckWin32.IMAGE_ICON, bigW, bigH, VibeDeckWin32.LR_LOADFROMFILE);
                _smallIconHandle = VibeDeckWin32.LoadImageW(IntPtr.Zero, _iconPath, VibeDeckWin32.IMAGE_ICON, smallW, smallH, VibeDeckWin32.LR_LOADFROMFILE);
                if (_bigIconHandle != IntPtr.Zero) {
                    VibeDeckWin32.SendMessage(this.Handle, VibeDeckWin32.WM_SETICON, new IntPtr(1), _bigIconHandle);
                }
                if (_smallIconHandle != IntPtr.Zero) {
                    VibeDeckWin32.SendMessage(this.Handle, VibeDeckWin32.WM_SETICON, IntPtr.Zero, _smallIconHandle);
                }
            } catch {
                // Fall back to WinForms Icon.
            }
        }
    }

    private void ReleaseNativeIcons() {
        if (_bigIconHandle != IntPtr.Zero) {
            try { VibeDeckWin32.DestroyIcon(_bigIconHandle); } catch { }
            _bigIconHandle = IntPtr.Zero;
        }
        if (_smallIconHandle != IntPtr.Zero) {
            try { VibeDeckWin32.DestroyIcon(_smallIconHandle); } catch { }
            _smallIconHandle = IntPtr.Zero;
        }
    }

    protected override void OnShown(EventArgs e) {
        base.OnShown(e);
        ApplyThemeChrome();
        if (!_initialized) {
            _initialized = true;
            StartWebView2();
        }
    }

    protected override void WndProc(ref Message m) {
        if (m.Msg == WM_NCCALCSIZE && m.WParam != IntPtr.Zero) {
            VibeDeckWin32.NCCALCSIZE_PARAMS nc = (VibeDeckWin32.NCCALCSIZE_PARAMS)Marshal.PtrToStructure(m.LParam, typeof(VibeDeckWin32.NCCALCSIZE_PARAMS));
            if (VibeDeckWin32.IsZoomed(this.Handle)) {
                IntPtr mon = VibeDeckWin32.MonitorFromRect(ref nc.rgrc0, MONITOR_DEFAULTTONEAREST);
                if (mon != IntPtr.Zero) {
                    VibeDeckWin32.MONITORINFO mi = new VibeDeckWin32.MONITORINFO();
                    mi.cbSize = Marshal.SizeOf(typeof(VibeDeckWin32.MONITORINFO));
                    if (VibeDeckWin32.GetMonitorInfo(mon, ref mi)) {
                        nc.rgrc0 = mi.rcWork;
                        Marshal.StructureToPtr(nc, m.LParam, false);
                        m.Result = IntPtr.Zero;
                        return;
                    }
                }
            } else {
                int origTop = nc.rgrc0.Top;
                base.WndProc(ref m);
                nc = (VibeDeckWin32.NCCALCSIZE_PARAMS)Marshal.PtrToStructure(m.LParam, typeof(VibeDeckWin32.NCCALCSIZE_PARAMS));
                nc.rgrc0.Top = origTop;
                Marshal.StructureToPtr(nc, m.LParam, false);
                m.Result = IntPtr.Zero;
                return;
            }
        }
        base.WndProc(ref m);
    }

    protected override void OnVisibleChanged(EventArgs e) {
        base.OnVisibleChanged(e);
        bool show = this.Visible && this.WindowState != FormWindowState.Minimized;
        SetWebViewVisible(show);
        if (show) {
            UpdateWebViewBounds();
        }
    }

    protected override void OnSizeChanged(EventArgs e) {
        base.OnSizeChanged(e);
        if (this.WindowState == FormWindowState.Minimized) {
            SetWebViewVisible(false);
            return;
        }
        if (this.Visible) {
            SetWebViewVisible(true);
            UpdateWebViewBounds();
        }
        bool isMax = this.IsHandleCreated && VibeDeckWin32.IsZoomed(this.Handle);
        if (isMax != _lastMaximized) {
            _lastMaximized = isMax;
            PushWindowStateToPage();
        }
    }

    protected override void OnLocationChanged(EventArgs e) {
        base.OnLocationChanged(e);
        if (_controller != IntPtr.Zero) {
            try { GetVtbl<CtlNoArgFn>(_controller, 23)(_controller); } catch { }
        }
    }

    protected override void OnActivated(EventArgs e) {
        base.OnActivated(e);
        FocusWebView();
    }

    protected override void OnFormClosing(FormClosingEventArgs e) {
        if (!ForceClose && OnUserClosing != null) {
            OnUserClosing(e);
            if (e.Cancel) return;
        }
        base.OnFormClosing(e);
    }

    protected override void OnFormClosed(FormClosedEventArgs e) {
        CleanupWebView();
        ReleaseNativeIcons();
        base.OnFormClosed(e);
    }

    public void SetTheme(bool dark) {
        _darkTheme = dark;
        this.BackColor = dark ? Color.FromArgb(6, 9, 17) : Color.FromArgb(244, 246, 250);
        ApplyThemeChrome();
        ApplyWebViewBackground();
    }

    private void ApplyThemeChrome() {
        if (!this.IsHandleCreated) return;
        int border = _darkTheme ? 0x004A3124 : 0x00E3D8CF;
        try { VibeDeckWin32.ApplyFramelessDwm(this.Handle, _darkTheme, border); } catch { }
    }

    private void SetWebViewVisible(bool visible) {
        if (_controller != IntPtr.Zero) {
            try { GetVtbl<CtlPutIntFn>(_controller, 4)(_controller, visible ? 1 : 0); } catch { }
        }
    }

    public void FocusWebView() {
        if (_controller != IntPtr.Zero) {
            try { GetVtbl<CtlPutIntFn>(_controller, 12)(_controller, 0); } catch { }
        }
    }

    public void RestoreAndFocus() {
        if (!this.Visible) this.Show();
        if (this.WindowState == FormWindowState.Minimized) this.WindowState = FormWindowState.Normal;
        this.Activate();
        VibeDeckWin32.FocusWindow(this.Handle);
        SetWebViewVisible(true);
        UpdateWebViewBounds();
        FocusWebView();
    }

    private void UpdateWebViewBounds() {
        if (_controller == IntPtr.Zero || !this.IsHandleCreated) return;
        Rectangle r = this.ClientRectangle;
        VibeDeckWin32.RECT bounds = new VibeDeckWin32.RECT {
            Left = r.Left,
            Top = r.Top,
            Right = r.Right,
            Bottom = r.Bottom
        };
        try { GetVtbl<CtlPutBoundsFn>(_controller, 6)(_controller, bounds); } catch { }
    }

    private void ApplyWebViewBackground() {
        if (_controller == IntPtr.Zero) return;
        IntPtr ctl2 = ComQueryInterface(_controller, IID_ICoreWebView2Controller2);
        if (ctl2 == IntPtr.Zero) return;
        try {
            // COREWEBVIEW2_COLOR layout: A | (R<<8) | (G<<16) | (B<<24)
            uint col = _darkTheme
                ? (255u | (6u << 8) | (9u << 16) | (17u << 24))
                : (255u | (244u << 8) | (246u << 16) | (250u << 24));
            GetVtbl<Ctl2PutBgFn>(ctl2, 27)(ctl2, col);
        } catch {
            // Ignore on older WebView2 runtime.
        } finally {
            ComRelease(ctl2);
        }
    }

    private void PushWindowStateToPage() {
        if (_webview == IntPtr.Zero) return;
        bool isMax = this.IsHandleCreated && VibeDeckWin32.IsZoomed(this.Handle);
        string script = "if (window.__vibedeckSetMaximized) window.__vibedeckSetMaximized(" + (isMax ? "true" : "false") + ");";
        try {
            GetVtbl<WvExecScriptFn>(_webview, 29)(_webview, script, IntPtr.Zero);
        } catch { }
    }

    private void StartWebView2() {
        try {
            string dllPath = VibeDeckWin32.FindWebView2ClientDll();
            if (string.IsNullOrEmpty(dllPath)) {
                FailWebView("WebView2 Runtime not found");
                return;
            }
            IntPtr hMod = VibeDeckWin32.LoadLibraryW(dllPath);
            if (hMod == IntPtr.Zero) {
                FailWebView("LoadLibraryW failed for " + dllPath);
                return;
            }
            IntPtr proc = VibeDeckWin32.GetProcAddress(hMod, "CreateWebViewEnvironmentWithOptionsInternal");
            if (proc == IntPtr.Zero) {
                FailWebView("CreateWebViewEnvironmentWithOptionsInternal export not found");
                return;
            }
            if (!string.IsNullOrEmpty(_userDataDir)) {
                Directory.CreateDirectory(_userDataDir);
            }
            CreateEnvInternalFn createEnv = (CreateEnvInternalFn)Marshal.GetDelegateForFunctionPointer(proc, typeof(CreateEnvInternalFn));
            VibeDeckComHandler envHandler = new VibeDeckComHandler(delegate(IntPtr hrPtr, IntPtr envPtr) {
                int hr = unchecked((int)hrPtr.ToInt64());
                if (hr < 0 || envPtr == IntPtr.Zero) {
                    FailWebView("CreateEnvironment failed hr=0x" + hr.ToString("X8"));
                    return;
                }
                ComAddRef(envPtr);
                _env = envPtr;
                CreateController();
            });
            int callHr = createEnv(1, 0, _userDataDir, IntPtr.Zero, envHandler.ComPtr);
            envHandler.ReleaseLocal();
            if (callHr < 0) {
                FailWebView("CreateEnvironment call failed hr=0x" + callHr.ToString("X8"));
            }
        } catch (Exception ex) {
            FailWebView(ex.Message);
        }
    }

    private void CreateController() {
        if (_env == IntPtr.Zero || this.IsDisposed || !this.IsHandleCreated) return;
        VibeDeckComHandler ctlHandler = new VibeDeckComHandler(delegate(IntPtr hrPtr, IntPtr ctlPtr) {
            int hr = unchecked((int)hrPtr.ToInt64());
            if (hr < 0 || ctlPtr == IntPtr.Zero) {
                FailWebView("CreateController failed hr=0x" + hr.ToString("X8"));
                return;
            }
            ComAddRef(ctlPtr);
            _controller = ctlPtr;
            IntPtr wvPtr;
            int wvHr = GetVtbl<CtlGetOutPtrFn>(_controller, 25)(_controller, out wvPtr);
            if (wvHr < 0 || wvPtr == IntPtr.Zero) {
                FailWebView("get_CoreWebView2 failed hr=0x" + wvHr.ToString("X8"));
                return;
            }
            _webview = wvPtr;

            IntPtr settingsPtr;
            if (GetVtbl<CtlGetOutPtrFn>(_webview, 3)(_webview, out settingsPtr) >= 0 && settingsPtr != IntPtr.Zero) {
                try {
                    bool allowDevTools = Environment.GetEnvironmentVariable("VIBEDECK_DEVTOOLS") == "1";
                    GetVtbl<CtlPutIntFn>(settingsPtr, 4)(settingsPtr, 1);  // IsScriptEnabled
                    GetVtbl<CtlPutIntFn>(settingsPtr, 6)(settingsPtr, 1);  // IsWebMessageEnabled
                    GetVtbl<CtlPutIntFn>(settingsPtr, 8)(settingsPtr, 1);  // AreDefaultScriptDialogsEnabled
                    GetVtbl<CtlPutIntFn>(settingsPtr, 10)(settingsPtr, 0); // IsStatusBarEnabled
                    GetVtbl<CtlPutIntFn>(settingsPtr, 12)(settingsPtr, allowDevTools ? 1 : 0); // AreDevToolsEnabled
                    GetVtbl<CtlPutIntFn>(settingsPtr, 14)(settingsPtr, 1); // AreDefaultContextMenusEnabled
                } finally {
                    ComRelease(settingsPtr);
                }
            }

            long tok;
            VibeDeckComHandler msgHandler = new VibeDeckComHandler(delegate(IntPtr sender, IntPtr args) {
                IntPtr strPtr;
                if (GetVtbl<CtlGetOutPtrFn>(args, 5)(args, out strPtr) >= 0 && strPtr != IntPtr.Zero) {
                    string text = Marshal.PtrToStringUni(strPtr);
                    Marshal.FreeCoTaskMem(strPtr);
                    HandleWebMessage(text);
                }
            });
            GetVtbl<WvAddEventFn>(_webview, 34)(_webview, msgHandler.ComPtr, out tok);
            msgHandler.ReleaseLocal();

            VibeDeckComHandler newWinHandler = new VibeDeckComHandler(delegate(IntPtr sender, IntPtr args) {
                try { GetVtbl<CtlPutIntFn>(args, 6)(args, 1); } catch { } // put_Handled = true
            });
            GetVtbl<WvAddEventFn>(_webview, 44)(_webview, newWinHandler.ComPtr, out tok);
            newWinHandler.ReleaseLocal();

            ApplyWebViewBackground();
            SetWebViewVisible(this.Visible && this.WindowState != FormWindowState.Minimized);
            UpdateWebViewBounds();
            GetVtbl<WvNavigateFn>(_webview, 5)(_webview, _appUrl);
            FocusWebView();
            if (OnWebViewReady != null) OnWebViewReady();
        });
        int callHr = GetVtbl<EnvCreateControllerFn>(_env, 3)(_env, this.Handle, ctlHandler.ComPtr);
        ctlHandler.ReleaseLocal();
        if (callHr < 0) {
            FailWebView("CreateController call failed hr=0x" + callHr.ToString("X8"));
        }
    }

    private void HandleWebMessage(string msg) {
        if (string.IsNullOrEmpty(msg)) return;
        if (msg == "win:drag") {
            BeginInvoke((MethodInvoker)delegate {
                VibeDeckWin32.ReleaseCapture();
                VibeDeckWin32.SendMessage(this.Handle, WM_NCLBUTTONDOWN, new IntPtr(2), IntPtr.Zero); // HTCAPTION
            });
        } else if (msg == "win:resize-n") {
            BeginInvoke((MethodInvoker)delegate {
                VibeDeckWin32.ReleaseCapture();
                VibeDeckWin32.SendMessage(this.Handle, WM_NCLBUTTONDOWN, new IntPtr(12), IntPtr.Zero); // HTTOP
            });
        } else if (msg == "win:resize-nw") {
            BeginInvoke((MethodInvoker)delegate {
                VibeDeckWin32.ReleaseCapture();
                VibeDeckWin32.SendMessage(this.Handle, WM_NCLBUTTONDOWN, new IntPtr(13), IntPtr.Zero); // HTTOPLEFT
            });
        } else if (msg == "win:resize-ne") {
            BeginInvoke((MethodInvoker)delegate {
                VibeDeckWin32.ReleaseCapture();
                VibeDeckWin32.SendMessage(this.Handle, WM_NCLBUTTONDOWN, new IntPtr(14), IntPtr.Zero); // HTTOPRIGHT
            });
        } else if (msg == "win:minimize") {
            BeginInvoke((MethodInvoker)delegate {
                this.WindowState = FormWindowState.Minimized;
            });
        } else if (msg == "win:toggle-maximize") {
            BeginInvoke((MethodInvoker)delegate {
                this.WindowState = (this.WindowState == FormWindowState.Maximized)
                    ? FormWindowState.Normal
                    : FormWindowState.Maximized;
                PushWindowStateToPage();
            });
        } else if (msg == "win:close") {
            BeginInvoke((MethodInvoker)delegate {
                this.Close();
            });
        } else if (msg == "win:sync-state") {
            BeginInvoke((MethodInvoker)delegate {
                PushWindowStateToPage();
            });
        }
    }

    private void FailWebView(string reason) {
        if (OnWebViewFailed != null) {
            OnWebViewFailed(reason);
        }
    }

    private void CleanupWebView() {
        if (_controller != IntPtr.Zero) {
            try { GetVtbl<CtlNoArgFn>(_controller, 24)(_controller); } catch { } // Close()
            ComRelease(_controller);
            _controller = IntPtr.Zero;
        }
        if (_webview != IntPtr.Zero) {
            ComRelease(_webview);
            _webview = IntPtr.Zero;
        }
        if (_env != IntPtr.Zero) {
            ComRelease(_env);
            _env = IntPtr.Zero;
        }
    }
}

public class VibeDeckTrayMenuForm : Form {
    private sealed class MenuItemSpec {
        public string Id;
        public string Label;
        public int Kind; // 0 = primary, 1 = radio, 2 = danger
        public Rectangle Bounds;
    }

    private bool _dark;
    private string _closeAction;
    private float _scale;
    private float _fontScale;
    private bool _dwmRounded;
    private bool _previewBorder;
    private int _hoverIndex;
    private int _pressedIndex;
    private int _lastDeactivatedTick;

    private MenuItemSpec[] _items;
    private Rectangle _headerRect;
    private int _div1Y;
    private Rectangle _sectionLabelRect;
    private int _div2Y;

    private Font _fontBrand;
    private Font _fontPrimary;
    private Font _fontSection;
    private Font _fontItem;
    private Font _fontItemBold;

    public Action<string> OnActionSelected;

    public VibeDeckTrayMenuForm(bool dark, string closeAction) {
        _dark = dark;
        _closeAction = NormalizeCloseAction(closeAction);
        _scale = 1.0f;
        _fontScale = -1.0f;
        _dwmRounded = false;
        _previewBorder = false;
        _hoverIndex = -1;
        _pressedIndex = -1;
        _lastDeactivatedTick = unchecked(Environment.TickCount - 10000);

        _items = new MenuItemSpec[] {
            new MenuItemSpec { Id = "open", Label = "\u6253\u5f00 VibeDeck", Kind = 0 },
            new MenuItemSpec { Id = "tray", Label = "\u6536\u8fdb\u7cfb\u7edf\u6258\u76d8", Kind = 1 },
            new MenuItemSpec { Id = "ask",  Label = "\u6bcf\u6b21\u5173\u95ed\u8be2\u95ee", Kind = 1 },
            new MenuItemSpec { Id = "exit", Label = "\u76f4\u63a5\u9000\u51fa\u7a0b\u5e8f", Kind = 1 },
            new MenuItemSpec { Id = "quit", Label = "\u9000\u51fa VibeDeck", Kind = 2 }
        };

        this.AutoScaleMode = AutoScaleMode.None;
        this.FormBorderStyle = FormBorderStyle.None;
        this.ShowInTaskbar = false;
        this.TopMost = true;
        this.StartPosition = FormStartPosition.Manual;
        this.KeyPreview = true;
        this.DoubleBuffered = true;
        this.SetStyle(
            ControlStyles.UserPaint |
            ControlStyles.AllPaintingInWmPaint |
            ControlStyles.OptimizedDoubleBuffer |
            ControlStyles.ResizeRedraw,
            true
        );

        UpdateBackColor();
        RebuildLayout();
    }

    protected override CreateParams CreateParams {
        get {
            CreateParams cp = base.CreateParams;
            cp.ExStyle |= 0x00000080; // WS_EX_TOOLWINDOW
            cp.ClassStyle |= 0x00020000; // CS_DROPSHADOW
            return cp;
        }
    }

    private static string NormalizeCloseAction(string action) {
        if (action == "tray" || action == "ask" || action == "exit") return action;
        return "ask";
    }

    private int S(double px) {
        return (int)Math.Round(px * _scale);
    }

    private float Sf(double px) {
        return (float)(px * _scale);
    }

    private void UpdateBackColor() {
        this.BackColor = _dark ? Color.FromArgb(11, 16, 27) : Color.FromArgb(255, 255, 255);
    }

    private void EnsureFonts() {
        if (Math.Abs(_fontScale - _scale) < 0.01f && _fontItem != null) return;
        DisposeFonts();
        _fontScale = _scale;
        _fontBrand    = new Font("Microsoft YaHei UI", (float)Math.Max(10.0, 12.5 * _scale), FontStyle.Bold, GraphicsUnit.Pixel);
        _fontPrimary  = new Font("Microsoft YaHei UI", (float)Math.Max(10.0, 13.0 * _scale), FontStyle.Bold, GraphicsUnit.Pixel);
        _fontSection  = new Font("Microsoft YaHei UI", (float)Math.Max(9.5,  11.0 * _scale), FontStyle.Regular, GraphicsUnit.Pixel);
        _fontItem     = new Font("Microsoft YaHei UI", (float)Math.Max(10.0, 12.8 * _scale), FontStyle.Regular, GraphicsUnit.Pixel);
        _fontItemBold = new Font("Microsoft YaHei UI", (float)Math.Max(10.0, 12.8 * _scale), FontStyle.Bold, GraphicsUnit.Pixel);
    }

    private void DisposeFonts() {
        if (_fontBrand != null) { _fontBrand.Dispose(); _fontBrand = null; }
        if (_fontPrimary != null) { _fontPrimary.Dispose(); _fontPrimary = null; }
        if (_fontSection != null) { _fontSection.Dispose(); _fontSection = null; }
        if (_fontItem != null) { _fontItem.Dispose(); _fontItem = null; }
        if (_fontItemBold != null) { _fontItemBold.Dispose(); _fontItemBold = null; }
    }

    private void RebuildLayout() {
        EnsureFonts();
        int width = S(244);
        int padX = S(8);
        int rowW = width - padX * 2;
        int y = 0;

        int headerH = S(42);
        _headerRect = new Rectangle(0, 0, width, headerH);
        y = headerH + S(6);

        int openH = S(38);
        _items[0].Bounds = new Rectangle(padX, y, rowW, openH);
        y += openH + S(6);

        _div1Y = y;
        y += S(5);

        int secH = S(20);
        _sectionLabelRect = new Rectangle(S(16), y, width - S(32), secH);
        y += secH + S(4);

        int radioH = S(34);
        int radioGap = S(2);
        for (int i = 1; i <= 3; i++) {
            _items[i].Bounds = new Rectangle(padX, y, rowW, radioH);
            y += radioH;
            if (i < 3) y += radioGap;
        }

        y += S(6);
        _div2Y = y;
        y += S(6);

        int quitH = S(38);
        _items[4].Bounds = new Rectangle(padX, y, rowW, quitH);
        y += quitH + S(8);

        Size nextSize = new Size(width, y);
        if (this.Size != nextSize) {
            this.Size = nextSize;
        }
        if (this.ClientSize != nextSize) {
            this.ClientSize = nextSize;
        }
    }

    private void ApplyDwm() {
        if (!this.IsHandleCreated) return;
        int borderBgr = _dark ? 0x004A3124 : 0x00DFD1C5;
        _dwmRounded = VibeDeckWin32.ApplyPopupDwm(this.Handle, _dark, borderBgr);
    }

    public void SetTheme(bool dark) {
        if (_dark == dark) return;
        _dark = dark;
        UpdateBackColor();
        ApplyDwm();
        Invalidate();
    }

    public void SetCloseAction(string action) {
        string next = NormalizeCloseAction(action);
        if (_closeAction == next) return;
        _closeAction = next;
        Invalidate();
    }

    public void SetPreviewState(int hoverIndex, float scale, bool drawBorder) {
        if (!this.IsHandleCreated) {
            IntPtr created = this.Handle;
            if (created == IntPtr.Zero) return;
        }
        if (scale >= 0.75f && scale <= 3.0f) {
            _scale = scale;
        }
        _previewBorder = drawBorder;
        _hoverIndex = (hoverIndex >= -1 && hoverIndex < _items.Length) ? hoverIndex : -1;
        _pressedIndex = -1;
        RebuildLayout();
        Invalidate();
    }

    public void ShowNearPoint(Point screenPt) {
        if (this.Visible) {
            this.Hide();
            return;
        }
        int elapsed = unchecked(Environment.TickCount - _lastDeactivatedTick);
        if (elapsed >= 0 && elapsed < 180) {
            return;
        }

        if (!this.IsHandleCreated) {
            IntPtr created = this.Handle;
            if (created == IntPtr.Zero) return;
        }

        // Move near target screen first so Per-Monitor DPI query matches the active display.
        this.Location = screenPt;
        float nextScale = VibeDeckWin32.GetWindowScale(this.Handle);
        if (Math.Abs(nextScale - _scale) > 0.01f) {
            _scale = nextScale;
        }
        RebuildLayout();

        Screen scr = Screen.FromPoint(screenPt);
        Rectangle work = scr.WorkingArea;
        int margin = S(8);
        int w = this.Width;
        int h = this.Height;

        int x = screenPt.X - w + S(20);
        if (x < work.Left + margin) x = screenPt.X - S(16);
        if (x + w > work.Right - margin) x = work.Right - w - margin;
        if (x < work.Left + margin) x = work.Left + margin;

        int y = screenPt.Y - h - S(10);
        if (y < work.Top + margin) {
            y = screenPt.Y + S(10);
        }
        if (y + h > work.Bottom - margin) {
            y = work.Bottom - h - margin;
        }
        if (y < work.Top + margin) {
            y = work.Top + margin;
        }

        _hoverIndex = -1;
        _pressedIndex = -1;
        this.Location = new Point(x, y);
        ApplyDwm();
        this.Show();
        this.Activate();
        VibeDeckWin32.SetForegroundWindow(this.Handle);
        this.Invalidate();
    }

    protected override void OnHandleCreated(EventArgs e) {
        base.OnHandleCreated(e);
        float nextScale = VibeDeckWin32.GetWindowScale(this.Handle);
        if (Math.Abs(nextScale - _scale) > 0.01f) {
            _scale = nextScale;
            RebuildLayout();
        }
        ApplyDwm();
    }

    protected override void OnDeactivate(EventArgs e) {
        base.OnDeactivate(e);
        _lastDeactivatedTick = Environment.TickCount;
        _hoverIndex = -1;
        _pressedIndex = -1;
        if (this.Visible) {
            this.Hide();
        }
    }

    protected override void WndProc(ref Message m) {
        const int WM_DPICHANGED = 0x02E0;
        if (m.Msg == WM_DPICHANGED) {
            int dpi = (int)(m.WParam.ToInt64() & 0xFFFF);
            if (dpi >= 72 && dpi <= 480) {
                _scale = dpi / 96.0f;
                RebuildLayout();
                Invalidate();
            }
        }
        base.WndProc(ref m);
    }

    private int HitTestItem(Point pt) {
        for (int i = 0; i < _items.Length; i++) {
            if (_items[i].Bounds.Contains(pt)) return i;
        }
        return -1;
    }

    protected override void OnMouseMove(MouseEventArgs e) {
        base.OnMouseMove(e);
        int idx = HitTestItem(e.Location);
        if (idx != _hoverIndex) {
            _hoverIndex = idx;
            this.Cursor = (idx >= 0) ? Cursors.Hand : Cursors.Default;
            Invalidate();
        }
    }

    protected override void OnMouseLeave(EventArgs e) {
        base.OnMouseLeave(e);
        if (_hoverIndex != -1 || _pressedIndex != -1) {
            _hoverIndex = -1;
            _pressedIndex = -1;
            this.Cursor = Cursors.Default;
            Invalidate();
        }
    }

    protected override void OnMouseDown(MouseEventArgs e) {
        base.OnMouseDown(e);
        if (e.Button != MouseButtons.Left) return;
        int idx = HitTestItem(e.Location);
        if (idx != _pressedIndex) {
            _pressedIndex = idx;
            Invalidate();
        }
    }

    protected override void OnMouseUp(MouseEventArgs e) {
        base.OnMouseUp(e);
        if (e.Button != MouseButtons.Left) return;
        int idx = HitTestItem(e.Location);
        bool shouldInvoke = (idx >= 0 && idx == _pressedIndex);
        _pressedIndex = -1;
        if (shouldInvoke) {
            TriggerItem(idx);
        } else {
            Invalidate();
        }
    }

    protected override void OnKeyDown(KeyEventArgs e) {
        base.OnKeyDown(e);
        if (e.KeyCode == Keys.Escape) {
            e.Handled = true;
            this.Hide();
            return;
        }
        if (e.KeyCode == Keys.Down) {
            e.Handled = true;
            _hoverIndex = (_hoverIndex + 1) % _items.Length;
            Invalidate();
            return;
        }
        if (e.KeyCode == Keys.Up) {
            e.Handled = true;
            _hoverIndex = (_hoverIndex <= 0) ? (_items.Length - 1) : (_hoverIndex - 1);
            Invalidate();
            return;
        }
        if (e.KeyCode == Keys.Enter || e.KeyCode == Keys.Space) {
            e.Handled = true;
            if (_hoverIndex >= 0 && _hoverIndex < _items.Length) {
                TriggerItem(_hoverIndex);
            }
        }
    }

    private void TriggerItem(int index) {
        if (index < 0 || index >= _items.Length) return;
        string actionId = _items[index].Id;
        this.Hide();
        if (OnActionSelected != null) {
            OnActionSelected(actionId);
        }
    }

    private static GraphicsPath CreateRoundedRectPath(RectangleF rect, float radius) {
        GraphicsPath path = new GraphicsPath();
        float d = radius * 2.0f;
        if (d <= 0.5f) {
            path.AddRectangle(rect);
            return path;
        }
        if (d > rect.Width) d = rect.Width;
        if (d > rect.Height) d = rect.Height;
        path.AddArc(rect.X, rect.Y, d, d, 180, 90);
        path.AddArc(rect.Right - d, rect.Y, d, d, 270, 90);
        path.AddArc(rect.Right - d, rect.Bottom - d, d, d, 0, 90);
        path.AddArc(rect.X, rect.Bottom - d, d, d, 90, 90);
        path.CloseFigure();
        return path;
    }

    private void DrawBrandEmblem(Graphics g, float x, float y, float size) {
        float u = size / 28.0f;
        RectangleF box = new RectangleF(x + 0.75f * u, y + 0.75f * u, 26.5f * u, 26.5f * u);
        using (GraphicsPath boxPath = CreateRoundedRectPath(box, 6.0f * u))
        using (SolidBrush boxFill = new SolidBrush(Color.FromArgb(7, 11, 20)))
        using (Pen boxStroke = new Pen(_dark ? Color.FromArgb(38, 52, 78) : Color.FromArgb(36, 49, 74), Math.Max(1.0f, 1.2f * u))) {
            g.FillPath(boxFill, boxPath);
            g.DrawPath(boxStroke, boxPath);
        }

        float cx = x + 14.0f * u;
        float cy = y + 14.0f * u;

        // Outer faint orbit ring
        float rOuter = 9.2f * u;
        using (Pen outerPen = new Pen(Color.FromArgb(62, 238, 242, 250), Math.Max(0.8f, 0.9f * u))) {
            g.DrawEllipse(outerPen, cx - rOuter, cy - rOuter, rOuter * 2.0f, rOuter * 2.0f);
        }

        // Inner amber dashed orbit ring
        float rInner = 5.4f * u;
        using (Pen innerPen = new Pen(Color.FromArgb(210, 224, 152, 88), Math.Max(0.9f, 1.0f * u))) {
            innerPen.DashPattern = new float[] { 2.4f, 2.0f };
            g.DrawEllipse(innerPen, cx - rInner, cy - rInner, rInner * 2.0f, rInner * 2.0f);
        }

        // 4-point Polaris star
        PointF[] star = new PointF[] {
            new PointF(x + 14.0f * u, y + 5.2f * u),
            new PointF(x + 15.5f * u, y + 12.5f * u),
            new PointF(x + 22.8f * u, y + 14.0f * u),
            new PointF(x + 15.5f * u, y + 15.5f * u),
            new PointF(x + 14.0f * u, y + 22.8f * u),
            new PointF(x + 12.5f * u, y + 15.5f * u),
            new PointF(x + 5.2f * u,  y + 14.0f * u),
            new PointF(x + 12.5f * u, y + 12.5f * u)
        };
        using (SolidBrush starBrush = new SolidBrush(Color.FromArgb(238, 242, 250))) {
            g.FillPolygon(starBrush, star);
        }

        // Dark core dot
        float coreR = 1.2f * u;
        using (SolidBrush coreBrush = new SolidBrush(Color.FromArgb(7, 11, 20))) {
            g.FillEllipse(coreBrush, cx - coreR, cy - coreR, coreR * 2.0f, coreR * 2.0f);
        }

        // Companion amber & sky stars
        float ambR = 2.1f * u;
        using (SolidBrush ambBrush = new SolidBrush(Color.FromArgb(224, 152, 88))) {
            g.FillEllipse(ambBrush, x + 20.5f * u - ambR, y + 7.5f * u - ambR, ambR * 2.0f, ambR * 2.0f);
        }
        float skyR = 1.5f * u;
        using (SolidBrush skyBrush = new SolidBrush(Color.FromArgb(119, 187, 221))) {
            g.FillEllipse(skyBrush, x + 7.5f * u - skyR, y + 20.5f * u - skyR, skyR * 2.0f, skyR * 2.0f);
        }
    }

    private void DrawMyGoMarks(Graphics g, float startX, float centerY) {
        Color[] colors = _dark
            ? new Color[] {
                Color.FromArgb(110, 192, 232), // Tomori
                Color.FromArgb(255, 123, 141), // Anon
                Color.FromArgb(110, 212, 138), // Rana
                Color.FromArgb(232, 188, 98),  // Soyo
                Color.FromArgb(154, 152, 212)  // Taki
            }
            : new Color[] {
                Color.FromArgb(28, 108, 161),
                Color.FromArgb(198, 56, 79),
                Color.FromArgb(30, 122, 69),
                Color.FromArgb(166, 109, 12),
                Color.FromArgb(89, 87, 150)
            };

        float barH = Sf(10.0);
        float slant = Sf(1.6);
        float step = Sf(4.6);
        float penW = Math.Max(1.4f, Sf(1.75));
        float topY = centerY - barH * 0.5f;
        float botY = centerY + barH * 0.5f;

        for (int i = 0; i < colors.Length; i++) {
            float bx = startX + i * step;
            using (Pen p = new Pen(colors[i], penW)) {
                p.StartCap = LineCap.Round;
                p.EndCap = LineCap.Round;
                g.DrawLine(p, bx + slant, topY, bx, botY);
            }
        }
    }

    private void DrawAstrolabeIcon(Graphics g, float cx, float cy, Color color) {
        float rOuter = Sf(6.2);
        float rInner = Sf(2.4);
        float penW = Math.Max(1.2f, Sf(1.35));
        using (Pen p = new Pen(color, penW)) {
            p.StartCap = LineCap.Round;
            p.EndCap = LineCap.Round;
            g.DrawEllipse(p, cx - rOuter, cy - rOuter, rOuter * 2.0f, rOuter * 2.0f);
            g.DrawEllipse(p, cx - rInner, cy - rInner, rInner * 2.0f, rInner * 2.0f);
            g.DrawLine(p, cx, cy - rOuter, cx, cy - rInner - Sf(1.0));
            g.DrawLine(p, cx, cy + rInner + Sf(1.0), cx, cy + rOuter);
        }
    }

    private void DrawChevronRight(Graphics g, float cx, float cy, Color color) {
        float w = Sf(3.0);
        float h = Sf(3.8);
        using (Pen p = new Pen(color, Math.Max(1.2f, Sf(1.3)))) {
            p.StartCap = LineCap.Round;
            p.EndCap = LineCap.Round;
            p.LineJoin = LineJoin.Round;
            g.DrawLines(p, new PointF[] {
                new PointF(cx - w * 0.5f, cy - h),
                new PointF(cx + w * 0.8f, cy),
                new PointF(cx - w * 0.5f, cy + h)
            });
        }
    }

    private void DrawRadioReticle(Graphics g, float cx, float cy, bool active, bool hovered, Color accent, Color inactiveStroke) {
        float rOuter = Sf(5.8);
        float penW = Math.Max(1.2f, Sf(1.35));
        Color ringColor = active ? accent : (hovered ? Color.FromArgb(200, accent) : inactiveStroke);
        using (Pen p = new Pen(ringColor, penW)) {
            g.DrawEllipse(p, cx - rOuter, cy - rOuter, rOuter * 2.0f, rOuter * 2.0f);
        }
        if (active) {
            float rCore = Sf(2.6);
            using (SolidBrush b = new SolidBrush(accent)) {
                g.FillEllipse(b, cx - rCore, cy - rCore, rCore * 2.0f, rCore * 2.0f);
            }
        }
    }

    private void DrawPowerIcon(Graphics g, float cx, float cy, Color color) {
        float r = Sf(5.6);
        float penW = Math.Max(1.2f, Sf(1.4));
        using (Pen p = new Pen(color, penW)) {
            p.StartCap = LineCap.Round;
            p.EndCap = LineCap.Round;
            g.DrawArc(p, cx - r, cy - r, r * 2.0f, r * 2.0f, -52.0f, 284.0f);
            g.DrawLine(p, cx, cy - r - Sf(0.9), cx, cy - Sf(0.6));
        }
    }

    protected override void OnPaint(PaintEventArgs e) {
        base.OnPaint(e);
        EnsureFonts();
        Graphics g = e.Graphics;
        g.SmoothingMode = SmoothingMode.AntiAlias;
        g.PixelOffsetMode = PixelOffsetMode.HighQuality;

        Color bgSurface    = _dark ? Color.FromArgb(11, 16, 27)   : Color.FromArgb(255, 255, 255);
        Color bgHeader     = _dark ? Color.FromArgb(6, 9, 17)     : Color.FromArgb(244, 246, 250);
        Color borderOuter  = _dark ? Color.FromArgb(36, 49, 74)   : Color.FromArgb(197, 209, 223);
        Color dividerColor = _dark ? Color.FromArgb(28, 37, 56)   : Color.FromArgb(228, 235, 242);
        Color fgPrimary    = _dark ? Color.FromArgb(238, 242, 250): Color.FromArgb(16, 27, 43);
        Color fgSecondary  = _dark ? Color.FromArgb(190, 204, 224): Color.FromArgb(53, 73, 98);
        Color fgMuted      = _dark ? Color.FromArgb(124, 143, 171): Color.FromArgb(100, 120, 143);
        Color accent       = _dark ? Color.FromArgb(224, 152, 88) : Color.FromArgb(196, 93, 49);
        Color hoverBg      = _dark ? Color.FromArgb(21, 31, 52)   : Color.FromArgb(238, 243, 249);
        Color hoverBorder  = _dark ? Color.FromArgb(39, 58, 92)   : Color.FromArgb(210, 223, 238);
        Color activeBg     = _dark ? Color.FromArgb(16, 24, 41)   : Color.FromArgb(246, 249, 253);
        Color radioOffRing = _dark ? Color.FromArgb(62, 79, 108)  : Color.FromArgb(176, 191, 208);
        Color dangerIdle   = _dark ? Color.FromArgb(182, 196, 216): Color.FromArgb(71, 90, 114);
        Color dangerHover  = _dark ? Color.FromArgb(39, 21, 32)   : Color.FromArgb(253, 241, 243);
        Color dangerBorder = _dark ? Color.FromArgb(94, 40, 58)   : Color.FromArgb(233, 188, 196);
        Color dangerText   = _dark ? Color.FromArgb(255, 123, 141): Color.FromArgb(198, 56, 79);

        using (SolidBrush bgBrush = new SolidBrush(bgSurface)) {
            g.FillRectangle(bgBrush, this.ClientRectangle);
        }

        // Header strip
        using (SolidBrush hdrBrush = new SolidBrush(bgHeader)) {
            g.FillRectangle(hdrBrush, _headerRect);
        }
        using (Pen hdrLine = new Pen(dividerColor, 1.0f)) {
            g.DrawLine(hdrLine, 0, _headerRect.Bottom - 1, this.ClientSize.Width, _headerRect.Bottom - 1);
        }

        float emblemSize = Sf(18.0);
        float emblemX = Sf(14.0);
        float emblemY = (_headerRect.Height - emblemSize) * 0.5f;
        DrawBrandEmblem(g, emblemX, emblemY, emblemSize);

        Rectangle brandRect = new Rectangle(S(39), 0, S(130), _headerRect.Height);
        TextFormatFlags textFlags = TextFormatFlags.Left | TextFormatFlags.VerticalCenter | TextFormatFlags.NoPrefix | TextFormatFlags.SingleLine;
        TextRenderer.DrawText(g, "VibeDeck", _fontBrand, brandRect, fgPrimary, textFlags);

        DrawMyGoMarks(g, this.ClientSize.Width - Sf(36.0), _headerRect.Height * 0.5f);

        // Dividers
        using (Pen divPen = new Pen(dividerColor, 1.0f)) {
            g.DrawLine(divPen, S(14), _div1Y, this.ClientSize.Width - S(14), _div1Y);
            g.DrawLine(divPen, S(14), _div2Y, this.ClientSize.Width - S(14), _div2Y);
        }

        // Section label: 关闭窗口时
        TextRenderer.DrawText(g, "\u5173\u95ed\u7a97\u53e3\u65f6", _fontSection, _sectionLabelRect, fgMuted, textFlags);

        // Menu items
        float radius = Sf(6.0);
        for (int i = 0; i < _items.Length; i++) {
            MenuItemSpec item = _items[i];
            Rectangle r = item.Bounds;
            bool isHover = (i == _hoverIndex);
            bool isActiveRadio = (item.Kind == 1 && _closeAction == item.Id);
            bool isDanger = (item.Kind == 2);

            if (isHover) {
                RectangleF pill = new RectangleF(r.X + 0.5f, r.Y + 0.5f, r.Width - 1.0f, r.Height - 1.0f);
                using (GraphicsPath path = CreateRoundedRectPath(pill, radius))
                using (SolidBrush fill = new SolidBrush(isDanger ? dangerHover : hoverBg))
                using (Pen stroke = new Pen(isDanger ? dangerBorder : hoverBorder, 1.0f)) {
                    g.FillPath(fill, path);
                    g.DrawPath(stroke, path);
                }
            } else if (isActiveRadio) {
                RectangleF pill = new RectangleF(r.X + 0.5f, r.Y + 0.5f, r.Width - 1.0f, r.Height - 1.0f);
                using (GraphicsPath path = CreateRoundedRectPath(pill, radius))
                using (SolidBrush fill = new SolidBrush(activeBg)) {
                    g.FillPath(fill, path);
                }
            }

            float iconCx = r.X + Sf(17.0);
            float iconCy = r.Y + r.Height * 0.5f;
            Rectangle labelRect = new Rectangle(r.X + S(33), r.Y, r.Width - S(52), r.Height);

            if (item.Kind == 0) {
                DrawAstrolabeIcon(g, iconCx, iconCy, accent);
                TextRenderer.DrawText(g, item.Label, _fontPrimary, labelRect, fgPrimary, textFlags);
                DrawChevronRight(g, r.Right - Sf(14.0), iconCy, isHover ? accent : fgMuted);
            } else if (item.Kind == 1) {
                DrawRadioReticle(g, iconCx, iconCy, isActiveRadio, isHover, accent, radioOffRing);
                Font f = isActiveRadio ? _fontItemBold : _fontItem;
                Color c = (isActiveRadio || isHover) ? fgPrimary : fgSecondary;
                TextRenderer.DrawText(g, item.Label, f, labelRect, c, textFlags);
            } else {
                Color c = isHover ? dangerText : dangerIdle;
                DrawPowerIcon(g, iconCx, iconCy, c);
                TextRenderer.DrawText(g, item.Label, isHover ? _fontItemBold : _fontItem, labelRect, c, textFlags);
            }
        }

        // Paint crisp outer 1px border on pre-Win11 or during offscreen preview capture.
        if (!_dwmRounded || _previewBorder) {
            using (Pen borderPen = new Pen(borderOuter, 1.0f)) {
                g.DrawRectangle(borderPen, 0, 0, this.ClientSize.Width - 1, this.ClientSize.Height - 1);
            }
        }
    }

    protected override void Dispose(bool disposing) {
        if (disposing) {
            DisposeFonts();
        }
        base.Dispose(disposing);
    }
}
'@

[VibeDeckWin32]::EnablePerMonitorDpi()
if (-not [string]::IsNullOrWhiteSpace($AppUserModelId)) {
    try { [void][VibeDeckWin32]::SetCurrentProcessExplicitAppUserModelID($AppUserModelId) } catch { }
}
[System.Windows.Forms.Application]::EnableVisualStyles()
[System.Windows.Forms.Application]::SetCompatibleTextRenderingDefault($false)

function Emit-Event([hashtable]$Payload) {
    $line = ($Payload | ConvertTo-Json -Compress -Depth 6)
    [Console]::Out.WriteLine($line)
    [Console]::Out.Flush()
}

$script:CloseAction = if ($InitialCloseAction -in @('ask', 'tray', 'exit')) { $InitialCloseAction } else { 'ask' }
$script:Theme = if ($InitialTheme -eq 'light') { 'light' } else { 'dark' }
$script:BalloonShown = $false
$script:PromptOpen = $false
$script:WebViewMode = -not [string]::IsNullOrWhiteSpace($AppUrl)
$script:MainForm = $null
$script:TrayMenu = $null

# Load MyGO!!!!! icon once for both Tray and Frameless Window
$appIcon = [System.Drawing.SystemIcons]::Application
if (Test-Path -LiteralPath $IconPath -PathType Leaf) {
    try {
        $appIcon = New-Object System.Drawing.Icon($IconPath)
    } catch {
        $appIcon = [System.Drawing.SystemIcons]::Application
    }
}

# Build System Tray NotifyIcon & VibeDeck Maisei Planetarium flyout menu
$tray = New-Object System.Windows.Forms.NotifyIcon
$tray.Text = 'VibeDeck - MyGO!!!!! 工作台'
$tray.Icon = $appIcon
$tray.ContextMenuStrip = $null
$tray.Visible = $true

$script:TrayMenu = New-Object VibeDeckTrayMenuForm(($script:Theme -ne 'light'), $script:CloseAction)

function Sync-MenuChecks {
    if ($script:TrayMenu -and -not $script:TrayMenu.IsDisposed) {
        $script:TrayMenu.SetCloseAction($script:CloseAction)
    }
}
Sync-MenuChecks

function Show-TrayBalloon([bool]$Force = $false, [string]$Text = '') {
    if (-not $script:BalloonShown -or $Force) {
        $script:BalloonShown = $true
        $tray.BalloonTipTitle = 'VibeDeck 已收进系统托盘'
        $tray.BalloonTipText  = if ($Text) { $Text } else { '单击任务栏托盘图标可瞬间恢复窗口，右键可退出或切换关闭方式。' }
        $tray.ShowBalloonTip(3000)
    }
}

function Apply-ThemeToWindows {
    $isDark = ($script:Theme -ne 'light')
    if ($script:TrayMenu -and -not $script:TrayMenu.IsDisposed) {
        $script:TrayMenu.SetTheme($isDark)
    }
    if ($script:MainForm -and -not $script:MainForm.IsDisposed) {
        $script:MainForm.SetTheme($isDark)
        return
    }
    $wins = [VibeDeckWin32]::FindVibeDeckWindows()
    if ($wins.Length -eq 0) { return }
    $cap    = if ($isDark) { 0x001B100B } else { 0x00FAF6F4 }
    $txt    = if ($isDark) { 0x00FAF2EE } else { 0x002B1B10 }
    $border = if ($isDark) { 0x004A3124 } else { 0x00E3D8CF }
    foreach ($w in $wins) {
        try { [VibeDeckWin32]::ApplyCaptionColor($w, $isDark, $cap, $txt, $border) } catch { }
    }
}

function Show-ClosePromptDialog([bool]$InlineWebView = $false) {
    if ($script:PromptOpen) { return }
    if ($script:TrayMenu -and -not $script:TrayMenu.IsDisposed -and $script:TrayMenu.Visible) {
        $script:TrayMenu.Hide()
    }
    $script:PromptOpen = $true
    try {
        $isDark = ($script:Theme -ne 'light')
        $bgColor     = if ($isDark) { [Drawing.Color]::FromArgb(11, 16, 27) }    else { [Drawing.Color]::FromArgb(244, 246, 250) }
        $fgColor     = if ($isDark) { [Drawing.Color]::FromArgb(238, 242, 250) } else { [Drawing.Color]::FromArgb(16, 27, 43) }
        $mutedColor  = if ($isDark) { [Drawing.Color]::FromArgb(142, 160, 186) } else { [Drawing.Color]::FromArgb(92, 112, 133) }
        $btnPrimary  = if ($isDark) { [Drawing.Color]::FromArgb(224, 152, 88) }  else { [Drawing.Color]::FromArgb(16, 27, 43) }
        $btnPrimText = if ($isDark) { [Drawing.Color]::FromArgb(6, 9, 17) }      else { [Drawing.Color]::White }
        $btnGhostBg  = if ($isDark) { [Drawing.Color]::FromArgb(17, 24, 40) }    else { [Drawing.Color]::FromArgb(255, 255, 255) }
        $borderColor = if ($isDark) { [Drawing.Color]::FromArgb(36, 49, 74) }    else { [Drawing.Color]::FromArgb(207, 216, 227) }

        $form = New-Object System.Windows.Forms.Form
        $dlgFonts = New-Object System.Collections.Generic.List[System.Drawing.Font]
        try {
            $form.AutoScaleMode = [System.Windows.Forms.AutoScaleMode]::None
            $form.Text = '关闭 VibeDeck'
            $form.FormBorderStyle = [System.Windows.Forms.FormBorderStyle]::FixedDialog
            $form.MaximizeBox = $false
            $form.MinimizeBox = $false
            $form.StartPosition = if ($InlineWebView -and $script:MainForm -and $script:MainForm.Visible) {
                [System.Windows.Forms.FormStartPosition]::CenterParent
            } else {
                [System.Windows.Forms.FormStartPosition]::CenterScreen
            }
            $form.TopMost = -not $InlineWebView
            $form.BackColor = $bgColor
            $form.ForeColor = $fgColor
            if ($appIcon) { $form.Icon = $appIcon }

            $scale = [VibeDeckWin32]::GetWindowScale($form.Handle)
            $sc = { param([double]$px) [int][Math]::Round($px * $scale) }
            $mkFont = {
                param([double]$px, [System.Drawing.FontStyle]$style = [System.Drawing.FontStyle]::Regular)
                $f = New-Object System.Drawing.Font('Microsoft YaHei UI', [float][Math]::Max(10.0, $px * $scale), $style, [System.Drawing.GraphicsUnit]::Pixel)
                $dlgFonts.Add($f)
                return $f
            }

            $form.ClientSize = New-Object System.Drawing.Size((& $sc 420), (& $sc 190))
            $form.Font = & $mkFont 13 ([System.Drawing.FontStyle]::Regular)

            $form.Add_Shown({
                param($s, $e)
                $dark = ($script:Theme -ne 'light')
                $cap    = if ($dark) { 0x001B100B } else { 0x00FAF6F4 }
                $txt    = if ($dark) { 0x00FAF2EE } else { 0x002B1B10 }
                $border = if ($dark) { 0x004A3124 } else { 0x00E3D8CF }
                $iconRes = if ($script:IconPath -and (Test-Path -LiteralPath $script:IconPath -PathType Leaf)) { "$($script:IconPath),0" } else { '' }
                try { [VibeDeckWin32]::ApplyWindowAppIdentity($s.Handle, $script:AppUserModelId, 'VibeDeck', $iconRes, $script:RelaunchCommand) } catch { }
                try { [VibeDeckWin32]::ApplyCaptionColor($s.Handle, $dark, $cap, $txt, $border) } catch { }
                # Override STARTUPINFO SW_HIDE on first window shown in tray-only/Edge mode.
                try { [void][VibeDeckWin32]::ShowWindow($s.Handle, 5) } catch { }
                try { [void][VibeDeckWin32]::SetForegroundWindow($s.Handle) } catch { }
                $s.Activate()
            })

            # Five-color MyGO!!!!! top accent bar (mineral pigments, 2px slim)
            $memberColors = @(
                [Drawing.Color]::FromArgb(110, 192, 232),
                [Drawing.Color]::FromArgb(255, 123, 141),
                [Drawing.Color]::FromArgb(110, 212, 138),
                [Drawing.Color]::FromArgb(232, 188, 98),
                [Drawing.Color]::FromArgb(154, 152, 212)
            )
            $segW = & $sc 84
            $segH = [Math]::Max(2, (& $sc 2))
            for ($i = 0; $i -lt 5; $i++) {
                $seg = New-Object System.Windows.Forms.Panel
                $seg.BackColor = $memberColors[$i]
                $seg.Location = New-Object System.Drawing.Point(($i * $segW), 0)
                $seg.Size = New-Object System.Drawing.Size($segW, $segH)
                $form.Controls.Add($seg)
            }

            $lblTitle = New-Object System.Windows.Forms.Label
            $lblTitle.Text = '关闭窗口时，希望如何处理 VibeDeck？'
            $lblTitle.Font = & $mkFont 14.5 ([System.Drawing.FontStyle]::Bold)
            $lblTitle.Location = New-Object System.Drawing.Point((& $sc 22), (& $sc 22))
            $lblTitle.Size = New-Object System.Drawing.Size((& $sc 376), (& $sc 26))
            $form.Controls.Add($lblTitle)

            $lblSub = New-Object System.Windows.Forms.Label
            $lblSub.Text = '收进系统托盘后可瞬间恢复窗口，随时右键托盘图标彻底退出。'
            $lblSub.ForeColor = $mutedColor
            $lblSub.Font = & $mkFont 12 ([System.Drawing.FontStyle]::Regular)
            $lblSub.Location = New-Object System.Drawing.Point((& $sc 22), (& $sc 52))
            $lblSub.Size = New-Object System.Drawing.Size((& $sc 376), (& $sc 36))
            $form.Controls.Add($lblSub)

            $chkRemember = New-Object System.Windows.Forms.CheckBox
            $chkRemember.Text = '记住我的选择（可在「设置 → 外观与窗口行为」随时修改）'
            $chkRemember.ForeColor = $mutedColor
            $chkRemember.Font = & $mkFont 12 ([System.Drawing.FontStyle]::Regular)
            $chkRemember.Location = New-Object System.Drawing.Point((& $sc 22), (& $sc 94))
            $chkRemember.Size = New-Object System.Drawing.Size((& $sc 376), (& $sc 24))
            $form.Controls.Add($chkRemember)

            $btnTray = New-Object System.Windows.Forms.Button
            $btnTray.Text = '收进系统托盘'
            $btnTray.FlatStyle = [System.Windows.Forms.FlatStyle]::Flat
            $btnTray.FlatAppearance.BorderSize = 0
            $btnTray.BackColor = $btnPrimary
            $btnTray.ForeColor = $btnPrimText
            $btnTray.Font = & $mkFont 12.5 ([System.Drawing.FontStyle]::Bold)
            $btnTray.Location = New-Object System.Drawing.Point((& $sc 22), (& $sc 134))
            $btnTray.Size = New-Object System.Drawing.Size((& $sc 128), (& $sc 36))
            $btnTray.Add_Click({
                param($s, $e)
                $script:DlgChoice = 'tray'
                $s.FindForm().Close()
            })
            $form.Controls.Add($btnTray)

            $btnExitNow = New-Object System.Windows.Forms.Button
            $btnExitNow.Text = '直接退出'
            $btnExitNow.FlatStyle = [System.Windows.Forms.FlatStyle]::Flat
            $btnExitNow.FlatAppearance.BorderColor = $borderColor
            $btnExitNow.BackColor = $btnGhostBg
            $btnExitNow.ForeColor = $fgColor
            $btnExitNow.Font = & $mkFont 12.5 ([System.Drawing.FontStyle]::Regular)
            $btnExitNow.Location = New-Object System.Drawing.Point((& $sc 160), (& $sc 134))
            $btnExitNow.Size = New-Object System.Drawing.Size((& $sc 102), (& $sc 36))
            $btnExitNow.Add_Click({
                param($s, $e)
                $script:DlgChoice = 'exit'
                $s.FindForm().Close()
            })
            $form.Controls.Add($btnExitNow)

            $btnCancel = New-Object System.Windows.Forms.Button
            $btnCancel.Text = if ($InlineWebView) { '取消' } else { '重新打开' }
            $btnCancel.FlatStyle = [System.Windows.Forms.FlatStyle]::Flat
            $btnCancel.FlatAppearance.BorderColor = $borderColor
            $btnCancel.BackColor = $bgColor
            $btnCancel.ForeColor = $mutedColor
            $btnCancel.Font = & $mkFont 12.5 ([System.Drawing.FontStyle]::Regular)
            $btnCancel.Location = New-Object System.Drawing.Point((& $sc 272), (& $sc 134))
            $btnCancel.Size = New-Object System.Drawing.Size((& $sc 110), (& $sc 36))
            $btnCancel.Add_Click({
                param($s, $e)
                $script:DlgChoice = 'cancel'
                $s.FindForm().Close()
            })
            $form.Controls.Add($btnCancel)

            $form.AcceptButton = $btnTray
            $form.CancelButton = $btnCancel
            $script:DlgChoice = 'cancel'
            if ($InlineWebView -and $script:MainForm -and -not $script:MainForm.IsDisposed) {
                $null = $form.ShowDialog($script:MainForm)
            } else {
                $null = $form.ShowDialog()
            }
            $remember = [bool]$chkRemember.Checked
            $choice = $script:DlgChoice
        } finally {
            try { $form.Dispose() } catch { }
            foreach ($f in $dlgFonts) {
                try { $f.Dispose() } catch { }
            }
        }

        if ($InlineWebView) {
            if ($remember -and ($choice -eq 'tray' -or $choice -eq 'exit')) {
                $script:CloseAction = $choice
                Sync-MenuChecks
            }
            if ($choice -eq 'tray') {
                if ($script:MainForm -and -not $script:MainForm.IsDisposed) {
                    $script:MainForm.Hide()
                }
                Show-TrayBalloon
            }
            Emit-Event @{ event = 'close-choice'; choice = $choice; remember = $remember; inline = $true }
        } else {
            $outChoice = if ($choice -eq 'cancel') { 'reopen' } else { $choice }
            Emit-Event @{ event = 'close-choice'; choice = $outChoice; remember = $remember; inline = $false }
        }
    } finally {
        $script:PromptOpen = $false
    }
}

function Restore-MainWindow {
    if ($script:TrayMenu -and -not $script:TrayMenu.IsDisposed -and $script:TrayMenu.Visible) {
        $script:TrayMenu.Hide()
    }
    if ($script:MainForm -and -not $script:MainForm.IsDisposed) {
        $script:MainForm.RestoreAndFocus()
        return
    }
    Emit-Event @{ event = 'show' }
}

$script:TrayMenu.OnActionSelected = [Action[string]]{
    param($actionId)
    switch ($actionId) {
        'open' {
            Restore-MainWindow
        }
        'tray' {
            $script:CloseAction = 'tray'
            Sync-MenuChecks
            Emit-Event @{ event = 'set-close-action'; action = 'tray' }
        }
        'ask' {
            $script:CloseAction = 'ask'
            Sync-MenuChecks
            Emit-Event @{ event = 'set-close-action'; action = 'ask' }
        }
        'exit' {
            $script:CloseAction = 'exit'
            Sync-MenuChecks
            Emit-Event @{ event = 'set-close-action'; action = 'exit' }
        }
        'quit' {
            Emit-Event @{ event = 'request-quit'; source = 'tray-menu' }
        }
    }
}

$tray.Add_MouseUp({
    param($s, $e)
    if ($e.Button -eq [System.Windows.Forms.MouseButtons]::Left) {
        Restore-MainWindow
    } elseif ($e.Button -eq [System.Windows.Forms.MouseButtons]::Right) {
        if ($script:TrayMenu -and -not $script:TrayMenu.IsDisposed) {
            $script:TrayMenu.ShowNearPoint([System.Windows.Forms.Cursor]::Position)
        }
    }
})

# Application context & pure-C# background stdin reader (safe in PowerShell 5.1)
$appContext = New-Object System.Windows.Forms.ApplicationContext
[VibeDeckWin32]::StartStdinReader()

if ($script:WebViewMode) {
    $wvDataDir = if ($UserDataDir) { $UserDataDir } else { Join-Path $env:LOCALAPPDATA 'VibeDeck\WebView2Host' }
    $mainForm = New-Object VibeDeckWebViewForm($AppUrl, $wvDataDir, ($script:Theme -ne 'light'), $appIcon, $IconPath, $AppUserModelId, $RelaunchCommand)
    $script:MainForm = $mainForm

    $mainForm.OnWebViewReady = [Action]{
        Emit-Event @{ event = 'webview-ready' }
    }
    $mainForm.OnWebViewFailed = [Action[string]]{
        param($reason)
        $script:WebViewMode = $false
        if ($script:MainForm -and -not $script:MainForm.IsDisposed) {
            $script:MainForm.ForceClose = $true
            $script:MainForm.Close()
            $script:MainForm.Dispose()
            $script:MainForm = $null
        }
        Emit-Event @{ event = 'webview-failed'; error = $reason }
    }
    $mainForm.OnUserClosing = [Action[System.Windows.Forms.FormClosingEventArgs]]{
        param($ev)
        if ($script:CloseAction -eq 'tray') {
            $ev.Cancel = $true
            $script:MainForm.Hide()
            Show-TrayBalloon
            return
        }
        if ($script:CloseAction -eq 'ask') {
            $ev.Cancel = $true
            $script:MainForm.BeginInvoke([System.Windows.Forms.MethodInvoker]{
                Show-ClosePromptDialog -InlineWebView $true
            }) | Out-Null
            return
        }
        $ev.Cancel = $true
        Emit-Event @{ event = 'request-quit'; source = 'window-close' }
    }
    $mainForm.Show()
    # Node spawns powershell.exe with STARTUPINFO SW_HIDE (windowsHide:true), which swallows
    # Windows' first ShowWindow call. Explicitly call SW_SHOW so the main window appears immediately.
    try { [void][VibeDeckWin32]::ShowWindow($mainForm.Handle, 5) } catch { }
    try { [void][VibeDeckWin32]::SetForegroundWindow($mainForm.Handle) } catch { }
}

$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 80
$timer.Add_Tick({
    $line = $null
    while ([VibeDeckWin32]::TryDequeueCommand([ref]$line)) {
        try {
            $msg = $line | ConvertFrom-Json
            if (-not ($msg.cmd -is [string])) { continue }
            switch ($msg.cmd) {
                'theme' {
                    $script:Theme = if ($msg.theme -eq 'light') { 'light' } else { 'dark' }
                    Apply-ThemeToWindows
                }
                'sync-caption' {
                    Apply-ThemeToWindows
                }
                'close-action' {
                    if ($msg.action -in @('ask', 'tray', 'exit')) {
                        $script:CloseAction = $msg.action
                        Sync-MenuChecks
                    }
                }
                'focus-window' {
                    if ($script:MainForm -and -not $script:MainForm.IsDisposed) {
                        $script:MainForm.RestoreAndFocus()
                        Emit-Event @{ event = 'focused'; found = $true }
                    } else {
                        $wins = [VibeDeckWin32]::FindVibeDeckWindows()
                        if ($wins.Length -gt 0) {
                            [VibeDeckWin32]::FocusWindow($wins[0])
                            Apply-ThemeToWindows
                            Emit-Event @{ event = 'focused'; found = $true }
                        } else {
                            Emit-Event @{ event = 'focused'; found = $false }
                        }
                    }
                }
                'close-window' {
                    if ($script:MainForm -and -not $script:MainForm.IsDisposed) {
                        $script:MainForm.ForceClose = $true
                        $script:MainForm.Close()
                    } else {
                        foreach ($w in [VibeDeckWin32]::FindVibeDeckWindows()) {
                            [VibeDeckWin32]::CloseWindow($w)
                        }
                    }
                }
                'balloon' {
                    Show-TrayBalloon -Force ([bool]$msg.force) -Text ([string]$msg.text)
                }
                'prompt-close' {
                    Show-ClosePromptDialog -InlineWebView $false
                }
                'exit' {
                    $timer.Stop()
                    if ($script:TrayMenu -and -not $script:TrayMenu.IsDisposed) {
                        try { $script:TrayMenu.Hide(); $script:TrayMenu.Close(); $script:TrayMenu.Dispose() } catch { }
                        $script:TrayMenu = $null
                    }
                    if ($script:MainForm -and -not $script:MainForm.IsDisposed) {
                        $script:MainForm.ForceClose = $true
                        $script:MainForm.Close()
                        $script:MainForm.Dispose()
                        $script:MainForm = $null
                    }
                    $tray.Visible = $false
                    $tray.Dispose()
                    $appContext.ExitThread()
                    return
                }
            }
        } catch {
            # Ignore malformed commands.
        }
    }
})

$timer.Start()
Emit-Event @{ event = 'ready'; webviewMode = $script:WebViewMode }

try {
    [System.Windows.Forms.Application]::Run($appContext)
} finally {
    try { $timer.Stop(); $timer.Dispose() } catch { }
    if ($script:TrayMenu -and -not $script:TrayMenu.IsDisposed) {
        try { $script:TrayMenu.Hide(); $script:TrayMenu.Close(); $script:TrayMenu.Dispose() } catch { }
    }
    if ($script:MainForm -and -not $script:MainForm.IsDisposed) {
        try { $script:MainForm.ForceClose = $true; $script:MainForm.Close(); $script:MainForm.Dispose() } catch { }
    }
    try { $tray.Visible = $false; $tray.Dispose() } catch { }
}
