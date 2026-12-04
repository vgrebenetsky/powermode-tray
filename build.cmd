@echo off
chcp 65001 >nul
rem Збірка Power Mode Switch для Windows 11 x64.
rem Параметр -H windowsgui прибирає консольне вікно під час запуску віджета.
rem Версію (Semantic Versioning) можна передати першим аргументом: build.cmd 1.0.1
setlocal
set VERSION=%1
if "%VERSION%"=="" set VERSION=1.0.0
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go vet ./... || exit /b 1
go build -trimpath -ldflags "-H windowsgui -s -w -X main.Version=%VERSION%" -o dist\PowerModeSwitch.exe . || exit /b 1
echo Збірку завершено: dist\PowerModeSwitch.exe (версія %VERSION%)
echo Наступний крок: підписати файл корпоративним сертифікатом Code Signing (signtool sign ...).
endlocal
