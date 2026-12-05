# OCI Panel

一个功能完整的 Oracle Cloud Infrastructure (OCI) 管理面板，提供实例管理、自动抢机、密钥管理、对象存储、MySQL HeatWave 等功能。

## 功能特性

- **实例管理** — 查看、创建、启动、停止、重启、终止实例；改名、换公网 IP、附加 IPv6、自动救援、500 Mbps 带宽管理
- **配置管理** — 多 OCI 账号配置，支持分组管理
- **自动抢机** — 定时任务自动创建实例，支持 Telegram 通知
- **密钥管理** — 管理 OCI API 密钥配置，支持独立密钥
- **预设配置** — 保存常用实例配置模板
- **流量统计** — 实例流量监控与统计
- **安全组管理** — VCN 安全规则管理
- **IP 管理** — 公网 IP 分配与管理
- **代理管理** — HTTP/HTTPS/SOCKS5 代理；支持按配置指定、批量设置、批量导入与连通性探测
- **引导卷备份** — 创建、恢复、删除引导卷备份
- **对象存储** — 存储桶与对象的增删查，支持生成下载链接
- **MySQL HeatWave** — 创建、管理、删除 MySQL DB System 及 HeatWave 集群
- **NLB 管理** — 网络负载均衡器后端池的创建与管理
- **IAM 管理** — 子账号密码有效期、用户信息、MFA 设备、API 密钥等管理
- **登录安全** — 支持 TOTP 两步验证（MFA）与 Passkey（WebAuthn）无密码登录
- **Telegram 通知** — 任务执行结果推送

## 截图预览

### 仪表盘
![仪表盘](./screenshots/1.png)

### 配置管理
![配置管理](./screenshots/2.png)

### 密钥配置
![密钥配置](./screenshots/3.png)

### 任务管理
![任务管理](./screenshots/4.png)

### 配置详情
![配置详情](./screenshots/5.png)

## 技术栈

### 后端
- Go + Gin
- SQLite（glebarez/sqlite，纯 Go，无 CGO 依赖）
- OCI Go SDK v65

### 前端
- React 19
- TypeScript
- Tailwind CSS v4
- shadcn/ui + Radix UI
- Vite 8

## 快速开始

### 环境要求

- Go 1.24+
- Node.js 20.19+ 或 22.12+（与 Vite 7+ 要求一致）

### 配置

复制配置文件并按需修改：

```bash
cp config.toml.example config.toml
```

配置说明：

```toml
[server]
port = "8999"

[web]
account = "admin"
# 密码：可填明文，也可填 bcrypt 哈希（以 $2a$/$2b$/$2y$ 开头）。
# 推荐使用 bcrypt 哈希，避免明文泄露。生成方式（任选其一）：
#   htpasswd -bnBC 12 "" 'your-password' | tr -d ':\n'
#   docker run --rm httpd:alpine htpasswd -bnBC 12 "" 'your-password' | tr -d ':\n'
password = ""
# JWT 签名密钥。留空时服务启动后自动生成并持久化到数据库，重启后保持不变。
jwt_secret = ""
# 跨域来源白名单（精确匹配 Origin，含协议与端口）。
# 前端与 API 同源部署时留空即可；仅在前后端分离部署时才需填写。
allow_origins = []

[database]
dsn = "db/oci-helper.db"

[logging]
level = "info"

[passkey]
# Relying Party ID：通常是域名，不含协议和端口。本地开发填 "localhost"。
rp_id = "localhost"
# 允许的来源列表，含协议和端口。
# 本地开发：["http://localhost:8999"]
# 生产环境：["https://example.com"]
rp_origins = ["http://localhost:8999"]
```

### 构建与运行

**Linux / macOS：**

```bash
./build.sh
./oci-panel
```

**Windows：**

```bash
build.bat
oci-panel.exe
```

启动后访问 `http://localhost:8999`，使用配置文件中的账号密码登录。

### Docker 部署

```bash
cp config.toml.example config.toml
# 编辑 config.toml 后启动
docker compose up -d
```

`docker-compose.yml` 默认将服务绑定在宿主机 `127.0.0.1:8999`，需通过 Nginx 等反向代理对外提供 HTTPS 访问。配置挂载：

| 宿主机路径 | 容器路径 | 说明 |
|-----------|---------|------|
| `./config.toml` | `/app/config.toml` | 配置文件（只读） |
| `./db` | `/app/db` | 数据库目录 |
| `./keys` | `/app/keys` | 密钥文件目录 |

Nginx 反代 WebSocket 时需转发 `Upgrade` 和 `Connection` 请求头。

### 自动构建镜像（CircleCI）

`.circleci/config.yml` 在每次 push 时构建 `linux/amd64` 与 `linux/arm64` 并推送 `adiecho/oci-panel:latest`。

使用前需在 CircleCI 项目的 **Environment Variables** 中添加：

| 变量名 | 说明 |
|--------|------|
| `DOCKERHUB_USERNAME` | Docker Hub 用户名 |
| `DOCKERHUB_TOKEN` | Docker Hub Access Token（Read & Write） |

建议在 **Project Settings → Advanced** 开启 *Auto-cancel redundant workflows*，防止旧提交的构建覆盖 `latest` 标签。

## 开发

### 前端

```bash
cd frontend
npm install
npm run dev
```

### 后端

```bash
go run main.go
```

## License

[LICENSE](./LICENSE)
