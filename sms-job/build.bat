@echo off
chcp 65001 >nul
rem 一键编译：双击运行，生成的 APK 会复制到本目录。
rem 需要 JDK 17 以上（Android Studio 自带）和 Android SDK（local.properties 里的 sdk.dir，或 ANDROID_HOME）。
cd /d "%~dp0"
if exist "D:\Android\Android Studio\jbr\bin\java.exe" set "JAVA_HOME=D:\Android\Android Studio\jbr"
if exist "C:\Program Files\Android\Android Studio\jbr\bin\java.exe" set "JAVA_HOME=C:\Program Files\Android\Android Studio\jbr"
if not exist keystore.properties (
    echo 警告：没有找到 keystore.properties，将使用调试签名。用调试签名打的包不能覆盖安装正式签名的包。
)
call gradlew.bat assembleRelease
if errorlevel 1 (
    echo.
    echo 编译失败，请把上面的报错发给开发人员
    pause
    exit /b 1
)
copy /y app\build\outputs\apk\release\app-release.apk "AntCode-v1.0.0.apk" >nul
echo.
echo 编译成功：%~dp0AntCode-v1.0.0.apk
pause
