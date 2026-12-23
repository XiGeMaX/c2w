<p align="center">
  <img src="internal/web/static/brand/cycle-mark.svg" width="88" alt="周期轴心标志">
</p>

<h1 align="center">值班考勤</h1>

<p align="center">
  根据 Sloop 周期和班次备注，生成可直接使用的月度考勤工作簿。
</p>

<p align="center">
  <a href="https://github.com/XiGeMaX/c2w/actions/workflows/docker-publish.yml">
    <img src="https://github.com/XiGeMaX/c2w/actions/workflows/docker-publish.yml/badge.svg" alt="Docker 镜像发布状态">
  </a>
  <a href="https://github.com/users/XiGeMaX/packages/container/c2w">
    <img src="https://img.shields.io/badge/GHCR-xigemax%2Fc2w-194936?logo=docker&logoColor=white" alt="GHCR 镜像">
  </a>
</p>

- 文档类型：项目入口
- 适用对象：部署人员、管理员、维护者
- 状态：有效
- 最后更新：2026-12-23

值班考勤是一个内部使用的 Go Web 应用。管理员可以把 1 到 5 个独立周期按月份日期分段发布为一个周期组，每组绑定一条访问码；员工输入访问码后，按分段步骤为每个周期各定位一次，系统按各分段自己的锚点计算并合并成当前月考勤。

## 核心能力

- 离线解析 Sloop 分享链接或 `z.*` 载荷，不向第三方发送数据。
- 将 1 到 5 个不可变周期按连续日期区间分段绑定到一个周期组，并分别统计每组访问码的使用情况。
- 每个周期负责月份中一段固定日期区间，所有分段首尾相接覆盖 1 日至 31 日；短月最后一段按实际月末截断，每段开始日不晚于 28 日，因此任意分割点最晚为 27 日。
- 员工必须为每个周期分段各定位一次，且定位日期必须落在该分段的日期区间内；系统按各分段自己的锚点计算班次，再按天合并成整月考勤，没有主周期或跨周期冲突比较。
- 管理员在发布或管理预览页可拖动横向“月份分割条”的分割线调整日期区间，分割线标签显示具体日号；新建周期组默认均分 1–31 日，追加周期会重新均分尾部区间。
- 管理员可重命名、停用、启用或删除周期组，也可调整日期分段、追加周期或在至少保留一个周期时删除单个周期；被删除分段的日期区间由前一段接管，删除第一段时由后一段接管，其他成员和员工会话不受影响。
- 员工锚点只保存在浏览器 `localStorage`（`dutyAttendanceAnchorV3:<group_id>`），服务端不保存姓名、工号或考勤记录。
- 支持按月预览、复制制表符分隔的整行考勤，以及下载单行 Excel 工作簿。
- 员工班表针对手机单屏优化，标题、工时、整月日历和导出操作可在一屏内完整查看。
- 登录、管理、周期发布和员工页面均适配触控、安全区和窄屏，不依赖桌面悬浮状态。
- CSS、JavaScript 和图标在服务启动时预压缩，并使用内容哈希实现长期缓存；动态页面始终禁止缓存。
- 支持在服务器本机用独立命令生成随机密码并重置管理员密码，同时使全部管理员会话失效。
- 支持 Streamable HTTP MCP 接入，按基础、进阶、完全三档权限向 agent 开放只读数据、周期创建或完整管理能力；完全权限要求显式备份确认。
- 使用 SQLite 持久化数据，启动时自动执行内嵌迁移；当前 schema 版本为 8。

## 快速部署

镜像由 GitHub Actions 构建并发布到 GHCR。首次部署前，确认仓库的 Docker 发布工作流已经成功运行。

将下面的内容保存为 `compose.yaml`：

```yaml
services:
  c2w:
    container_name: c2w
    image: ghcr.io/xigemax/c2w:latest
    user: '0:0'
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      TZ: Asia/Shanghai
    volumes:
      - ./data:/data
```

首次部署只需创建数据目录并启动：

```bash
mkdir -p ./data
docker compose up -d
docker compose ps
```

启动成功后打开 `http://127.0.0.1:8080`：

- 管理员入口：`/admin/login`
- 员工入口：`/access`
- MCP 端点：`/mcp`（默认停用）
- 健康检查：`/healthz`

验证服务状态：

```bash
curl --fail http://127.0.0.1:8080/healthz
```

预期返回：

```json
{"status":"ok"}
```

> [!IMPORTANT]
> 首次启动会自动创建管理员账户 `admin`，默认密码为 `admin123`。登录后应立即在管理员页面修改用户名和密码；已有管理员账户不会被默认值覆盖。

