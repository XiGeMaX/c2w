# 接入 MCP 使用指南

- 文档类型：操作指南
- 适用对象：管理员、MCP 客户端用户与协助操作的 agent
- 状态：有效
- 最后更新：2026-12-23

本指南带你从管理员设置启用 MCP、生成一次性 token、连接 Codex 或其他 MCP 客户端，并安全执行读操作、周期创建和完全权限管理。
完整工具契约见[值班考勤 MCP 参考](../reference/mcp.md)。

## 目标

完成后你应当能够：

1. 在管理员页面配置 MCP 端点、权限档位和 token。
2. 让 agent 读取周期组、当前月考勤和项目文档。
3. 在进阶或完全权限下创建和追加周期。
4. 在完全权限下执行管理操作，并理解会话失效和不可逆风险。
5. 轮换 token 或停用 MCP，及时撤销 agent 访问。

## 前置条件

- 已登录管理员页面。
- 服务可从 MCP 客户端访问。
- 本机连接默认使用 `http://127.0.0.1:8080/mcp`。
- 远程部署应准备 HTTPS 地址，并限制能访问该地址的网络范围。
- 使用完全权限前，已能对 `data/` 完成可恢复备份。

## 第一步：选择权限档位

只读查询选择“基础”。
需要让 agent 创建或追加周期时选择“进阶”。
只有确实需要 agent 执行删除、轮换访问码、启停或配置修改时才选择“完全”。

| 档位 | 适用任务 | 主要风险 |
| --- | --- | --- |
| 基础 | 查询周期、计算月班表、读取文档。 | token 泄露会暴露只读业务数据。 |
| 进阶 | 包含基础能力，并创建周期组、追加周期。 | 错误输入可能新增错误周期；正确使用幂等可安全重试。 |
| 完全 | 包含进阶能力，并管理账户、审计、访问码、状态、删除和 MCP 设置。 | agent 可执行不可逆操作，并让员工会话立即失效。 |

权限改变按当前 token 生效。
不需要写权限时，不要为了省切换步骤长期保留“完全”。

## 第二步：备份数据

只有“完全”权限会开放全部管理写操作。
启用完整权限前，在部署目录执行：

```bash
docker compose stop c2w
cp -a ./data "./data-backup-$(date +%Y%m%d-%H%M%S)"
docker compose start c2w
```

确认备份目录存在且可读后，再勾选管理员页面的备份确认。
备份不是自动的；勾选复选框表示你已经在外部完成了备份。
恢复时停止服务，把备份目录中的内容放回 `./data`，再启动服务。

## 第三步：启用 MCP 并生成 token

1. 打开 `/admin`。
2. 找到“Agent 与 MCP 接入”。
3. 勾选“启用 MCP 端点”。
4. 选择“基础”“进阶”或“完全”。
5. 选择“完全”时，阅读风险说明并勾选备份确认。
6. 首次启用或需要撤销旧凭据时，勾选“生成新 token”。
7. 点击“保存 MCP 设置”。
8. 在页面顶部的一次性提示中复制 token。

成功标志是状态显示“运行中”，权限档位正确，并且 token 状态为“已配置”。

token 只在生成当次显示。
刷新或离开页面后无法再次查看；遗失时只能生成新 token。
生成新 token 会让旧 token 立即失效。

不要把 token 写入 Git、聊天记录、截图、工单或前端代码。
建议把它放入短期环境变量或受控 secret 管理器。

## 第四步：配置 MCP 客户端

### Codex

先把 token 放进客户端进程可读取的环境变量：

```bash
export C2W_MCP_TOKEN='<mcp-token>'
```

在 `~/.codex/config.toml` 中增加：

```toml
[mcp_servers.c2w]
url = "http://127.0.0.1:8080/mcp"
bearer_token_env_var = "C2W_MCP_TOKEN"
```

远程部署把 URL 改成实际的 HTTPS 地址：

```toml
[mcp_servers.c2w]
url = "https://<attendance-host>/mcp"
bearer_token_env_var = "C2W_MCP_TOKEN"
```

启动新的 Codex 会话，使客户端加载配置。
如果客户端已经缓存工具目录，切换权限档位后重新连接或新建会话。

### 其他 Streamable HTTP 客户端

使用以下稳定参数：

| 参数 | 值 |
| --- | --- |
| URL | `http://127.0.0.1:8080/mcp` 或实际 HTTPS 地址 |
| Transport | MCP Streamable HTTP |
| Authorization | `Bearer <mcp-token>` |
| Session | 不需要持久会话 |

不要通过 `?token=` 查询参数传递 token。
服务只接受 Bearer 请求头。

## 第五步：验证连接

让 agent 先执行只读调用：

