' run-hidden.vbs — запуск bash-скрипта без окна консоли (housekeeping-14).
'
' Вызывается задачами планировщика kg-autopush и project-agents-folders:
'   wscript.exe //B //Nologo D:\knowledge-graph\.git\autopush-runtime\run-hidden.vbs D:/knowledge-graph/.git/autopush-runtime/autopush-runner.sh <режим>
' Режим — autopush или agent-folders. Пути без пробелов: аргументы собираются простой строкой.
'
' Стиль окна 0 — консоль не создаётся вообще, включая мигание. LogonType задач
' остаётся Interactive: ключи к origin живут в сессии пользователя.
Dim shell, arg
arg = ""
For Each a In WScript.Arguments
    arg = arg & " " & a
Next
Set shell = CreateObject("WScript.Shell")
WScript.Quit shell.Run("""C:\Program Files\Git\bin\bash.exe"" -lc """ & Trim(arg) & """", 0, True)
