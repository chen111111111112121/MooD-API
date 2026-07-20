<div align="center">

![MooD API](/web/default/public/mood-api-logo.png)

# MooD API

**基于 [new-api](https://github.com/QuantumNous/new-api) 的开源二次开发项目**

</div>

> [!NOTE]
> 
> - **项目关系：** MooD API 是下游定制版本，new-api 是本项目的上游项目；new-api 由 QuantumNous 开发和维护。
> - **二次开发内容：** 本项目在上游代码基础上对 UI 界面、Logo、主题、部署配置及相关功能进行了定制；这些修改属于二次开发。
> - **开源许可：** 任何个人或组织均可在遵守 AGPL-3.0、本项目适用的第三方许可证及上游署名要求的前提下使用、修改和再发布本项目，包括继续进行二次开发。
> - **归属说明：** MooD API 是与上游 new-api 明确区分的下游版本，不代表上游项目的官方发布。下方保留 new-api 与 QuantumNous 的原始项目说明、品牌信息和署名。

---

## 项目简介

MooD API 是一个开源的 AI API 网关与模型资源管理平台。项目基于上游 [new-api](https://github.com/QuantumNous/new-api) 进行二次开发，保留其多模型接入、渠道管理、用户管理、额度计量和运行监控能力，并针对当前发行版定制了 MooD API 的 UI、Logo、主题和部署流程。

### 当前发行版特性

- 统一接入 OpenAI、Claude、Gemini、Azure、AWS Bedrock 等多种上游模型服务。
- 支持渠道管理、模型映射、失败重试、负载分配和多种 API 协议转换。
- 提供用户、令牌、分组、额度、计费、日志和数据看板等管理能力。
- 提供 MooD API 品牌界面、Logo 和配套主题，同时保留必要的上游归属信息。
- 支持简体中文、英语、法语、日语、俄语和越南语界面。
- 提供基于 Docker Compose、PostgreSQL 和 Redis 的可复现部署方案。
- 后端使用 Go，默认前端使用 React、TypeScript、Base UI 和 Tailwind CSS。

## 快速部署

推荐使用 Docker Compose 从当前仓库源码构建。这样生成的镜像包含 MooD API 的 UI、Logo 和本仓库中的全部定制内容，不会误用上游的预构建镜像。

### 1. 准备环境

需要安装：

- Git；
- Docker Desktop，或 Docker Engine 与 Docker Compose v2；
- 可用于下载 Docker 基础镜像及 Go、Bun 依赖的网络环境；
- 一个未被占用的端口，默认使用 `3000`。

Windows 用户应启用 Docker Desktop 的 WSL 2 Linux 容器引擎。可以使用以下命令确认 Docker 客户端和服务端均已正常运行：

```powershell
docker version
docker compose version
```

### 2. 获取源码

本仓库当前未配置公开远程地址。发布到 GitHub 或其他 Git 平台后，请将下面的示例地址替换为 MooD API 的实际仓库地址：

```bash
git clone https://github.com/YOUR_ACCOUNT/mood-api.git mood-api
cd mood-api
```

也可以在仓库发布页面下载源码压缩包，解压后进入项目目录。

### 3. 构建 MooD API 镜像

在项目根目录执行：

```bash
docker build --progress=plain -t mood-api:local .
```

构建完成后确认镜像存在：

```bash
docker images mood-api
```

`compose.windows.yml` 默认使用 `mood-api:local`，并设置了 `pull_policy: never`，因此首次启动前必须先完成本地构建。

### 4. 创建部署配置

Windows PowerShell：

```powershell
Copy-Item .env.windows.example .env.windows
```

Linux 或 macOS：

```bash
cp .env.windows.example .env.windows
```

然后打开 `.env.windows`，至少替换以下四个占位密钥，并确保四个值互不相同：

- `POSTGRES_PASSWORD`
- `REDIS_PASSWORD`
- `SESSION_SECRET`
- `CRYPTO_SECRET`

Windows PowerShell 可以用下面的函数生成四个 32 字节十六进制随机密钥：

```powershell
function New-HexSecret {
    $bytes = New-Object byte[] 32
    $generator = [Security.Cryptography.RandomNumberGenerator]::Create()
    try { $generator.GetBytes($bytes) } finally { $generator.Dispose() }
    ([BitConverter]::ToString($bytes)).Replace('-', '').ToLowerInvariant()
}

1..4 | ForEach-Object { New-HexSecret }
```

Linux 或 macOS 可以执行四次：

```bash
openssl rand -hex 32
```

> [!WARNING]
> 
> `.env.windows` 包含数据库密码、Redis 密码和加密密钥，已经被 `.gitignore` 忽略。不要把它提交到 Git，也不要通过公开或未加密的渠道传输。

### 5. 校验并启动服务

```bash
docker compose --env-file .env.windows -f compose.windows.yml config --quiet
docker compose --env-file .env.windows -f compose.windows.yml up -d
docker compose --env-file .env.windows -f compose.windows.yml ps
```

Compose 会启动三个容器：

| 容器                  | 作用                | 默认网络暴露           |
| ------------------- | ----------------- | ---------------- |
| `mood-api`          | MooD API 应用       | `127.0.0.1:3000` |
| `mood-api-postgres` | PostgreSQL 15 数据库 | 不暴露到宿主机          |
| `mood-api-redis`    | Redis 7 缓存        | 不暴露到宿主机          |

等待三个容器均进入 `healthy` 状态后，访问 <http://127.0.0.1:3000>，按照页面提示完成首个管理员账号的初始化。

### 6. 查看运行状态

```bash
docker compose --env-file .env.windows -f compose.windows.yml ps
docker logs --tail 200 mood-api
docker logs -f mood-api
```

按 `Ctrl+C` 可以退出实时日志查看，不会停止容器。

## 配置说明

主要配置位于 `.env.windows`：

| 变量                      | 默认值                  | 说明                            |
| ----------------------- | -------------------- | ----------------------------- |
| `MOOD_API_IMAGE`        | `mood-api:local`     | Compose 使用的 MooD API 镜像       |
| `HOST_BIND_IP`          | `127.0.0.1`          | 应用监听地址；默认仅允许本机访问              |
| `APP_PORT`              | `3000`               | 宿主机访问端口                       |
| `TZ`                    | `Asia/Shanghai`      | 容器时区                          |
| `NODE_NAME`             | `mood-api-windows-1` | 日志和审计中显示的节点名称                 |
| `CUSTOM_SYSTEM_NAME`    | `MooD API`           | 前端显示的系统名称                     |
| `CUSTOM_LOGO`           | `/mood-api-logo.png` | 前端 Logo 的静态资源路径               |
| `CUSTOM_FRONTEND_THEME` | `default`            | 前端主题，可选 `default` 或 `classic` |
| `POSTGRES_USER`         | `mood_api`           | PostgreSQL 用户名                |
| `POSTGRES_DB`           | `mood_api`           | PostgreSQL 数据库名               |
| `POSTGRES_PASSWORD`     | 无安全默认值               | PostgreSQL 密码，必须设置            |
| `REDIS_PASSWORD`        | 无安全默认值               | Redis 密码，必须设置                 |
| `SESSION_SECRET`        | 无安全默认值               | 登录会话签名密钥，必须设置                 |
| `CRYPTO_SECRET`         | 无安全默认值               | 敏感配置加密密钥，必须设置                 |

### 局域网或公网访问

默认的 `HOST_BIND_IP=127.0.0.1` 只允许本机访问。如果需要局域网访问，可在 `.env.windows` 中改为：

```dotenv
HOST_BIND_IP=0.0.0.0
```

对公网提供服务时，应同时配置防火墙、域名、HTTPS 反向代理和访问控制，不要直接将数据库或 Redis 端口暴露到公网。

### 修改名称、Logo 和主题

- 修改系统名称：编辑 `.env.windows` 中的 `CUSTOM_SYSTEM_NAME`。
- 修改 Logo：替换 `web/default/public/mood-api-logo.png` 后重新构建镜像，或添加新的静态图片并修改 `CUSTOM_LOGO`。
- 修改主题：将 `CUSTOM_FRONTEND_THEME` 设置为 `default` 或 `classic`。
- 深度修改 UI：编辑 `web/default/` 中的 React 前端源码，然后重新构建镜像。

这些界面、Logo 和主题修改均属于允许的二次开发，但发布时仍需遵守本项目许可证、第三方许可证及下方列出的上游署名要求。

## 日常运维

### 重启、停止和重新启动

```bash
docker compose --env-file .env.windows -f compose.windows.yml restart
docker compose --env-file .env.windows -f compose.windows.yml stop
docker compose --env-file .env.windows -f compose.windows.yml start
```

### 更新源码并重新部署

先备份数据库，再执行：

```bash
git pull --ff-only
docker build --pull --progress=plain -t mood-api:local .
docker compose --env-file .env.windows -f compose.windows.yml up -d
docker compose --env-file .env.windows -f compose.windows.yml ps
```

重新创建应用容器不会删除 PostgreSQL 和 Redis 的命名卷，也不会删除项目目录中的 `data/` 和 `logs/`。

### 备份 PostgreSQL

```bash
docker exec mood-api-postgres sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc -f /tmp/mood-api.dump'
docker cp mood-api-postgres:/tmp/mood-api.dump ./mood-api.dump
```

请把 `mood-api.dump` 与对应的 `.env.windows` 分开加密保存。迁移已有数据时必须保留原来的 `CRYPTO_SECRET`，否则数据库中已加密的渠道凭据可能无法读取。

### 恢复 PostgreSQL

先启动数据库和 Redis：

```bash
docker compose --env-file .env.windows -f compose.windows.yml up -d postgres redis
docker cp ./mood-api.dump mood-api-postgres:/tmp/mood-api.dump
docker exec mood-api-postgres sh -c 'pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --clean --if-exists --no-owner /tmp/mood-api.dump'
docker compose --env-file .env.windows -f compose.windows.yml up -d
```

> [!CAUTION]
> 
> 恢复命令会清理并覆盖目标数据库中的同名对象。只有在确认目标数据库和备份文件正确后才应执行。不要运行 `docker compose down -v`，除非明确要永久删除 PostgreSQL 与 Redis 数据卷。

## 源码开发与验证

后端需要 Go，前端依赖使用 Bun 管理。

```bash
# 后端测试
go test ./...

# 默认前端依赖、类型检查和生产构建
cd web/default
bun install
bun run build:check
```

项目采用 `Router -> Controller -> Service -> Model` 的后端分层结构；默认前端源码位于 `web/default/`。提交二次开发内容前，建议至少完成相关 Go 测试和前端构建检查。

## 开源许可与二次开发

MooD API 按 [GNU Affero General Public License v3.0](./LICENSE) 开源。个人和组织可以在许可证允许的范围内使用、研究、修改和再发布本项目，包括修改 UI、Logo、主题、部署方式和业务功能。

对外分发修改版本或通过网络向用户提供服务时，需要履行 AGPL-3.0、适用的附加条款以及第三方许可证规定的义务。第三方依赖信息见 [THIRD-PARTY-LICENSES.md](./THIRD-PARTY-LICENSES.md)。

## 上游项目与归属

- **上游项目：** [new-api](https://github.com/QuantumNous/new-api)
- **上游组织：** [QuantumNous](https://github.com/QuantumNous)
- **当前项目：** MooD API，下游开源二次开发版本

MooD API 的界面、Logo、主题和部署文档属于当前下游版本的定制内容。new-api 与 QuantumNous 的项目名称、原始品牌、版权、许可证和作者署名仍归上游项目所有，并按许可证及项目要求保留。

下方完整保留上游项目资料，供查阅其原始功能、文档、社区资源和署名信息。MooD API 用户应以上方的 MooD API 部署流程为准。