1. 调用 `attendance_get_overview`。
2. 调用 `attendance_list_cycle_groups`。
3. 调用 `attendance_list_documents`。
4. 读取 `attendance://docs/guides/agent-cycle-creation.md`。

成功标志是工具列表包含当前档位允许的工具，概览返回周期数量和 MCP 状态，文档资源正文可读取。

基础 token 不应看到 `attendance_create_cycle_group` 或任何删除工具。
如果能看到超出档位的工具，立即停用 MCP 并检查部署版本与配置。

## 第六步：按档位使用

### 基础：读取与计算

常见调用顺序：

1. `attendance_list_cycle_groups` 找到 `group_id`、成员数量和 `phase_count`。
2. `attendance_get_cycle_group` 查看各分段的 `revision_id`、`start_day`/`end_day` 日期区间和不可变成员周期。
3. `attendance_calculate_month` 用 `anchors` 数组为每个分段提交一项员工锚点，合并计算当前月。
4. `attendance_read_document` 或文档资源读取操作规范。

提醒 agent 不要在输出中公开真实访问码、个人考勤或内部审计细节。

### 进阶：创建与追加

只允许创建周期组和追加不可变周期。
推荐先调用 `attendance_preview_cycle_shares` 检查分享数据，再执行写入。

创建周期组时可为每个周期提供 `start_day`/`end_day` 来指定连续日期分段；全部省略时系统均分 1–31 日。追加周期不接受新周期自带日期区间，尾部区间会自动重新均分。
周期组不再有主周期，`primary_index` 和 `primary_sequence` 仅为旧客户端兼容而接受并被忽略。

创建与追加的完整规则见[使用 agent 创建和追加周期](agent-cycle-creation.md)。
每次写入使用稳定 `idempotency_key`；网络超时后使用相同参数和相同 key 重试。

### 完全：管理与配置

执行以下操作前，先让 agent 说明：

- 目标 `group_id` 或 `revision_id`。
- 是否会注销员工会话。
- 是否会删除数据。
- 是否已确认最新备份。

轮换访问码、停用周期组或删除周期组会让相关员工会话立即失效。
删除周期组不可恢复。
修改 MCP 设置为“完全”时，调用必须带 `backup_confirmed=true`。

## 第七步：轮换、降级或停用

### 轮换 token

1. 打开管理员页面的 MCP 设置。
2. 勾选“生成新 token”。
3. 保存并复制新 token。
4. 更新客户端环境变量和配置。
5. 关闭使用旧 token 的客户端会话。

旧 token 在保存后立即失效。

### 降级权限

1. 把权限档位改为“基础”或“进阶”。
2. 保存设置。
3. 在客户端重新连接或刷新工具目录。

已经开始的请求仍可能按请求开始时的档位完成，因此更新设置前先停止正在执行的写任务。

### 停用 MCP

取消“启用 MCP 端点”并保存。
停用后所有 MCP token 立即无法认证，但管理员网页、员工访问码和已发布周期保持可用。

## 常见问题

| 现象 | 可能原因 | 处理方式 |
| --- | --- | --- |
| 客户端返回 `401` | token 错误、已轮换或 MCP 已停用 | 在管理员页面确认状态，重新生成 token 并更新客户端。 |
| 客户端返回 `403` | 浏览器发送的 `Origin` 与服务 `Host` 不同 | 使用同源客户端，或让非浏览器客户端省略 `Origin`。 |
| 工具列表缺少写工具 | 当前档位是基础，或客户端缓存了旧目录 | 切换到进阶或完全，然后重新连接。 |
| 调用隐藏工具失败 | 服务端按档位拒绝未注册工具 | 不要绕过工具目录；提升权限前确认任务确需写入。 |
| 写入超时但可能成功 | 结果未知 | 使用同一参数和同一 `idempotency_key` 重试，不要生成新 key。 |
| 幂等键冲突 | 同一个 key 被不同参数复用 | 保持原意图参数一致；新意图使用新 key。 |
| 文档资源不存在 | 路径不是已嵌入的 Markdown | 调用 `attendance_list_documents` 获取有效相对路径。 |
| 完全权限保存失败 | 未勾选备份确认 | 完成并通过管理员页面确认备份。 |

查看服务日志：

```bash
docker compose logs --tail=100 c2w
```

日志示例和排错记录不得包含真实 token、访问码、个人数据或未脱敏数据库内容。

## 相关文档

- [值班考勤 MCP 参考](../reference/mcp.md)
- [使用 agent 创建和追加周期](agent-cycle-creation.md)
- [按月分段的周期组](../architecture/parallel-schedule-groups.md)
- [首次使用值班考勤](getting-started.md)
