@echo off
rem One entry point on Windows. Run "lab help" for the commands.
setlocal
cd /d "%~dp0"
if not defined LAB_PORT set "LAB_PORT=8080"

rem System 01 runs unless LAB_SYSTEM names another one by number or folder, for example: set LAB_SYSTEM=02
rem Only one system can run at a time: stop the current one with "lab down" first.
if not defined LAB_SYSTEM goto systemchosen
set "SYSTEM_DIR="
for /d %%D in ("systems\%LAB_SYSTEM%*") do if exist "%%D\compose.yaml" set "SYSTEM_DIR=%%D"
if not defined SYSTEM_DIR echo No system matches LAB_SYSTEM=%LAB_SYSTEM%. Look in the systems folder.& exit /b 1
set "COMPOSE_FILE=%SYSTEM_DIR%\compose.yaml"
echo System: %SYSTEM_DIR%
:systemchosen

where docker >nul 2>nul || (echo Docker is not installed. Install Docker Desktop first. & exit /b 1)
docker info >nul 2>nul || (echo Docker is not running. Start Docker Desktop and try again. & exit /b 1)

set "CMD=%~1"
if "%CMD%"=="" goto start
if /i "%CMD%"=="up" goto up
if /i "%CMD%"=="down" goto down
if /i "%CMD%"=="reset" goto reset
if /i "%CMD%"=="cli" goto cli
if /i "%CMD%"=="test" goto test
if /i "%CMD%"=="logs" goto logs
if /i "%CMD%"=="stop" goto stopsvc
if /i "%CMD%"=="start" goto startsvc
if /i "%CMD%"=="help" goto help
rem Anything else is a terminal command, for example: lab arch, lab run all
docker compose run --rm cli /app/cli %*
exit /b %errorlevel%

:start
call :bringup || exit /b 1
start "" "http://localhost:%LAB_PORT%"
goto cli
:up
call :bringup
exit /b %errorlevel%
:bringup
docker compose up -d --build --wait
if errorlevel 1 (echo Start failed. Run "lab logs" to see why. & exit /b 1)
echo.
echo   Running at http://localhost:%LAB_PORT%
echo.
exit /b 0
:cli
docker compose run --rm cli
exit /b %errorlevel%
:test
call :bringup || exit /b 1
docker compose run --rm --build test
exit /b %errorlevel%
:logs
docker compose logs --tail=100 -f %2
exit /b %errorlevel%
:stopsvc
docker compose stop %2
exit /b %errorlevel%
:startsvc
docker compose start %2
exit /b %errorlevel%
:down
docker compose down
exit /b %errorlevel%
:reset
docker compose down --volumes
exit /b %errorlevel%
:help
echo   lab                 build, start, open the web page and the terminal
echo   lab up ^| down       start or stop
echo   lab reset           stop and delete stored data
echo   lab cli             open the lab^> terminal
echo   lab test            unit and scenario tests
echo   lab logs [service]  follow logs
echo   lab stop api-1      stop one service, to watch failover
echo   lab start api-1     bring it back
echo   lab arch ^| run all  any terminal command, run once
echo.
echo   set LAB_SYSTEM=02    run system 02 instead of 01 (lab down first)
exit /b 0
