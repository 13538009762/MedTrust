@echo off
chcp 65001 >nul
cd /d "%~dp0.."

:: 若 5001 端口已在监听（本地 ipfs daemon 或 Docker 容器 medtrust-ipfs 均适用），直接放行
netstat -ano | findstr ":5001 " | findstr "LISTENING" >nul 2>&1
if %errorlevel% equ 0 (
    echo    [OK] IPFS Kubo 守护进程已在运行中 ^(127.0.0.1:5001^).
    exit /b 0
)

:: 优先探测本机原生 ipfs.exe；若未安装则自动使用 Docker 启动官方 ipfs/kubo 容器
where ipfs >nul 2>nul
if %errorlevel% equ 0 (
    echo    [INFO] 检测到本机原生 IPFS Kubo，正在启动本地守护进程 ^(127.0.0.1:5001^)...
    if not exist "%USERPROFILE%\.ipfs\config" (
        ipfs init --profile=server >nul 2>&1
    )
    start "MedTrust Local IPFS Daemon (Port 5001)" cmd /k ipfs daemon
    goto WAIT_IPFS_READY
)

docker info >nul 2>&1
if %errorlevel% neq 0 (
    echo    [WARN] 未安装本地 ipfs.exe 且 Docker 未运行，跳过 IPFS Kubo 自动启动.
    exit /b 1
)

docker image inspect ipfs/kubo:v0.30.0 >nul 2>&1
if %errorlevel% neq 0 (
    echo    [INFO] 首次拉取官方 IPFS Kubo 镜像 ^(ipfs/kubo:v0.30.0^)...
    docker pull ipfs/kubo:v0.30.0 >nul 2>&1
    if %errorlevel% neq 0 (
        echo    [INFO] Docker Hub 连接较慢，切换国内镜像源拉取 ipfs/kubo:v0.30.0...
        docker pull docker.m.daocloud.io/ipfs/kubo:v0.30.0
        if %errorlevel% equ 0 (
            docker tag docker.m.daocloud.io/ipfs/kubo:v0.30.0 ipfs/kubo:v0.30.0
        )
    )
)

echo    [INFO] 正在通过 Docker 启动 IPFS Kubo 守护容器 ^(medtrust-ipfs, 127.0.0.1:5001^)...
docker compose -p medtrust-ipfs -f deploy\ipfs\docker-compose-ipfs.yaml up -d
if %errorlevel% neq 0 (
    echo    [WARN] 启动 IPFS Kubo 容器失败，请检查端口 5001/8088 占用或 Docker 状态.
    exit /b 1
)

:WAIT_IPFS_READY
echo    [WAIT] 正在等待 IPFS Kubo RPC 接口就绪 ^(http://127.0.0.1:5001/api/v0/id^)...
set /a IPFS_WAIT=0
:WAIT_IPFS_LOOP
curl.exe -s -f -m 2 -X POST "http://127.0.0.1:5001/api/v0/id" >nul 2>&1
if %errorlevel% equ 0 (
    echo    [OK] IPFS Kubo 守护进程与 RPC 端口 5001 已就绪 ^(耗时 %IPFS_WAIT% 秒^).
    exit /b 0
)
if %IPFS_WAIT% geq 30 (
    echo    [WARN] 等待 IPFS Kubo 就绪超时 ^(30秒^)，继续启动业务服务...
    exit /b 0
)
ping 127.0.0.1 -n 3 >nul
set /a IPFS_WAIT+=2
goto WAIT_IPFS_LOOP
