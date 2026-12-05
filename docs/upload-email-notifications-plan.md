# 收集链接邮件提醒：实施方案与开发任务

对应需求：[upload-email-notifications-prd.md](upload-email-notifications-prd.md)（v1.1，含评审决策 D1–D4）。
本文是开发基线；实现中如需偏离，先更新本文再改代码。

## 1. 现状核对（2026-12-05，master `90b0fb7`）

| 项目 | 结论 | 依据 |
|---|---|---|
| 收件最终提交点 | 公开收集上传最终都经过 `database.ApplyUploadQuota(Action: Commit)`；SQLite 在同一事务写入账本、hotlink 与 `FileMetaData`，Redis 在同一 `WATCH/MULTI/EXEC` 中写入 | `internal/storage/whole_quota.go`、`provider/sqlite/uploadquota.go`、`provider/redis/uploadquota.go` |
| 重复提交 | 已提交的同一预留再次 `Commit` 返回 `metadata == nil`，不会再写元数据 | `internal/uploadquota/Transitions.go` |
| SMTP | 仓库无任何 SMTP / 邮件依赖与配置 | 全仓检索 |
| 用户邮箱 | `models.User` 无邮箱字段；OIDC 用户名可能是邮箱，但没有“已验证”语义 | `internal/models/User.go` |
| 用户语言 | 只有站点默认语言与浏览器 cookie，没有用户级语言 | `internal/i18n` |
| 收件管理路由 | `/filerequests`（需登录） | `internal/webserver/Webserver.go` |
| 可信站点地址 | `configuration.Get().ServerUrl` | `internal/configuration` |
| 管理 UI 调用 API | 浏览器会话通过 `/auth/token` 换取短期 `IsSystemKey` 密钥后调用 `/api/*` | `handleGenerateAuthToken` |
| Schema 基线 | SQLite 24，Redis 16 | `provider/*/Sqlite.go`、`Redis.go` |
| 后台任务 | 只有小时级 `storage.CleanUp`，不适合分钟级合批 | `internal/storage` |

## 2. 关键设计决定

### 2.1 数据与存储（单一有界状态文档，不改动现有 User / FileRequest 结构）

沿用项目上传配额账本的成熟模式（单行 `UploadQuota` / 单 key 编码文档 + 纯函数变更 + 后端原子持久化），通知相关数据集中在一个**有界的通知状态文档** `notifystate.State` 中，以用户 ID、收集链接 ID、文件 ID 关联，不触碰 Redis `HMSET/ScanStruct` 与 SQLite 列清单等既有路径：

| 部分 | 内容 | 上限 |
|---|---|---|
| `Settings` | 全局开关、显示名称开关、更新人/时间、SMTP 诊断（最近测试/成功/失败类别、已验证配置指纹）。默认全部关闭 | — |
| `Emails[userId]` | 已验证地址、语言、单调递增的 `Version`、验证时间；待验证地址、验证码哈希与盐、过期时间、尝试次数、发送频控窗口 | 4096 个账号 |
| `Subs[requestId]` | 订阅人（必须是链接所有者）、开启时间 | 10000 条（与全局收集链接上限一致） |
| `Events[fileId]` | 一次成功收件的事实：文件 ID（主键，天然去重）、链接 ID、所有者、提交时的邮箱 `Version`、时间、所属批次 | 4096 条 |
| `Batches[id]` | 一封邮件：链接、所有者、邮箱版本、文件数、状态、尝试次数、首次/最近尝试、下次尝试、租约、错误类别 | 2048 条 |
| 频控日志 | 实例级验证邮件、测试邮件的近一小时发送时间 | 各数十条 |

- 存储：SQLite 新表 `NotificationState(Id=1, State BLOB)`（schema 24→25）；Redis 新 key `notify:state` 与结构版本 `notify:version`（schema 16→17）。编码后不超过 4 MiB；管理操作（绑定邮箱、订阅等）遇到条数或字节超限时返回“容量不足”，解码失败按 schema 错误拒绝，不静默丢弃。
- 后端接口只有“读取”和“在一个事务内应用纯函数变更”两类原语；SQLite 用 `BEGIN IMMEDIATE`，Redis 用 `WATCH/MULTI/EXEC` 乐观重试（变更函数必须无副作用，可被重复调用）。业务规则全部在后端无关的纯函数包中实现并统一测试。
- **通知容量与故障绝不影响上传提交**（PRD §6）：在收件提交路径中，新增事件导致条数达到上限或编码超过 4 MiB（无论字节被邮箱、订阅还是保留中的终态批次占用）都视为“容量不足”——保留原通知状态、仅累加可诊断的“丢弃计数”并照常提交上传；若通知状态本身无法读取或写回，则跳过事件、记录脱敏日志，上传依然提交。丢弃计数在管理员诊断中显示为异常。
- 迁移只新增结构，旧数据默认无订阅、全局关闭（AC01）。
- 离线库迁移（`--migrate`）复制状态文档；存在未终结事件/批次时拒绝迁移（与配额账本“有未完成预留则拒绝”一致）。
- 事件只保存文件 ID，不保存文件名；邮件与日志都不读取文件名。

