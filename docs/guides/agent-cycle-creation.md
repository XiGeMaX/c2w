# 使用 agent 创建和追加周期

- 文档类型：操作指南
- 适用对象：具有进阶或完全 MCP 权限的 agent
- 状态：有效
- 最后更新：2026-12-23

本指南规定 agent 如何读取项目规则、检查 Sloop 分享链接、为周期组划分月份日期分段、创建周期组、追加不可变周期，以及按分段锚点计算整月考勤。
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
- 用户明确给出周期组名称和访问码。
- 如果用户要求自定义日期分段，已经为每个周期给出 `start_day`/`end_day`；否则使用系统默认均分 1–31 日。
- 所有分享链接来自同一时区。
- 用户同意让 agent 创建新周期组、追加周期或计算月考勤。
- 计算月考勤时，用户已经提供每个分段的定位日期和岗位；agent 不得编造员工考勤数据。

缺少访问码、日期分段（仅当用户要求自定义时）或岗位信息时，先向用户确认。
不要自行编造分享链接、访问码、岗位、时区、锚点日期或员工信息。
不需要向用户询问主周期，也不要在请求中要求主周期选择。

## 输入规则

### 分享链接

- 一行或一个数组项只放一个周期。
- 支持完整 Sloop 分享链接或 `z.*` 载荷。
- 一次创建 1 到 5 个周期；周期组已有成员加本次追加成员不能超过 5 个。
- 同一周期组中所有周期的时区必须一致。

### 日期分段

一个周期组由 1 到 5 个不可变周期组成，每个周期被分配到月份内一段连续的日期区间：

- 日期区间使用包含首尾的日号 `start_day` 和 `end_day`，取值范围为 1 到 31。
- 所有分段必须按提交顺序首尾相接覆盖 1 日至 31 日，不能有空档或重叠：第一段从 1 日开始，后一段从前一段的结束日加 1 开始，最后一段在 31 日结束。
- 每个分段的 `start_day` 不能晚于 28 日，保证 2 月等短月也至少有一个可定位日期。短月的最后一段按实际月末截断。
- 创建周期组时，要么每个周期都提供 `start_day` 和 `end_day`，要么全部省略。全部省略时系统把 31 天均分给各周期，例如 3 个周期默认得到 1–10 日、11–20 日、21–31 日。
- 追加周期时，`cycles` 中的新周期不接受 `start_day`/`end_day`；提供任一项都会返回 `INVALID_ARGUMENT`。系统会尽量保留靠前分段的日期区间，并重新均分尾部区间，使所有分段仍连续覆盖 1 日至 31 日。
- 管理员可以在管理预览页拖动“月份分割条”的分割线调整日期区间；agent 不应声称自己已调整区间，除非已通过工具结果确认。

日期区间是周期组成员的分配信息，可以随更新调整；周期排班内容发布后不可修改。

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

### 主周期与兼容字段

- 分段周期组没有主周期，也不做跨周期冲突比较；不再输出 `primary_revision_id`、`primary_phase_count`、`is_primary` 或 `conflicts`。
- `primary_index` 和 `primary_sequence` 仅为兼容旧客户端而接受，服务端会忽略；新请求必须省略这些字段。
- 周期组摘要使用 `phase_count`，`group.segments` 包含每个分段的 `start_day` 和 `end_day`。
- 如果用户提到“主周期”，向用户说明当前模型按日期分段，每个分段分别定位并合并，不需要指定主周期。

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

预览只读，不创建数据，也不校验或保存日期分段。
解析失败时修正错误分享，不要跳过失败项继续创建。

## 第二步：创建周期组

用户确认预览、日期分段和访问码后调用 `attendance_create_cycle_group`。

### 最小请求（默认均分）

分享备注已经包含可识别班次和岗位，且不需要自定义日期区间时：

```json
{
  "title": "<cycle-group-title>",
  "access_code": "<access-code>",
  "cycles": [
    {"share": "<sloop-share-1>"},
    {"share": "<sloop-share-2>"}
  ],
  "idempotency_key": "create-cycle-group:<stable-intent-id>"
}
```

两个周期会默认得到 1–15 日和 16–31 日。

### 自定义日期区间请求

必须为每个周期都提供 `start_day` 和 `end_day`：

```json
{
  "title": "<cycle-group-title>",
  "access_code": "<access-code>",
  "cycles": [
    {"share": "<sloop-share-1>", "start_day": 1, "end_day": 10},
    {"share": "<sloop-share-2>", "start_day": 11, "end_day": 15},
    {"share": "<sloop-share-3>", "start_day": 16, "end_day": 31}
  ],
  "idempotency_key": "create-cycle-group:<stable-intent-id>"
}
```

各段必须连续覆盖 1 日至 31 日。只给部分周期提供日期区间、存在空档或重叠、某段开始日晚于 28 日，都会返回 `INVALID_ARGUMENT`。

### 带覆盖项请求

需要补充逐项标签或岗位时，在对应周期对象中提供 `export_labels` 和 `posts`：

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
  "idempotency_key": "create-cycle-group:<stable-intent-id>"
}
```

`export_labels` 和 `posts` 如果出现，长度必须与该周期全部班次项数量一致。
不要在数组中删除休息项来缩短覆盖数组。

### 稳定幂等键

`idempotency_key` 必须代表一次业务意图：

- 第 1 次请求超时后，原样重试并复用同一个 key。
- 用户修改标题、链接、访问码、日期分段或覆盖项后，视为新意图并换新 key。
- 不要每次调用工具时生成新 UUID。

## 第三步：校验创建结果

成功结果包含完整 `group` 和本次新增的 `added`：

1. 检查 `group.title` 和 `group.timezone`。
2. 检查 `group.member_count` 是否等于提交周期数，且不超过 5。
3. 检查 `group.segments` 中每个分段的 `start_day`/`end_day` 是否首尾相接覆盖 1 日至 31 日，顺序与提交一致。
4. 检查每个分段 `entries` 的导出标签、岗位和时间。
5. 记录 `group_id` 与每个分段的 `revision_id` 和日期区间；后续追加与计算锚点都使用这些稳定 ID。
6. 确认结果中没有 `primary_revision_id` 等主周期字段，不要从标题或顺序推断主周期。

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
  "idempotency_key": "append-cycles:<group-id>:<stable-batch-id>"
}
```

