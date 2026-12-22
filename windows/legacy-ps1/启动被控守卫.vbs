Option Explicit
' Silent launcher for UURemoteGuard (Windows PowerShell 5.1, no console window)
Dim fso, shell, dir, ps1, cmd
Set fso = CreateObject("Scripting.FileSystemObject")
Set shell = CreateObject("WScript.Shell")
dir = fso.GetParentFolderName(WScript.ScriptFullName)
ps1 = dir & "\UURemoteGuard.ps1"
If Not fso.FileExists(ps1) Then
    MsgBox "UURemoteGuard.ps1 not found in: " & dir, 16, "UURemoteGuard"
    WScript.Quit 1
End If
cmd = "powershell.exe -NoProfile -ExecutionPolicy Bypass -STA -WindowStyle Hidden -File """ & ps1 & """"
shell.Run cmd, 0, False