### 2.2 原子触发

在 `ApplyUploadQuota` 的 **Commit 且 `metadata != nil` 且 `UploadRequestId != ""`** 分支内，于同一 SQLite 事务 / Redis `MULTI` 中写入通知事件，条件为：

1. 实例全局开关开启；
2. 该链接存在订阅，且订阅人仍是该文件（即链接）的所有者；
3. 订阅人有已验证邮箱，事件记录当时的邮箱 `Version`。

不满足则不写事件（“启用只处理生效后的成功上传”）。预留、分片、失败、取消、重放、复制、替换、转移、转分享都不经过该分支，因此不触发。Redis 侧对 `notify:state` 加 `WATCH`，与元数据写入在同一 `MULTI` 中提交；SQLite 侧在同一 `BEGIN IMMEDIATE` 事务中读写 `NotificationState`。

### 2.3 合批、发送与状态机

独立的 `notification` 服务在启动恢复完成后运行，每 5 秒扫描一次（提交事件后可非阻塞唤醒），所有查询有分页上限：

1. **恢复**：启动时把 `sending` 状态批次标为 `unknown`（崩溃时是否已交给 SMTP 不明，不自动重发）。
2. **封批**：对每个有未分批事件的链接，`now ≥ 最后事件 + 120s` 或 `now ≥ 首个事件 + 600s` 时封批；只收入已成功的事件，之后的事件进入下一批。首版不等待在途上传（PRD 允许，不新建会话系统）。批次 ID 由首个文件 ID 的哈希派生，日志中不出现可作为下载链接的文件 ID。
3. **发前校验**（封批与每次发送前各一次）只检查**投递资格**：全局开启、链接存在、订阅仍在且订阅人仍为所有者、所有者存在且仍有收集权限、邮箱已验证且 `Version` 与事件/批次一致。任一不满足 → `cancelled`，事件不改投。
   **SMTP 不可用不是取消条件**：配置缺失/无效时不封批、不发送，事件与 `ready/retry` 批次原样保留等待恢复（受 24 小时保留上限约束，超时进入 `expired`）；能力状态为“发送异常”不阻止封批与按计划重试，只有实际发生的暂时失败才计入 1/5/15 分钟重试次数（PRD §3“暂时 SMTP 故障不能吞掉待发批次”）。
4. **限频**：按“首次尝试时间”统计，单链接 10 封/小时、实例 100 封/小时（可用环境变量调整）。超限时**不封批**，事件继续累积，额度恢复后合成一封；未分批事件超过 24 小时 → 生成 `expired` 批次并明确失败。
5. **发送**：条件更新领取批次（`ready/retry → sending`，写租约与尝试次数）后再连接 SMTP，防止并发重复发送（AC07）。
6. **结果分类**：
   - 成功（服务器接受 DATA）→ `sent`（显示“已交给邮件服务器”，不写“已送达”）；
   - DATA 结束前的连接失败或 4xx → `retry`，1、5、15 分钟后重试，最多 3 次，之后 `failed`；
   - 5xx 永久拒绝 → `failed`；
   - DATA 已发出但结果不明（超时、断线）→ `unknown`，不自动重发。
7. **清理**：终态批次与其事件保留 7 天；关闭订阅/全局开关、删除链接、解除邮箱时，立即取消对应未发送事件与批次（发前校验兜底）。

状态集合：`ready`、`sending`、`retry`、`sent`、`failed`、`unknown`、`cancelled`、`expired`。

### 2.4 SMTP 与配置（D4）

环境变量（不进入 `environment.Environment`，避免被配置打印/导出路径接触，由独立包读取）：