核对：

- 原成员仍在 `group.segments` 中，排班内容未变。
- `added` 只包含本次新成员。
- `group.member_count` 不超过 5。
- 所有分段的 `start_day`/`end_day` 仍然首尾相接覆盖 1 日至 31 日；尾部区间可能被重新均分，原日期区间不保证全部保留。
- 没有 `primary_revision_id`，也不需要传 `primary_sequence`。

例如已有 1–10 日、11–15 日、16–31 日三个分段，再追加一个周期后，尾部会重新均分为 16–23 日和 24–31 日，前两段保持不变。
如果用户希望追加后使用其他分割方式，应说明管理员可以在管理预览页拖动分割线调整。

如果用户在追加后要求撤销，应删除刚追加的成员或继续追加正确版本；不要直接改写历史成员。
删除成员属于完全权限操作，受“至少保留一个周期”约束；删除分段的日期区间由前一段接管，删除第一段时由后一段接管。

## 第五步：按分段锚点计算月考勤

调用 `attendance_calculate_month`，为每个分段各提供一项锚点：

```json
{
  "group_id": 42,
  "anchors": [
    {
      "revision_id": 101,
      "anchor_date": "2026-12-05",
      "post": "<post-a>"
    },
    {
      "revision_id": 102,
      "anchor_date": "2026-12-12",
      "post": "<post-b>"
    }
  ]
}
```

规则：

- 每个分段必须提供且只能提供一项锚点；缺少或重复的分段锚点会失败。
- `revision_id` 必须属于该周期组。
- `anchor_date` 使用 `YYYY-MM-DD` 格式，必须在当前自然月内，并且落在该分段的 `start_day`–`end_day` 区间内（短月按实际月末截断）。
- `post` 必须在该分段的周期中唯一对应一个上班相位；岗位重复或不存在会失败。
- 旧的 `anchor_revision_id`、`anchor_date`、`post` 顶层字段仅用于只有一个分段的旧客户端兼容，新请求应使用 `anchors` 数组。

核对结果：

- `days` 是合并后的整月班表，每个日期恰好由一个分段覆盖。
- `segments` 按分段列出 `revision_id`、`title`、`start_day`、`end_day`、`anchor_date`、`anchor_phase` 和该分段负责日期的 `days`。
- 结果不包含 `primary_revision_id`、`conflicts` 或主周期结果。

## 第六步：报告结果

agent 向用户报告：

- 周期组名称与 `group_id`。
- 本次创建或追加的分段数量，以及每个分段的 `revision_id`、标题和日期区间。
- 日期区间是用户显式指定、系统默认均分，还是追加后尾部重新均分。
- 每个分段 `entries` 的导出标签、岗位修正情况。
- 是否执行了会让员工会话失效的操作。
- 如果计算了月考勤，说明每个分段使用的锚点日期和岗位。

不要向用户声称已经指定主周期或完成冲突合并，也不要复述真实 MCP token、访问码明文、员工 Cookie 或个人考勤数据。
如需告知访问码，只说明管理员已设置，并提示用户通过可信渠道分发。

## 失败处理

| 错误 | agent 行为 |
| --- | --- |
| `INVALID_ARGUMENT` | 根据消息修正分享、标签、岗位、时区、日期分段或锚点参数；日期分段需覆盖 1 日至 31 日且首尾相接。 |
| `NOT_FOUND` | 重新列出周期组并确认 `group_id` 或 `revision_id`。 |
| `CONFLICT` | 读取当前周期组；相同意图可等待后重试，不同参数必须换幂等键。 |
| `FAILED_PRECONDITION` | 检查管理员页面中的 token、启用状态和依赖配置。 |
| `BACKUP_CONFIRMATION_REQUIRED` | 停止操作，提示管理员完成备份并显式确认。 |
| `INTERNAL` | 不要连续创建新请求；检查日志和实际数据状态。 |

网络超时属于结果未知。
此时先查询周期组是否已创建或周期是否已追加；若不能确定，使用完全相同的参数和 `idempotency_key` 重试。

## 禁止事项

- 不直接修改 SQLite 数据库来“修正”已发布周期。
- 不把多个分享链接塞进一个 `share` 字符串。
- 不混用不同时区的周期。
- 不超过 5 个组内周期。
- 不在创建时只给部分周期提供日期区间，也不提交有空档、重叠或超出 1–31 日的区间。
- 不在追加周期时传入 `start_day`/`end_day`。
- 不要求或声称存在主周期；不在新请求中传已废弃的主周期字段。
- 不提交没有岗位的上班项。
- 不把休息项导出为班次。
- 不编造锚点日期、岗位或员工考勤数据。
- 不在重试时改用新的幂等键。
- 不在基础权限下尝试绕过隐藏的写工具。
- 不在未完成备份时切换到完全权限。

## 相关文档

- [值班考勤 MCP 参考](../reference/mcp.md)
- [接入 MCP 使用指南](using-mcp.md)
- [按月分段的周期组](../architecture/parallel-schedule-groups.md)