SQLite 数据库保存在宿主机当前目录的 `./data` 中。删除或重建容器不会删除数据；备份或迁移该目录即可保留全部数据。启动时会自动执行内嵌迁移，当前 schema 版本为 8；管理员页面的备份恢复只接受与当前实现版本一致的数据库快照。

Compose 使用 `user: '0:0'` 运行容器，因此 `./data` 不需要额外匹配宿主机 UID/GID。

首次启动成功后会自动创建 `./data/attendance.db`。

如果旧部署使用命名卷，切换绑定目录前需要先把数据复制到 `./data`。先通过 `docker volume ls` 找到实际卷名，再执行：

```bash
mkdir -p ./data
docker run --rm \
  -v <volume-name>:/from \
  -v "$PWD/data:/to" \
  alpine sh -c 'cp -a /from/. /to/'
```

复制并确认数据可读后再删除旧卷。

如果 GHCR 包为私有，先在部署服务器登录：

```bash
echo '<github-token>' | docker login ghcr.io --username '<github-username>' --password-stdin
docker compose pull
docker compose up -d
```

Token 需要具备读取包的最低权限。也可以在 GitHub Package 设置中将包可见性调整为公开。

## 配置

应用读取以下环境变量：

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `LISTEN_ADDR` | `127.0.0.1:8080` | HTTP 监听地址；Docker 镜像内为 `0.0.0.0:8080` |
| `DATABASE_PATH` | `./data/attendance.db` | SQLite 数据库路径 |
| `COOKIE_SECURE` | `false` | 通过 HTTPS 提供服务时必须设为 `true` |
| `LOG_LEVEL` | `info` | `debug`、`info`、`warn` 或 `error` |

`TZ` 是不由应用直接读取的标准容器时区变量。示例 Compose 默认使用 `Asia/Shanghai`，用于展示管理员页面的时间。

### HTTPS

生产环境建议由 Caddy、Nginx、Traefik 等可信反向代理终止 TLS，并只让代理访问应用的 `127.0.0.1:8080`。启用 HTTPS 后设置：

```yaml
environment:
  COOKIE_SECURE: "true"
```

通过反向代理提供外部访问时，将端口映射改为 `127.0.0.1:8080:8080`。

## 忘记管理员密码

管理员密码不提供匿名网页重置入口。取得服务器或容器执行权限后，使用独立的重置命令。Web 服务可以保持运行，重置进程会通过 SQLite WAL 直接更新同一个数据库，不需要停机：

```bash
docker compose exec c2w /app/reset-admin-password
```

也可以启动一个使用相同数据卷的一次性容器：

```bash
docker compose run --rm --entrypoint /app/reset-admin-password c2w
```

直接运行编译后的二进制或源码时：

```bash
DATABASE_PATH='./data/attendance.db' ./bin/reset-admin-password
```

```bash
DATABASE_PATH='./data/attendance.db' go run ./cmd/reset-admin-password
```

命令每次都会使用加密安全随机源生成一个 12 位新密码，并只向当前终端显示一次。密码移除了 `0/O`、`1/I/l` 等易混淆字符。请立即保存密码；关闭终端后无法再次查看，遗失时重新执行命令即可。重置后：

- 管理员用户名保持不变。
- 全部管理员登录会话立即失效，需要使用新密码重新登录。
- 员工会话、访问码、周期和考勤数据不受影响。
- 数据库审计日志记录一次 `admin.password_reset` 事件，不保存明文密码。

运行 `docker compose exec c2w /app/reset-admin-password --help` 可查看重置命令说明。

Web 服务入口 `duty-attendance` 只用于启动服务，不接受任何额外参数，也不提供重置子命令。若重置时出现 `/app/reset-admin-password` 不存在、`http server listening` 或 `bind: address already in use`，说明当前容器仍是旧镜像。先更新镜像：

```bash
docker compose pull
docker compose up -d
```

从当前源码构建时执行：

```bash
docker compose build --pull
docker compose up -d
```

确认日志只启动一个服务后，再执行独立的重置命令。

## GHCR 自动发布

工作流位于 [`.github/workflows/docker-publish.yml`](.github/workflows/docker-publish.yml)，使用仓库内置的 `GITHUB_TOKEN` 推送到 GHCR，不需要额外配置 Personal Access Token。

触发条件和镜像标签：