| 变量 | 说明 |
|---|---|
| `GOKAPI_SMTP_HOST` | 未设置 = 功能“未配置” |
| `GOKAPI_SMTP_PORT` | 默认：`starttls` 587，`tls` 465，`none` 25 |
| `GOKAPI_SMTP_SECURITY` | `starttls`（默认）/ `tls` / `none` |
| `GOKAPI_SMTP_ALLOW_INSECURE` | 仅当为 `true` 时允许 `none`，用于隔离捕获器；`none` 模式禁止设置凭据 |
| `GOKAPI_SMTP_USERNAME`、`GOKAPI_SMTP_PASSWORD` / `GOKAPI_SMTP_PASSWORD_FILE` | 可选；密码优先从文件读取，永不回显或写日志 |
| `GOKAPI_SMTP_FROM` | 必填，单个地址（可带显示名） |
| `GOKAPI_NOTIFY_REQUEST_HOURLY`、`GOKAPI_NOTIFY_INSTANCE_HOURLY` | 限频，默认 10 / 100 |

- TLS 必须校验证书（`ServerName = host`），不静默降级；`starttls` 下服务器不支持 STARTTLS 即失败。
- 连接 10 秒、单封总时长 30 秒上限。
- 能力状态：`unconfigured`（未配置）、`invalid`（配置无效）、`unverified`（已配置未验证）、`available`（可用）、`error`（最近发送异常）。“已验证”依据数据库中记录的非敏感配置指纹（主机/端口/模式/发件人/用户名的哈希）与最近一次成功测试或发送；配置变化后回到 `unverified`。
- 使用标准库 `net/smtp` + `crypto/tls`，不新增依赖。

### 2.5 邮箱验证（D1）

- 所有账号（内部、OIDC、Header 认证）统一：输入邮箱 → 发送 6 位验证码 → 输入确认。`AuthenticationDisabled` 部署没有可区分的账号，功能整体不可用。
- 地址校验：`net/mail` 解析为单个纯地址（不含显示名），ASCII、≤254 字符，禁止 CR/LF 等控制字符。
- 验证码：只存 HMAC-SHA256 哈希（每次随机盐），15 分钟过期，最多 5 次尝试，常量时间比较；同一用户 60 秒内只能发 1 次、每小时 5 次；实例每小时最多 50 封验证邮件。
- 验证成功：地址生效、`Version + 1`；更换地址时，验证成功前旧地址仍有效；解除绑定同样 `Version + 1`，旧批次全部作废。
- 邮件语言：用户在页面选择 `en` / `zh-CN`，默认取当前界面语言；无法识别时用站点默认语言。

### 2.6 邮件内容（D2、D3）

- 纯文本 UTF-8 邮件（`Content-Transfer-Encoding: base64`），主题按 RFC 2047 编码；头部全部由服务端常量与已校验地址生成，杜绝头注入。
- 正文：固定文案 + 文件数 + “请在电脑上查看”+ 唯一链接 `<ServerUrl>/filerequests`（规范化，保留反向代理子路径）。
- 管理员开启“显示收集链接名称”后，主题/正文追加链接名称：去除控制字符与换行、合并空白、截断到 80 个字符；关闭时不读取名称。

### 2.7 接口与权限

所有新接口挂在 `/api/notifications/*` 下，新增路由属性 `UIOnly`：只接受浏览器会话签发的 `IsSystemKey` 临时密钥，普通 API 密钥与公开上传凭据一律拒绝；不写入 `openapi.json`。

| 接口 | 权限 | 作用 |
|---|---|---|
| `GET /notifications/me` | 已登录用户 | 能力状态、全局开关、掩码地址、验证状态、语言 |
| `POST /notifications/email/request` | 本人 | 提交新地址并发送验证码 |
| `POST /notifications/email/verify` | 本人 | 校验验证码 |
| `POST /notifications/email/language` | 本人 | 修改邮件语言 |
| `POST /notifications/email/delete` | 本人 | 解除绑定 |
| `POST /notifications/subscription` | 链接所有者本人 | 开关单个链接订阅；无已验证邮箱时拒绝并给出原因 |
| `GET /notifications/requests/status` | 可查看该链接者 | 批量查询链接提醒状态（关闭/已开启/待发送/已交给邮件服务器/发送异常/暂停）及最近时间 |
| `GET /notifications/admin/status` | 管理员 | SMTP 能力状态与诊断、开关值 |
| `POST /notifications/admin/settings` | 管理员 | 全局开关、显示名称开关 |
| `POST /notifications/admin/test` | 管理员 | 向本人已验证地址发测试邮件（实例 1 次/分钟、5 次/小时） |

