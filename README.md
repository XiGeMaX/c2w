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
- 最后更新：2026-10-22

值班考勤是一个内部使用的 Go Web 应用。管理员可以把多个独立周期发布为一个周期组，每组绑定一条访问码；员工输入访问码后，只在一个周期选择上班日期和岗位，同一自然日偏移会映射到组内全部周期，并生成当前月考勤。

## 核心能力

- 离线解析 Sloop 分享链接或 `z.*` 载荷，不向第三方发送数据。
- 将多个不可变周期并行绑定到一个周期组，并分别统计每组访问码的使用情况。
- 每个周期都独立从当月 1 日计算到月底，组内周期按同一自然日偏移并行合并。
- 管理员可指定主周期；同一天周期结果冲突时，Excel 始终使用主周期结果，员工页面显示冲突提示。
- 管理员可重命名、停用、启用或删除周期组，也可在至少保留一个周期时删除单个周期；删除主周期会自动提升替代主周期，其他成员和员工会话不受影响。
- 员工锚点只保存在浏览器 `localStorage`，服务端不保存姓名、工号或考勤记录。
- 支持按月预览、复制制表符分隔的整行考勤，以及下载单行 Excel 工作簿。
- 使用 SQLite 持久化数据，启动时自动执行内嵌迁移。

## 快速部署

镜像由 GitHub Actions 构建并发布到 GHCR。首次部署前，确认仓库的 Docker 发布工作流已经成功运行。

将下面的内容保存为 `compose.yaml`：

```yaml
services:
  c2w:
    container_name: c2w
    image: ghcr.io/xigemax/c2w:latest
    user: "${C2W_UID:?C2W_UID is required}:${C2W_GID:?C2W_GID is required}"
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      BOOTSTRAP_ADMIN_PASSWORD: "${BOOTSTRAP_ADMIN_PASSWORD:?BOOTSTRAP_ADMIN_PASSWORD is required}"
      TZ: Asia/Shanghai
    volumes:
      - ./data:/data
```

首次部署时生成 `.env`，让容器使用当前宿主机用户的 UID/GID，并随机生成初始管理员密码：

```bash
umask 077
admin_password="$(openssl rand -hex 16)"
printf 'C2W_UID=%s\nC2W_GID=%s\nBOOTSTRAP_ADMIN_PASSWORD=%s\n' \
  "$(id -u)" "$(id -g)" "$admin_password" > .env
printf '初始管理员密码: %s\n' "$admin_password"
unset admin_password
mkdir -p ./data
docker compose up -d
docker compose ps
```

密码会保存在权限为 `600` 的 `.env` 中。如需使用自定义密码，可在首次启动前修改该文件。

启动成功后打开 `http://127.0.0.1:8080`：

- 管理员入口：`/admin/login`
- 员工入口：`/access`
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
> `BOOTSTRAP_ADMIN_PASSWORD` 只在数据库尚无管理员时使用，至少需要 6 个字符。首次登录后应立即在管理员页面修改用户名和密码。之后修改环境变量不会覆盖已有管理员账户。

SQLite 数据库保存在宿主机当前目录的 `./data` 中。删除或重建容器不会删除数据；备份或迁移该目录即可保留全部数据。

容器通过 `C2W_UID` 和 `C2W_GID` 以宿主机当前用户身份运行，因此 `./data` 必须由该用户创建或可写。数据库创建成功后，不要随意修改这两个值。

> [!TIP]
> 如果日志包含 `unable to open database file (14)`，通常是 `C2W_UID`/`C2W_GID` 与 `./data` 的宿主机所有者不一致。用 `ls -ld ./data` 和 `id -u`、`id -g` 核对；目录所有者仍不正确时执行 `sudo chown -R "$(id -u):$(id -g)" ./data`，修正 `.env` 后运行 `docker compose up -d --force-recreate`。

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
| `BOOTSTRAP_ADMIN_USERNAME` | `admin` | 首次创建管理员时使用的用户名 |
| `BOOTSTRAP_ADMIN_PASSWORD` | 无 | 首次创建管理员时使用的密码 |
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
2. 每行粘贴一个 Sloop 分享链接，检查班次、导出标签和岗位备注。
3. 指定主周期，设置周期组名称和 4 到 64 位访问码。
4. 将访问码发送给对应员工。
5. 员工进入 `/access`，必要时选择定位周期，再选择上班日期和当天岗位。
6. 核对当前月预览、周期冲突提示和日历备注，必要时手工修正班次，再复制整行考勤或下载 Excel。

管理员发布后仍可追加不可变周期、切换主周期、删除单个周期、停用整组访问或轮换访问码。周期组必须至少保留一个周期；删除主周期时会自动提升一个替代主周期。轮换访问码或停用周期组会立即注销该组已登录的员工会话；单独删除周期不会清除访问码或会话。

## 本地开发

需要 Go 1.26 或更高版本。项目不依赖外部数据库。

```bash
export BOOTSTRAP_ADMIN_PASSWORD='replace-with-a-strong-password'
export DATABASE_PATH='./data/attendance.db'
make run
```

打开 `http://127.0.0.1:8080`。也可以直接使用 Docker 从当前源码构建：

```bash
export C2W_UID="$(id -u)"
export C2W_GID="$(id -g)"
export BOOTSTRAP_ADMIN_PASSWORD='replace-with-a-strong-password'
mkdir -p ./data
docker compose -f docker-compose.yml up -d --build
```

常用命令：

```bash
make check
make build
make test-race
```

`make check` 会依次格式化代码、运行 `go vet` 和全部 Go 测试。构建产物写入 `bin/duty-attendance`。

## 项目结构

| 路径 | 作用 |
| --- | --- |
| `cmd/server` | 应用入口、管理员初始化和 HTTP 服务生命周期 |
| `internal/config` | 环境变量读取与校验 |
| `internal/web` | 路由、认证、页面模板和静态资源 |
| `internal/schedule` | Sloop 载荷解析、并行周期校验、冲突合并和月度班表计算 |
| `internal/export` | Excel 考勤工作簿生成 |
| `internal/store` | SQLite 访问层和内嵌迁移 |
| `docs/brand` | 周期轴心品牌资源 |

## 文档

- [文档索引](docs/README.md)
- [并行周期组架构](docs/architecture/parallel-schedule-groups.md)
- [文档规范](docs/documentation-guidelines.md)
