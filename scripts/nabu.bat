@echo off
rem Runs NABU from this source code (scripts\nabu.sh), with the Go kept in
rem requisites\ (fetched once if missing): nothing to install but Git for
rem Windows, which brings the bash it runs in.
rem   scripts\nabu.bat protect
rem   scripts\nabu.bat prepare --full-text --rebuild
setlocal
set "BASH="
for %%G in (git.exe) do if not "%%~$PATH:G"=="" set "BASH=%%~dp$PATH:G..\bin\bash.exe"
if not exist "%BASH%" set "BASH=%ProgramW6432%\Git\bin\bash.exe"
if not exist "%BASH%" set "BASH=%ProgramFiles%\Git\bin\bash.exe"
if not exist "%BASH%" set "BASH=%LocalAppData%\Programs\Git\bin\bash.exe"
if not exist "%BASH%" (
  echo Git for Windows was not found: it brings the bash this runs in.
  echo Install it from https://git-scm.com and run this again.
  endlocal & exit /b 1
)
chcp 65001 >nul
set "SCRIPT=%~dp0nabu.sh"
"%BASH%" "%SCRIPT:\=/%" %*
endlocal & exit /b %ERRORLEVEL%
