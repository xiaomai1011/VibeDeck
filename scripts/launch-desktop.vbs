' VibeDeck Desktop Launcher (Signed Runtimes Only - Zero Unsigned Custom EXE)
' Pure ASCII on purpose so Windows Script Host handles paths cleanly.
' Launched by C:\Windows\System32\wscript.exe (Microsoft Windows signed)
' -> runs node.exe (OpenJS Foundation signed) -> opens msedge.exe --app (Microsoft signed).
Option Explicit

Dim fso, shell, scriptsDir, repoDir, hostScript, nodeExe, cmd
Set fso = CreateObject("Scripting.FileSystemObject")
Set shell = CreateObject("WScript.Shell")

scriptsDir = fso.GetParentFolderName(WScript.ScriptFullName)
repoDir = fso.GetParentFolderName(scriptsDir)
hostScript = scriptsDir & "\desktop-host.mjs"

nodeExe = "C:\Program Files\nodejs\node.exe"
If Not fso.FileExists(nodeExe) Then
    nodeExe = "node.exe"
End If

If Not fso.FileExists(hostScript) Then
    MsgBox "VibeDeck launcher script not found:" & vbCrLf & hostScript, 16, "VibeDeck"
    WScript.Quit 1
End If

shell.CurrentDirectory = repoDir
cmd = """" & nodeExe & """ """ & hostScript & """"

' 0 = hidden console window (no black CMD flash), False = do not block wscript.
shell.Run cmd, 0, False
