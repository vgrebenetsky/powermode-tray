@echo off
chcp 65001 >nul
rem Видалення Power Mode Switch. Запускати від імені адміністратора або через SCCM/MECM.
setlocal
set "TARGET=%ProgramFiles%\PowerModeSwitch"
if exist "%TARGET%\PowerModeSwitch.exe" start "" /wait "%TARGET%\PowerModeSwitch.exe" --uninstall
sc stop PowerModeSwitchSvc >nul 2>&1
sc delete PowerModeSwitchSvc >nul 2>&1
taskkill /im PowerModeSwitch.exe /f >nul 2>&1
ping -n 3 127.0.0.1 >nul
rmdir /s /q "%TARGET%" 2>nul
exit /b 0
