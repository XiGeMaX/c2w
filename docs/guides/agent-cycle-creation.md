# 使用 agent 创建和追加周期

- 文档类型：操作指南
- 适用对象：具有进阶或完全 MCP 权限的 agent
- 状态：有效
- 最后更新：2026-11-23

本指南规定 agent 如何读取项目规则、检查 Sloop 分享链接、创建周期组，以及通过追加不可变周期修正排班。
开始前必须了解[值班考勤 MCP 参考](../reference/mcp.md)中的工具契约和幂等语义。

## 必须先读的上下文

agent 按以下顺序读取：

1. `attendance://docs/reference/mcp.md`
2. `attendance://docs/architecture/parallel-schedule-groups.md`
3. `attendance://docs/guides/agent-cycle-creation.md`

如果客户端不提供资源读取，使用 `attendance_read_document` 读取相同相对路径：

```json
{"path": "guides/agent-cycle-creation.md"}
```

不要根据网页文案或示例猜测字段。
工具调用失败时，以返回的错误码、当前资源正文和实际周期组详情为准。

## 前置条件

- MCP token 的档位是“进阶”或“完全”。
- 用户提供了真实 Sloop 分享链接或 `z.*` 载荷。
- 用户明确给出周期组名称、访问码和主周期选择。
- 所有分享链接来自同一时区。
- 用户同意让 agent 创建新周期组或追加周期。

缺少访问码、主周期或岗位信息时，先向用户确认。
不要自行编造分享链接、访问码、岗位、时区或员工信息。

## 输入规则

### 分享链接

- 一行或一个数组项只放一个周期。
- 支持完整 Sloop 分享链接或 `z.*` 载荷。
- 一次创建最多 32 个周期。
- 周期组已有成员加本次追加成员不能超过 32 个。
- 同一周期组中所有周期的时区必须一致。

### 班次导出标签

每个上班项最终只能映射为：

- `24班`
- `白班`
- `夜班`

休息项使用空导出标签。
如果分享原文无法自动判断上班项，agent 必须让用户确认后再通过 `export_labels` 提供逐项标签。
`export_labels` 的顺序必须与周期项顺序一致。

### 岗位

- 每个上班项必须有非空岗位文本。
- 岗位应沿用分享备注中的当天岗位。
- 如果分享备注缺少岗位，让用户提供后通过 `posts` 按周期项顺序传入。
- 休息项岗位必须为空。

### 主周期

- 创建周期组必须显式提供 `primary_index`。
- `primary_index` 是提交数组中的零基下标。
- 追加周期时，如果需要切换主周期，提供追加后的绝对 `primary_sequence`。
- 只追加且保留当前主周期时，可以省略 `primary_sequence`。

主周期决定 Excel 导出的最终班次。

## 第一步：预览分享数据

调用 `attendance_preview_cycle_shares`，传入完整 `shares` 数组。

```json
{
  "shares": [
    "<sloop-share-1>",
    "<sloop-share-2>"
  ]
}
```

逐项核对：

1. `timezone` 全部一致。
2. 每个上班项有 `suggested_export_label`，或已有明确 `export_labels`。
3. 每个上班项 `has_post=true`，或已有明确 `posts`。
4. 休息项不会产生导出标签或岗位。
5. `can_publish_without_overrides` 是否符合预期。

预览只读，不创建数据。
解析失败时修正错误分享，不要跳过失败项继续创建。

## 第二步：创建周期组

用户确认预览和主周期后调用 `attendance_create_cycle_group`。

### 最小请求

分享备注已经包含可识别班次和岗位时：

```json
{
  "title": "<cycle-group-title>",
  "access_code": "<access-code>",
  "cycles": [
    {"share": "<sloop-share-1>"},
    {"share": "<sloop-share-2>"}
  ],
  "primary_index": 0,
  "idempotency_key": "create-cycle-group:<stable-intent-id>"
}
```

### 带覆盖项请求

需要补充逐项标签或岗位时：

