@echo off
chcp 65001 > nul
cd /d "%~dp0"
where mygo >nul 2>nul
if errorlevel 1 (
    echo [BUILD FAILED] MyGo CLI is required in PATH.
    exit /b 1
)
echo [1/2] Embedding Windows application icon...
where rsrc >nul 2>nul
if %ERRORLEVEL% equ 0 (
    rsrc -ico resources\icon.ico -o rsrc.syso
) else if exist "C:\Users\Lenovo\go\bin\rsrc.exe" (
    "C:\Users\Lenovo\go\bin\rsrc.exe" -ico resources\icon.ico -o rsrc.syso
)

echo [2/2] Compiling CellMaskViewer with mygo build (including auto-update signature)...
if not defined MYGO_UPDATER_PRIVATE_KEY (
    if exist "%APPDATA%\mygo\update-keys\mygo-update.key" (
        set /p MYGO_UPDATER_PRIVATE_KEY=<"%APPDATA%\mygo\update-keys\mygo-update.key"
    )
)

mygo build -skip-installer
set BUILD_CODE=%ERRORLEVEL%
if not %BUILD_CODE% equ 0 exit /b %BUILD_CODE%

if exist "build\windows-amd64\CellMaskViewer.exe" (
    copy /y "build\windows-amd64\CellMaskViewer.exe" "CellMaskViewer.exe" >nul
    if errorlevel 1 (
        echo [COPY FAILED] Close the running application before replacing CellMaskViewer.exe.
        exit /b 1
    )
)

if %BUILD_CODE% equ 0 (
    echo.
    echo ====================================================
    echo [BUILD SUCCESS] CellMaskViewer.exe is ready with embedded icon and update signatures.
    echo ====================================================
) else (
    echo [BUILD FAILED] Code: %BUILD_CODE%
)