- 订阅不经过 `/uploadrequest/save`：保存链接与设置提醒是两次调用，提醒失败不阻止保存链接（PRD §3），且既有创建/编辑 API 无任何行为变化（省略即保持原值）。
- 管理员代管他人链接不能替所有者开启提醒，也不会成为收件人。
- 错误响应不返回 SMTP 服务器原文；日志只记录批次 ID、尝试次数、错误类别。

## 3. 阶段划分与开发任务

每个阶段一个 PR：开 PR → 等待 Codex 自动审查 → 修复意见并 `@codex review` 复审 → 无未解决意见后合并。前序阶段不暴露用户可见入口。

### 阶段 1：需求与方案（本 PR）

- [x] PRD v1.1：记录 D1–D4 并修订受影响章节、新增 AC13
- [x] 实施方案与任务清单（本文）

### 阶段 2：存储、SMTP 与邮箱验证后端（默认关闭，无 UI）

- [x] 2.1 `internal/notification/notifystate` 纯函数包：状态文档模型、编码/解码/校验与上限、设置与邮箱验证变更
- [x] 2.2 SQLite schema 25：`NotificationState` 表、升级与新建库路径；读取与事务内变更原语
- [x] 2.3 Redis schema 17：`notify:state` / `notify:version`、升级与新建库路径；`WATCH` 乐观重试原语
- [x] 2.4 `dbabstraction.Database` 与 `database` 包装函数；离线迁移复制与“未终结事件则拒绝”
- [x] 2.5 SMTP 配置解析（环境变量、密码文件、校验、指纹）与能力状态
- [x] 2.6 SMTP 客户端：`tls` / `starttls` / `none`，超时，错误分类（临时/永久/未知），消息构建（RFC 2047 主题、base64 正文）
- [x] 2.7 邮箱验证服务：地址校验、验证码生成/哈希/过期/尝试、频控、版本递增
- [x] 2.8 `UIOnly` 路由属性与 `/notifications/me|email/*|admin/*` 接口（含测试邮件）
- [x] 2.9 测试：双后端迁移与读写、伪 SMTP 服务器（成功/4xx/5xx/超时/断线）、验证码边界、权限（普通 API 密钥被拒）、日志脱敏

### 阶段 3：事件、合批与发送

- [x] 3.1 在 SQLite / Redis `Commit` 原子写入事件（同事务 / 同 `MULTI`）；重放、复制、替换、转移不写
- [x] 3.2 订阅接口 `/notifications/subscription` 与取消逻辑（关订阅、关全局、解除邮箱、删除链接）
- [x] 3.3 通知服务生命周期（启动恢复 `sending → unknown`、优雅停止、panic 恢复、有界并发）
- [x] 3.4 封批（120s 静默 / 600s 上限）、发前校验、领取租约
- [x] 3.5 重试（1/5/15 分钟）、永久失败、未知；限频与 24h 过期；7 天清理
- [x] 3.6 中英文邮件模板、显示名称开关、链接生成（子路径）
- [x] 3.7 `/notifications/requests/status` 状态汇总
- [x] 3.8 测试：可控时钟下的合批示例（A/B/C/D）、并发领取、重启恢复、取消矩阵、限频、模板脱敏、双后端

### 阶段 4：界面、文档与验收

- [x] 4.1 账户菜单“邮件通知”页：绑定/验证/更换/解除/语言；管理员区域：能力状态、测试、两个开关
- [x] 4.2 收集链接新建/编辑复选框（掩码地址、合并提示、不可用原因）与列表状态展示
- [x] 4.3 中英文 i18n 文案
- [x] 4.4 文档：`.env.dist` 示例、`docs/setup.rst` SMTP 配置、`docs/file-collections.rst` 使用说明、关闭与恢复说明、changelog
- [x] 4.5 端到端：隔离 SMTP 捕获器（Mailpit 容器或内置伪服务器）完成 AC01–AC13 验收记录（不向真实地址外发）

## 4. 验收映射

| AC | 主要覆盖阶段 |
|---|---|
| AC01 升级不发信 | 2（迁移）、3（默认关闭不写事件） |
| AC02 SMTP 配置与权限 | 2 |
| AC03 订阅与省略字段 | 3、4 |
| AC04 合批与去重 | 3 |
| AC05 仅最终成功计入 | 3 |
| AC06 10 分钟上限 | 3 |
| AC07 重启与并发领取 | 3 |
| AC08 失败分类与限频 | 2、3 |
| AC09 取消矩阵 | 3 |
| AC10 子路径与权限 | 3、4 |
| AC11 脱敏、语言、显示名称 | 3、4 |
| AC12 端到端试用 | 4 |
| AC13 邮箱验证边界 | 2、4 |
