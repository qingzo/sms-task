# AntCode

客户凭卡密提交链接，系统调度插着 SIM 卡的手机自动发送短信。

- 方案与业务规则：[docs/开发方案.md](docs/开发方案.md)
- 手机 APP 对接：[docs/设备通信协议.md](docs/设备通信协议.md)，APP 源码在 [sms-job/](sms-job/)
- 待开发：[docs/链接解析接入.md](docs/链接解析接入.md)（从链接解析出号码和短信内容）

## 部署（Docker）

```bash
cp .env.example .env        # 修改 POSTGRES_PASSWORD 和 JWT_SECRET
docker compose up -d --build
```

| 地址 | 用途 |
|---|---|
| `http://服务器/` | 管理端，默认账号 `admin` / `admin123`，**首次登录后点右上角用户名修改密码** |
| `http://服务器/client.html` | 客户端，用卡密登录 |
| `ws://服务器/ws/device` | 手机 APP 连接地址 |

只有 nginx 的 80 端口对外开放；数据库端口只监听本机。

### 正式部署（HTTPS）

APP 内置的服务器地址是 `https://antqr.koibox.date`，所以正式服务器**必须开 HTTPS**。用下面的命令，Caddy 会自动申请、续期证书，不需要手动配置：

```bash
cp .env.example .env        # 修改 POSTGRES_PASSWORD、JWT_SECRET；DOMAIN 已经是 antqr.koibox.date
docker compose -f docker-compose.yml -f docker-compose.https.yml up -d --build
```

前提：域名已解析到这台服务器，安全组 / 防火墙放行 80 和 443 端口。之后更新代码也用这条命令。如果服务器上已经有宝塔等面板占用了 80/443，就不要用 Caddy，改为在面板里给域名配置 SSL，并反向代理到 `http://127.0.0.1:80`（需要转发 WebSocket，路径 `/ws/`）。

### 手机 APP

APP 源码在 [sms-job/](sms-job/)，打包好的安装包是 [sms-job/AntCode-v1.0.1.apk](sms-job/AntCode-v1.0.1.apk)，编译和签名说明见 [sms-job/README.md](sms-job/README.md)。手机装好打开、授予权限后会显示 4 位配对码，在后台「设备 → 待接入」核对后点「接入」即可。

`JWT_SECRET` 一旦设置就不要再改：改了之后所有手机的令牌都会失效，要靠 APP 重新申请才能领到新令牌。

### 备份

```bash
# 每天执行一次，例如放进 crontab：0 3 * * *
docker exec qrtask-pg pg_dump -U qrtask qrtask | gzip > /backup/antcode-$(date +%F).sql.gz
find /backup -name 'antcode-*.sql.gz' -mtime +30 -delete
```

恢复：`gunzip -c antcode-2026-12-15.sql.gz | docker exec -i qrtask-pg psql -U qrtask qrtask`

### 更新代码后重新部署

```bash
docker compose up -d --build server web   # 数据库不受影响，迁移在启动时自动执行
```

## 本地开发

需要 Go 1.26、Node 24、Docker。

```bash
docker compose stop server web         # 如果整套在跑，先停掉容器里的后端和前端
docker compose up -d postgres          # 数据库
cd server && go run ./cmd/server       # 后端 :8080，启动时自动建表
cd web && npm install && npm run dev   # 前端 :5173，/api 和 /ws 代理到 8080
```

不要让容器里的后端和本地 `go run` 同时连同一个数据库，两个调度器会抢任务。

真机连本机测试：手机和电脑连同一个 Wi-Fi，在 APP 里**长按顶部「AntCode」标题**，把服务器地址改成电脑的局域网 IP（如 `http://192.168.1.5`），Windows 防火墙放行 80 端口，详见 [设备通信协议.md 第 9 节](docs/设备通信协议.md)。

没有真机时，用模拟手机联调：

```bash
cd server && go run ./cmd/simulator -n 2 -sims 2 -fail 0.1                       # 连本地 go run
cd server && go run ./cmd/simulator -server http://localhost -n 1 -nophone       # 连 Docker 整套，模拟读不到号码的卡
```

### 清空测试数据

保留管理员账号和系统设置，删除其他所有数据：

```bash
docker exec qrtask-pg psql -U qrtask -d qrtask -c "TRUNCATE task_events, card_ledger, tasks, cards, sim_daily_stats, device_events, device_enrollments, sims, devices, audit_logs RESTART IDENTITY CASCADE;"
```
