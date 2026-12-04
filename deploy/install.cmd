@echo off
chcp 65001 >nul
rem Встановлення або оновлення Power Mode Switch.
rem Запускати від імені адміністратора або через SCCM/MECM (обліковий запис SYSTEM).
rem Файл PowerModeSwitch.exe має лежати поруч із цим сценарієм.
setlocal
set "TARGET=%ProgramFiles%\PowerModeSwitch"

rem Оновлення: зупиняємо службу та піктограми, щоб звільнити файл.
sc stop PowerModeSwitchSvc >nul 2>&1
taskkill /im PowerModeSwitch.exe /f >nul 2>&1
ping -n 3 127.0.0.1 >nul

if not exist "%TARGET%" mkdir "%TARGET%" || exit /b 1
copy /y "%~dp0PowerModeSwitch.exe" "%TARGET%\" >nul || exit /b 1
if exist "%~dp0locales" xcopy /y /i /q "%~dp0locales" "%TARGET%\locales" >nul

rem Реєстрація служби (SYSTEM) та автозапуску піктограми для всіх користувачів.
start "" /wait "%TARGET%\PowerModeSwitch.exe" --install
exit /b %errorlevel%
