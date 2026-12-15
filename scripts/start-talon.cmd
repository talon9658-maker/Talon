@echo off
setlocal
pushd "%~dp0" || exit /b 1
"%~dp0talon.exe" %*
set "talon_exit=%ERRORLEVEL%"
popd
exit /b %talon_exit%
