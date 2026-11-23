# 值班考勤 MCP 参考

- 文档类型：接口参考
- 适用对象：维护者、集成人员与 agent
- 状态：有效
- 最后更新：2026-11-23

本文是值班考勤 MCP 服务的稳定契约，覆盖连接方式、三档权限、工具输入输出、错误语义、分页、幂等、文档资源和安全限制。
面向首次配置的读者应先阅读[接入 MCP 使用指南](../guides/using-mcp.md)；由 agent 创建周期时再阅读[使用 agent 创建和追加周期](../guides/agent-cycle-creation.md)。

## 服务契约

| 项目 | 值 |
| --- | --- |
| 端点 | `/mcp` |
| 传输 | MCP Streamable HTTP |
| 会话 | 无状态；每个请求独立认证 |
| 响应 | JSON；不支持跨请求会话状态 |
| 认证 | `Authorization: Bearer <mcp-token>` |
| 最大请求体 | 4 MiB |
| 缓存 | 响应使用 `Cache-Control: no-store` |
| Origin | 请求带 `Origin` 时必须与当前服务 `Host` 一致 |

MCP 默认停用。管理员必须在 `/admin` 的“Agent 与 MCP 接入”中启用、选择权限档位并生成 token。
token 明文只在生成当次显示一次，服务端只保存摘要。

非浏览器 MCP 客户端可以省略 `Origin`。
浏览器跨域请求会被拒绝，不应依赖 CORS 从其他站点直接调用此端点。

MCP 初始化会返回跨工具指令，要求 agent 先读取创建周期指南、把已发布周期视为不可变版本、写入时复用稳定的幂等键，并在完全权限下执行破坏性操作前确认备份和会话影响。

### OpenAI Codex 配置

Codex 的 Streamable HTTP MCP 配置支持从环境变量读取 Bearer token：

```bash
export C2W_MCP_TOKEN='<mcp-token>'
```

在 `~/.codex/config.toml` 中增加：

```toml
[mcp_servers.c2w]
url = "http://127.0.0.1:8080/mcp"
bearer_token_env_var = "C2W_MCP_TOKEN"
```