| 触发方式 | 镜像标签 |
| --- | --- |
| 推送到 `main` | `latest`、`main`、`sha-<commit>` |
| 推送 `v1.2.3` 等标签 | `1.2.3`、`1.2`、`v1.2.3`、`sha-<commit>` |
| 手动运行工作流 | 当前分支标签、默认分支额外生成 `latest`，始终生成 `sha-<commit>` |

工作流会先运行 Go 测试，再构建 `linux/amd64` 和 `linux/arm64` 镜像。构建缓存保存在 GitHub Actions，后续发布通常更快。

首次发布后，可在仓库的 **Packages** 页面查看 `c2w` 镜像。部署时可通过 `image` 字段固定到明确的版本或 SHA 标签，避免自动跟随 `latest`。

## 使用流程

1. 管理员登录 `/admin/login`。
2. 每行粘贴一个 Sloop 分享链接（一次 1 到 5 个），检查班次、导出标签和岗位备注。
3. 在预览页确认 4 到 64 位访问码，为每个周期填写“周期名称”，并用月份分割条划分或调整每个周期的日期区间。周期组名称不再在此页编辑，发布后可在管理员页面重命名。
4. 将访问码发送给对应员工。
5. 员工进入 `/access`，按分段步骤条为每个周期分段各选择一次区间内的上班日期和当天岗位。
6. 全部定位完成后核对合并生成的整月预览和日历备注，必要时手工修正班次，再复制整行考勤或下载 Excel。

管理员发布后仍可追加不可变周期、调整日期分段、删除单个周期、停用整组访问或轮换访问码。周期组必须至少保留一个周期；删除分段时其日期区间会并入前一段，删除第一段时并入后一段。追加周期或调整日期分段后，员工可能需要为新分段或日期范围重新定位。轮换访问码或停用周期组会立即注销该组已登录的员工会话；单独删除周期不会清除访问码或会话。

## 移动端与弱网

- 页面使用 `100dvh`、安全区 padding 和触控尺寸约束，兼容带刘海、地址栏和软键盘的移动浏览器。
- 员工定位页使用日期与岗位轮盘；定位后的整月班表采用紧凑日历，在常见手机视口内保持完整可见。
- 周期项宽表只在表格容器内部横向滚动，不撑宽整个页面。
- 静态资源支持 gzip、ETag 和 `304 Not Modified`。带内容哈希版本的资源返回一年 `immutable` 缓存，后续发布只下载发生变化的文件。
- 动态页面返回 `Cache-Control: no-store`，避免登录状态、访问码页面和员工班表被共享缓存。
- 员工预览请求有 15 秒超时提示，弱网下不会无限等待。

浏览器设备模拟只能验证布局。正式使用前仍建议在真实 iPhone 和 Android 手机上检查软键盘、安全区、滚动惯性及触控手感。

## 本地开发

需要 Go 1.26 或更高版本。项目不依赖外部数据库。

```bash
export DATABASE_PATH='./data/attendance.db'
make run
```

打开 `http://127.0.0.1:8080`。也可以直接使用 Docker 从当前源码构建：

```bash
mkdir -p ./data
docker compose -f docker-compose.yml up -d --build
```

常用命令：

```bash
make check
make build
make test-race
```

`make check` 会依次格式化代码、运行 `go vet` 和全部 Go 测试。`make build` 会生成 `bin/duty-attendance` 和 `bin/reset-admin-password` 两个独立二进制。

## 项目结构

| 路径 | 作用 |
| --- | --- |
| `cmd/server` | 应用入口、管理员初始化和 HTTP 服务生命周期 |
| `cmd/reset-admin-password` | 独立的管理员随机密码重置命令 |
| `internal/adminreset` | 运行中安全重置管理员密码的共享逻辑 |
| `internal/config` | 环境变量读取与校验 |
| `internal/web` | 路由、认证、页面模板和静态资源 |
| `internal/mcpserver` | MCP 工具、文档资源和三档权限服务 |
| `internal/schedule` | Sloop 载荷解析、日期分段校验、逐段锚点解析和整月班表合并 |
| `internal/export` | Excel 考勤工作簿生成 |
| `internal/store` | SQLite 访问层和内嵌迁移 |
| `docs/brand` | 周期轴心品牌资源 |

## 文档

- [文档索引](docs/README.md)
- [首次使用教程](docs/guides/getting-started.md)
- [接入 MCP 使用指南](docs/guides/using-mcp.md)
- [值班考勤 MCP 参考](docs/reference/mcp.md)
- [使用 agent 创建和追加周期](docs/guides/agent-cycle-creation.md)
- [按月分段的周期组架构](docs/architecture/parallel-schedule-groups.md)
- [文档规范](docs/documentation-guidelines.md)