```json
{
  "title": "<cycle-group-title>",
  "access_code": "<access-code>",
  "cycles": [
    {
      "share": "<sloop-share-1>",
      "export_labels": ["白班", ""],
      "posts": ["<post-1>", ""]
    }
  ],
  "primary_index": 0,
  "idempotency_key": "create-cycle-group:<stable-intent-id>"
}
```

`export_labels` 和 `posts` 如果出现，长度必须与该周期全部班次项数量一致。
不要在数组中删除休息项来缩短覆盖数组。

### 稳定幂等键

`idempotency_key` 必须代表一次业务意图：

- 第 1 次请求超时后，原样重试并复用同一个 key。
- 用户修改标题、链接、访问码或主周期后，视为新意图并换新 key。
- 不要每次调用工具时生成新 UUID。

## 第三步：校验创建结果

成功结果包含完整 `group`：

1. 检查 `group.title` 和 `group.timezone`。
2. 检查 `group.primary_revision_id` 是否对应预期主周期。
3. 检查 `group.member_count` 是否等于提交周期数。
4. 检查每个 `segments[].entries` 的导出标签、岗位和时间。
5. 记录 `group_id`，后续查询和追加都使用该稳定 ID。

需要再次读取时调用 `attendance_get_cycle_group`，不要从列表标题推断唯一性。

## 第四步：追加不可变周期

已发布成员是只读排班版本。
修正错误、补充新排班或替换周期时，必须追加新周期，不要修改数据库或假装旧周期已被覆盖。

调用 `attendance_append_cycles`：

```json
{
  "group_id": 42,
  "cycles": [
    {"share": "<replacement-share>"}
  ],
  "primary_sequence": 1,
  "idempotency_key": "append-cycles:<group-id>:<stable-batch-id>"
}
```

核对：

- 原成员仍在 `group.segments` 中。
- `added` 只包含本次新成员。
- `group.member_count` 不超过 32。
- 需要切换主周期时，`primary_revision_id` 指向预期新成员。

如果用户在追加后要求撤销，应删除刚追加的成员或继续追加正确版本；不要直接改写历史成员。
删除成员属于完全权限操作，并受“至少保留一个周期”约束。

## 第五步：报告结果

agent 向用户报告：

- 周期组名称与 `group_id`。
- 本次创建或追加的成员数量。
- 主周期 `revision_id`。
- 是否存在时区、标签或岗位修正。
- 是否执行了会让员工会话失效的操作。

不要在报告中复述真实 MCP token、访问码明文、员工 Cookie 或个人考勤数据。
如需告知访问码，只说明管理员已设置，并提示用户通过可信渠道分发。

## 失败处理

| 错误 | agent 行为 |
| --- | --- |
| `INVALID_ARGUMENT` | 根据消息修正分享、标签、岗位、时区或主周期参数。 |
| `NOT_FOUND` | 重新列出周期组并确认 `group_id` 或 `revision_id`。 |
| `CONFLICT` | 读取当前周期组；相同意图可等待后重试，不同参数必须换幂等键。 |
| `FAILED_PRECONDITION` | 检查管理员页面中的 token、启用状态和依赖配置。 |
| `BACKUP_CONFIRMATION_REQUIRED` | 停止操作，提示管理员完成备份并显式确认。 |
| `INTERNAL` | 不要连续创建新请求；检查日志和实际数据状态。 |

网络超时属于结果未知。
此时先查询周期组是否已创建；若不能确定，使用完全相同的参数和 `idempotency_key` 重试。

## 禁止事项

- 不直接修改 SQLite 数据库来“修正”已发布周期。
- 不把多个分享链接塞进一个 `share` 字符串。
- 不混用不同时区的周期。
- 不超过 32 个组内周期。
- 不提交没有岗位的上班项。
- 不把休息项导出为班次。
- 不省略创建时的主周期选择。
- 不在重试时改用新的幂等键。
- 不在基础权限下尝试绕过隐藏的写工具。
- 不在未完成备份时切换到完全权限。

## 相关文档

- [值班考勤 MCP 参考](../reference/mcp.md)
- [接入 MCP 使用指南](using-mcp.md)
- [并行周期组](../architecture/parallel-schedule-groups.md)