远程部署时把 `url` 改成实际的 HTTPS 地址。
不要使用 `http_headers` 把真实 token 直接写入配置文件。
官方配置说明见 [OpenAI Codex MCP](https://developers.openai.com/codex/mcp)。

## 权限档位

服务端为每个档位构建独立的工具目录，并在请求时根据当前 token 的档位选择服务端。
未授权的工具不会出现在 `tools/list` 中，直接调用也会在协议层失败。

| 能力 | 基础 | 进阶 | 完全 |
| --- | --- | --- | --- |
| 读取周期组、统计和当前月考勤 | 是 | 是 | 是 |
| 读取全部 `docs/` Markdown 资源 | 是 | 是 | 是 |
| 预览待创建的 Sloop 分享链接 | 否 | 是 | 是 |
| 创建周期组与追加不可变周期 | 否 | 是 | 是 |
| 读取管理员账户元数据与审计日志 | 否 | 否 | 是 |
| 重命名、轮换访问码、启停和删除 | 否 | 否 | 是 |
| 修改管理员用户名与 MCP 设置 | 否 | 否 | 是 |

“完全”权限仍是应用管理权限，不授予服务器 shell、环境变量、数据库文件或容器控制权。
它也永远不返回管理员密码哈希、会话 Cookie、CSRF Token 或访问码明文。
管理员密码重置继续通过 `reset-admin-password` 命令完成。

## 工具约定

### 命名与返回

- 所有工具使用 `attendance_` 前缀和蛇形命名。
- 读工具提供 `readOnlyHint=true`；写工具提供 `destructiveHint` 与 `idempotentHint`。
- 成功结果同时返回文本内容与 `structuredContent` 对象。
- 列表工具统一返回 `items`、`total`、`count`、`offset`、`has_more` 和可选的 `next_offset`。
- 时间使用 UTC RFC 3339 字符串；日期参数使用 `YYYY-MM-DD`。

### 分页

分页工具接受：

| 字段 | 类型 | 默认值 | 约束 |
| --- | --- | --- | --- |
| `limit` | integer | `20` | `1` 到 `100` |
| `offset` | integer | `0` | 大于或等于 `0` |

当 `has_more=true` 时，使用返回的 `next_offset` 获取下一页。
不要在客户端假定一次列表包含全部数据。

### 幂等写入

所有写工具必须提供 `idempotency_key`：

- 长度为 1 到 128 字节。
- 同一次写入意图在重试时必须复用同一个 key。
- 不同意图即使操作相似，也必须使用不同 key。
- 相同 key 和完全相同参数会返回第一次的成功结果。
- 相同 key 但参数不同会返回 `CONFLICT`。
- 相同 key 的首次请求仍在执行时，新的重复请求返回 `CONFLICT`。
- 幂等记录当前保留 30 天。

建议从业务标识生成稳定 key，例如：

```text
create-cycle-group:<ticket-id>
append-cycles:<group-id>:<batch-id>
```

不要在每次重试时重新生成 UUID、时间戳或随机数。

## 基础工具

### `attendance_get_overview`

读取周期组数量、活动周期组数量、组内周期数量、访问码累计使用和生成次数，以及 MCP 配置状态。

输入为空对象。

### `attendance_list_cycle_groups`

分页列出周期组摘要。

输入：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `limit` | integer | 否 | 默认 `20`，最大 `100`。 |
| `offset` | integer | 否 | 默认 `0`。 |

每个条目包含 `group_id`、`primary_revision_id`、标题、时区、状态、成员数量、访问码版本、累计使用和最近使用时间。
返回结果不包含访问码明文。

### `attendance_get_cycle_group`

读取一个周期组的全部不可变成员周期和每个周期的班次项。

输入：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `group_id` | integer | 是 | 来自周期组列表的稳定周期组 ID。 |

每个成员周期包含 `revision_id`、顺序、标题、时区、是否主周期和完整 `entries`。

### `attendance_calculate_month`

使用员工锚点计算当前自然月，并把同一相位应用到周期组内全部周期。

输入：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `group_id` | integer | 是 | 周期组 ID。 |
| `anchor_revision_id` | integer | 是 | 包含员工锚点的成员周期版本 ID。 |
| `anchor_date` | string | 是 | 当前月内日期，格式为 `YYYY-MM-DD`。 |
| `post` | string | 是 | 在该日期能唯一定位相位的岗位文本。 |

输出包含主周期结果 `days`、每个成员周期的 `cycles`，以及班次导出标签不一致的 `conflicts`。
冲突不影响主周期结果。

### `attendance_list_documents`

分页列出内嵌的项目 Markdown 文档。

输入与通用分页参数一致。
每个条目包含相对 `path`、资源 `uri`、标题、摘要和字节数。

### `attendance_read_document`

读取一篇内嵌 Markdown 文档。

输入：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `path` | string | 是 | 相对 `docs/` 的路径，例如 `guides/getting-started.md`。 |

路径只能是已嵌入文档的相对路径，不能包含目录穿越。

## 进阶工具

### `attendance_preview_cycle_shares`

在没有写入数据的情况下解析 1 到 32 条 Sloop 分享链接。

输入：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `shares` | string[] | 是 | 每项是一条完整 Sloop 分享链接或 `z.*` 载荷。 |

每条预览包含标题、时区、当天索引和逐项班次信息：

- `suggested_export_label` 给出 `24班`、`白班`、`夜班` 或空值建议。
- `post_text` 与 `has_post` 表示分享数据中的岗位。
- `issues` 指出需要补充导出标签或岗位的上班项。
- `can_publish_without_overrides` 表示当前分享数据是否可不再补参数直接创建。

预览不会保存访问码、周期或任何其他数据。

### `attendance_create_cycle_group`

创建一个周期组和新访问码，并写入 1 到 32 个不可变周期。

输入：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `title` | string | 是 | 管理员侧周期组名称，1 到 80 个字符。 |
| `access_code` | string | 是 | 新访问码，4 到 64 个字符，且不能与其他周期组重复。 |
| `cycles` | object[] | 是 | 每个对象含 `share`，可选 `export_labels` 和 `posts`。 |
| `primary_index` | integer | 是 | 提交数组中的零基主周期下标。 |
| `idempotency_key` | string | 是 | 创建意图的稳定 key。 |

`cycles` 中的 `export_labels` 和 `posts` 如果提供，必须与对应周期的班次项数量一致。
所有周期必须使用同一 IANA 时区。

成功结果中的 `group` 是完整周期组详情，`added` 是本次新增成员周期。
工具不会回显访问码。

### `attendance_append_cycles`

向现有周期组追加不可变周期，不修改已有成员。

输入：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `group_id` | integer | 是 | 目标周期组 ID。 |
| `cycles` | object[] | 是 | 结构与创建工具相同。 |
| `primary_sequence` | integer | 否 | 追加后的绝对零基主周期顺序；省略时保留当前主周期。 |
| `idempotency_key` | string | 是 | 追加意图的稳定 key。 |

追加后周期组总数不能超过 32。

## 完全权限工具

### `attendance_rename_cycle_group`

只修改管理员侧周期组名称，不修改任何成员周期。

输入：`group_id`、`title`、`idempotency_key`。

### `attendance_rotate_access_code`

为周期组设置新访问码。旧访问码和该组现有员工会话立即失效。

输入：`group_id`、`access_code`、`idempotency_key`。

### `attendance_set_cycle_group_active`

启用或停用周期组。停用会立即注销该组员工会话。

输入：`group_id`、`active`、`idempotency_key`。

### `attendance_delete_cycle_group`

永久删除整个周期组、全部成员周期、访问码数据和员工会话。

输入：`group_id`、`idempotency_key`。

此操作不可撤销。

### `attendance_delete_cycle`

删除一个成员周期。周期组必须至少保留一个成员；删除主周期时会提升替代主周期。

输入：`group_id`、`revision_id`、`idempotency_key`。

### `attendance_get_admin_account`

读取管理员 ID、用户名和更新时间。
不会返回密码哈希。

输入为空对象。

### `attendance_update_admin_username`

修改管理员用户名，不修改密码。

输入：`username`、`idempotency_key`。

### `attendance_list_audit_log`

按时间倒序分页读取审计日志。

输入与通用分页参数一致。
每条记录包含 `id`、`event`、`detail` 和 `created_at`。

### `attendance_update_mcp_settings`

修改 MCP 启停状态和权限档位，但不轮换 token。

输入：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `enabled` | boolean | 否 | 省略时保留当前值。 |
| `permission_tier` | string | 否 | `basic`、`advanced` 或 `full`。 |
| `backup_confirmed` | boolean | 条件必填 | 从较低权限切换到 `full` 时必须为 `true`。 |
| `idempotency_key` | string | 是 | 设置变更意图的稳定 key。 |

工具不会生成或返回新 token。
启用 MCP 前必须已经通过管理员页面生成 token。

## 错误语义

工具业务错误通过 MCP 工具结果返回，设置 `isError=true`，文本以方括号错误码开头：

```text
[INVALID_ARGUMENT] group_id must be positive
```

| 错误码 | 含义 | 建议处理 |
| --- | --- | --- |
| `INVALID_ARGUMENT` | 参数格式、范围或业务前置校验失败。 | 按消息修正参数后使用同一个幂等 key 重试同一意图。 |
| `NOT_FOUND` | 周期组、成员周期、文档或配置不存在。 | 重新列出资源确认 ID 或路径。 |
| `CONFLICT` | 访问码重复、最后一个周期不可删除、幂等冲突或请求仍在执行。 | 读取当前状态；不同参数不要复用原 key。 |
| `FAILED_PRECONDITION` | 当前配置不满足操作条件。 | 先完成管理员页面或依赖操作。 |
| `BACKUP_CONFIRMATION_REQUIRED` | 切换到完全权限缺少备份确认。 | 完成备份并显式传入 `backup_confirmed=true`。 |
| `INTERNAL` | 服务端内部失败。 | 不要盲目重试写入；先检查日志和当前数据状态。 |

请求缺少 token 或无有效 token 时返回 HTTP `401`，并带 `WWW-Authenticate: Bearer`。
Origin 不受信任时返回 HTTP `403`。
认证失败过多时会返回 HTTP `429` 和 `Retry-After`。

## 文档资源

所有档位都可以通过 MCP Resources 读取构建时嵌入的 `docs/` Markdown：

```text
attendance://docs/<relative-path>
```

示例：

```text
attendance://docs/guides/getting-started.md
attendance://docs/reference/mcp.md
attendance://docs/architecture/parallel-schedule-groups.md
```

资源 MIME 类型为 `text/markdown`。
单篇文档上限为 512 KiB，且必须是有效 UTF-8。
这只是只读资源，不提供写入仓库文件的能力。

## 安全与限制

- token 只保存 SHA-256 摘要，无法找回明文。
- 每个请求都校验 Bearer token、MCP 启停状态和当前权限档位。
- 写入行为会记录带 `source=mcp` 的审计事件，但不会记录 token 或访问码明文。
- 完全权限允许不可逆管理操作；服务不会自动备份数据库。
- 完整备份应停止服务后复制整个数据目录：

```bash
docker compose stop c2w
cp -a ./data "./data-backup-$(date +%Y%m%d-%H%M%S)"
docker compose start c2w
```

- 当前 MCP 不提供管理员密码修改、密码检索、Shell、数据库文件访问或部署环境变量修改。
- 轮换 token、停用 MCP 或修改档位会改变后续请求的可用能力；已经开始的请求仍由当时选中的服务端处理。

## 相关文档

- [接入 MCP 使用指南](../guides/using-mcp.md)
- [使用 agent 创建和追加周期](../guides/agent-cycle-creation.md)
- [并行周期组](../architecture/parallel-schedule-groups.md)
- [首次使用值班考勤](../guides/getting-started.md)
