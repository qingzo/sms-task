# AntCode 手机端

装在插着 SIM 卡的手机上，自动从 AntCode 服务器领取短信任务，用指定的卡发送并回报结果。与服务器的通信协议见服务端仓库的 `docs/设备通信协议.md`。

## 安装与接入

1. 安装 `AntCode-v1.0.0.apk`。如果手机上装过旧的「短信测试」APP，先卸载（签名不同，不能覆盖安装）。
2. 打开 APP，点「申请权限」，全部允许。
3. 屏幕上会显示一个 4 位配对码。管理员在后台「设备 → 待接入」中核对配对码，点「接入」。几秒内自动连上，之后不需要在手机上操作。
4. 按「后台运行检测」把每一项打开：电池优化白名单、自启动、允许后台行为。ColorOS 还要把「发送短信」权限改成「始终允许」。手机最好一直插着充电。

APP 会常驻通知栏，开机和更新后自动启动。

**服务器地址**：打包时内置为 `https://antqr.koibox.date`（`app/build.gradle.kts` 里的 `SERVER_URL`）。测试时可以**长按页面顶部的「AntCode」标题**临时改成别的地址，例如同一 Wi-Fi 下电脑的局域网 IP `http://192.168.x.x`。改地址后需要重新接入。

## 界面说明

| 区域 | 内容 |
|---|---|
| 连接状态 | 等待批准时显示配对码；已连接时显示设备名称和今日发送统计；连不上时显示原因 |
| 权限与 SIM 卡 | 权限是否齐全，读到的 SIM 卡。读不到本机号码属正常，可在后台手动填写 |
| 后台运行检测 | 影响后台常驻的系统设置 |
| 发送记录 | 最近的发送记录，含每段发送结果和送达回执 |
| 手动测试发送 | 不经过服务器，直接用某张卡发一条，确认这张卡能发 |

## 代码结构

| 文件 | 作用 |
|---|---|
| `AgentService.kt` | 前台服务：申请接入、保持 WebSocket 连接、心跳、断线重连、执行任务 |
| `Config.kt` | 服务器地址、device_key、令牌 |
| `TaskResults.kt` / `Outbox.kt` | 把各段发送结果汇总成任务结果，存盘后回报，收到服务器确认才删除 |
| `SimReader.kt` | 读取 SIM 卡；读不到 ICCID 时用 `sub:<subId>` 识别换卡 |
| `SmsSender.kt` / `SmsResultReceiver.kt` | 用指定的卡发送，接收发送结果和回执 |
| `RecordStore.kt` | 发送记录 |
| `MainActivity.kt` | 界面 |
| `BootReceiver.kt` | 开机、更新后自动启动 |

## 编译

双击 `build.bat`，成功后本目录下的 `AntCode-v1.0.0.apk` 会被更新。需要 Android Studio（自带 JDK）和 Android SDK；`local.properties` 里写 SDK 路径，例如 `sdk.dir=C\:\\Users\\你的用户名\\AppData\\Local\\Android\\Sdk`。

**签名密钥**：正式包用 `keystore/antcode-release.jks` 签名，密码在 `keystore.properties`。这两个文件不在 git 里，**请另外备份**。换了签名打的包不能覆盖安装，只能卸载重装，卸载会清掉手机的身份，需要在后台重新接入。

发新版本时，把 `app/build.gradle.kts` 里的 `versionCode` 加 1，`versionName` 和 `build.bat` 里的文件名一起改。
