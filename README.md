# 值班考勤

内部使用的班次锚点与月度考勤生成器。管理员可以发布多个 Sloop 周期，每个周期绑定一个独立访问码；员工用一次上班日期和解析备注中的岗位定位锚点，下载当前月单行考勤工作簿。

## 运行

首次启动必须提供至少 12 个字符的管理员初始密码：

```bash
export BOOTSTRAP_ADMIN_PASSWORD='replace-with-a-strong-password'
export BOOTSTRAP_ADMIN_USERNAME='admin'
export DATABASE_PATH='./data/attendance.db'
go run ./cmd/server
```

打开 `http://127.0.0.1:8080`。管理员入口为 `/admin/login`。

初始用户名和密码只在数据库尚无管理员时使用。之后请在管理员页面修改用户名或密码，服务不会用环境变量覆盖已有账户。

## Docker

```bash
cp .env.example .env
# 编辑 .env 中的 BOOTSTRAP_ADMIN_PASSWORD
docker compose up -d --build
```

SQLite 数据保存在 `attendance-data` 卷中。对外提供 HTTPS 时，将 `COOKIE_SECURE=true`，并由可信反向代理终止 TLS。

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `LISTEN_ADDR` | `127.0.0.1:8080` | HTTP 监听地址；Docker 镜像内默认 `0.0.0.0:8080` |
| `DATABASE_PATH` | `./data/attendance.db` | SQLite 文件路径 |
| `BOOTSTRAP_ADMIN_USERNAME` | `admin` | 仅首次创建管理员时使用 |
| `BOOTSTRAP_ADMIN_PASSWORD` | 无 | 仅首次创建管理员时使用 |
| `COOKIE_SECURE` | `false` | 使用 HTTPS 时必须设为 `true` |
| `LOG_LEVEL` | `info` | `debug`、`info`、`warn` 或 `error` |

## 行为约束

- 分享链接和 `z.*` 载荷只在本地解码，不访问 Sloop 或其他网络服务。
- 管理员可以同时发布多个周期，每个访问码只进入其绑定的周期。
- 管理员可以重命名、停用、重新启用或删除单个周期；停用会立即注销该周期员工会话。
- 当天岗位默认取 Sloop 班次备注；备注为空时，管理员必须在发布前补充。
- 每个周期单独统计访问码累计生成次数、累计使用次数和最近使用时间。
- 员工锚点只存储在浏览器 `localStorage`，服务端不保存人员、姓名或考勤。
- 轮换某个周期的访问码只会删除该周期的员工会话，不影响其他周期。
- 员工生成当月班表后可优先复制制表符分隔的整行考勤，也可继续下载 Excel。
- Excel 只有一个 `考勤` 工作表、一行数据，`A1` 为当月 1 日；休息留空。

## 开发

```bash
make check
make build
```

健康检查地址为 `/healthz`。
