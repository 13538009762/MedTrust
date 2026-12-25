@echo off
chcp 65001 >nul
title MedTrust 区块链防篡改攻防演练控制台 (Port 8090)

echo ======================================================================
echo           MedTrust 区块链防篡改攻防演练独立演示控制台
echo ======================================================================
echo.
echo [1] 本程序将直连底层 MySQL 数据库，模拟黑客攻破数据库并篡改病历数据
echo [2] 请保持主程序正常运行 (http://localhost:5173)
echo [3] 服务启动后将自动在浏览器中打开攻防控制面板: http://127.0.0.1:8090
echo.
echo 正在启动攻防控制台后端服务...

cd /d "%~dp0"
start /b "" cmd /c "timeout /t 2 /nobreak >nul && start \"\" \"http://127.0.0.1:8090\""
python server.py

pause
