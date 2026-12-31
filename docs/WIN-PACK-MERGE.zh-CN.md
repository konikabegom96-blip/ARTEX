# 并入 win-x64 红队包优势（第一批至第十四批、导航修复与 Windows 沙箱运行器）

本工作副本（`ARTEX-main-merged`）基于 2026-12-30 的 `ARTEX-main` 源码快照
（包含 0.7.2 发布内容及之后的 Unreleased 改动）。第一批把
`ARTEX-0.4.5-win-x64` 中最有复用价值的侦察数据与查询能力并入 main，
第二批在这些数据之上增加 Web 知识库页面，第三批增加可持久化的人工
录入/编辑/删除并把自定义条目并入 Agent 检索，第四批补齐侧栏实时态势
与仪表盘系统资源，第五批移植 Repeater 请求重放与响应对比，第六批增加
自定义 POC 的批量 JSON 导入/导出，第七批把 FOFA 凭据接入加密的 Web 设置页
并支持只读凭据测试，第八批增加默认关闭、仅由健康检查驱动的代理池自动故障
转移，第九批持久化故障转移计数、用路线代次封住人工重放窗口，并增加代理
订阅导入与可选定时刷新，第十批为订阅条目加入来源标记、同步清理和最近
刷新状态；十批都保持 main 的沙箱、范围、审批、录制和证据规则。原始两个
目录未改动。

## 已实现

### 1. 原生 FOFA 工具（默认可用）

新增 `fofa_account` 和 `fofa_search` 两个内置只读工具，绑定到 `worker`、
`planner`、`pentest` 的默认工具集，可在系统工具页按智能体调整绑定。
它们直接运行在面板侧，因此**在默认 `ARTEX_SANDBOX=required` 下也能用**，
不依赖 stdio MCP 或任务容器里的 Python。

配置方式：登录管理员可在 **System → Settings → FOFA credentials** 保存邮箱
和 API 密钥（推荐；加密存储并优先于环境变量，保存后立即对内置工具生效）。
也可以在 ARTEX 面板进程环境中设置，不要在对话或仓库里保存 key：

```dotenv
FOFA_EMAIL=your-account@example.com
FOFA_KEY=your-fofa-api-key
```

- Docker Compose：写入 `.env` 后重建本地镜像并启动
  （`docker compose build artex artex-runner && docker compose up -d`）。
  合并功能只存在于本源码副本；上游 GHCR 预构建镜像尚未包含它们，
  使用 `docker-compose.ghcr.yml` 拉取上游镜像不会获得本批工具。
- 直接运行二进制：在启动 `start.sh` / `start.bat` 的 shell 中导出同名变量。
- Kubernetes/Helm：把这两个变量加入 `artex` 的运行时 Secret/环境配置；
  主面板需要它们，runner 与 worker 不需要。

工具行为：

- `fofa_account` 检查账号与剩余 F 点；先跑它可避免无效配置或额度浪费。
- `fofa_search` 默认每页 100 条（上限 2000）、默认字段
  `host,ip,port,title,domain,server`，最多同时请求 12 个字段。
- 进程内按至少 1 秒间隔串行请求，避免多个 worker 同时查询触发
  FOFA 45012/HTTP 429；遇到限速或 HTTP 错误直接返回可读错误，不
  并发绕过配额。
- API key/email 不会写入工具结果；上游错误、网络错误会去掉请求 URL
  并对凭据做脱敏。
- 返回值放在 main 的数据封装（data envelope）中，并明确标注为第三方
  情报线索：不能直接作为 finding 证据，写入资产前仍需判断授权范围。

### 2. POC/EXP 只读方法库与原生工具

`pocpack/` 包含 132 篇来自 win 包 `redteam/pocs` 的 Markdown 文档，
已做去重、稳定 id、分类、标签与基础脱敏；**所有 `.py`、`.sh`、`.php`、
`.http`、`.yaml` 等可执行文件与载荷均未导入**。

新增 `poc_search`、`poc_get` 两个内置只读工具，同样绑定到 `worker`、
`planner`、`pentest`：

- `poc_search(query, category, limit)`：按产品、CVE、参数或技术点搜索，
  返回摘要与 `poc-...` id，不返回全文；`limit` 默认 8、上限 20。
- `poc_get(id)`：读取一篇正文，输出带数据封装。

当前分类：`access-control` 29、`disclosure` 14、`file-access` 1、
`infra` 6、`rce` 55、`sqli` 6、`ssrf` 5、`web` 10、`xss` 6。
详细来源与使用纪律见 `pocpack/NOTICE.md`。

重建知识包：

```bash
python3 scripts/pocpack/build.py \
  --source /path/to/win-x64/redteam/pocs \
  --out pocpack/pocs.json \
  --report pocpack/build-report.json
```

### 3. 四个中文红队技能

从 win 包红队技能中选取方向，按 main 的工具、审批和证据模型重写，
而不是直接复制依赖 `redteam_*`、`kb_*` 等 main 不存在工具的旧技能：

- `fofa-recon`：授权范围内 FOFA 侦察、配额控制、范围判断和落库规则。
- `passive-recon`：不主动接触目标的公开情报与交叉确认。
- `web-fingerprint`：通过可记录请求识别框架/中间件/CMS，指纹不等于漏洞。
- `poc-kb`：先查内置方法库，再对照当前版本与证据做最小验证；禁止照抄
  文档中的代码块或把历史资料当成本目标证据。

四个技能默认对 `pentest` 与 `worker` 可见，随 `skills/` 一起打包。
win 包中依赖 fscan/gogo/隧道或旧 `redteam_*` 工具的其余技能未在本批
直接复制，避免出现“加载技能后调用不存在的工具”。

### 4. 可选 FOFA MCP 预置

`mcp/fofa_mcp.py` 是随包提供的 stdio MCP 脚本，只依赖 Python 标准库，
在 Windows 上也会把 stdin/stdout 重配为 UTF-8 以正确承载中文。
首次启动会以事务方式登记一条**禁用的** `FOFA` MCP 预置行：

- command：Unix 为 `python3`，Windows 为 `python`；
- args：`["-u", "mcp/fofa_mcp.py"]`；
- env：`FOFA_EMAIL`、`FOFA_KEY` 占位空值；不会内置任何 key；
- 用户填写、删除或修改过的行不会在重启时被覆盖/复活。

**沙箱限制**：在 `ARTEX_SANDBOX=required` 下，面板不会直接启动 stdio MCP；
默认应使用上面的原生 `fofa_*` 工具。可选 MCP 适合关闭沙箱的本地模式、
外部 MCP 客户端或由管理员另行配置的 MCP 运行时；任务级 MCP 的 profile
环境拒绝凭据型变量名，因此不能把它当作默认沙箱中的 FOFA 配置路径。

### 5. 打包与部署配套

- `Dockerfile` 将 `mcp/` 复制到 `/app/mcp/`。
- `build.sh` 的发布 zip 同时包含 `mcp/`。
- `docker-compose.yml` 传入 `FOFA_EMAIL`、`FOFA_KEY`。上游 GHCR Compose
  未改动，因为其镜像不包含本次合并代码。
- `.env.example` 增加这两项的可选说明。

## 第二批：POC 知识库 Web 页面

第一批的只读知识包现在有了网页入口。第三批在此之上增加了自定义条目
的录入/编辑/删除；当前接口与页面以下文第三批为准。

### 后端 API

两个接口都通过 `s.handle(..., perm.Authenticated, ...)` 注册，和 main
的其他管理 API 使用同一套登录、Cookie/Bearer 与 CSRF 规则：

- `GET /api/poc-pack?q=&category=&limit=&offset=`：按标题、标签、摘要和
  正文检索，支持分类过滤与分页。`limit` 为 1–100（默认 20），`offset`
  从 0 开始；返回条目元数据（不含正文）、`total`、文档总数、分类计数
  和生成日期。查询词上限 400 字符。
- `GET /api/poc-pack/{id}`：返回单篇文档的完整 Markdown 正文、来源和
  SHA-256。

当前实现通过 `pocpack.Rank` 统一合并内嵌包与自定义条目（见第三批）；
Agent 使用的 `poc_search` 仍保持每次最多 20 条、空过滤不返回全库的旧行为。

### 前端页面

- 侧栏 **AI & Tools → POC Library**，路由 `/system/poc-kb`。
- 页面提供标题/数量、250ms 防抖全文搜索、带计数的分类下拉、每页 20 条
  与上一页/下一页分页。
- 点击条目打开右侧详情抽屉，使用 main 已有的 `Markdown` 组件渲染正文
  （沿用其外链与同源图片安全策略），并展示分类、标签、来源和 SHA-256。
- 加载、请求失败重试、空结果和分页状态齐全；列表页和详情页均标明
  “方法参考，不是漏洞证据”，详情禁止把不可信资料当作已确认发现。
- 7 个新增界面词条已补齐全部 10 个语言词典（de、es、fr、id、pt-BR、
  tr、vi、zh-CN、zh-TW）。

## 第三批：POC 人工录入、编辑与 Agent 检索合并

### 数据库与存储层

- 迁移 `db/migrations/0051_poc_entries.sql` 创建 `poc_entries` 表：
  `title`、`category`、`tags`（JSONB 数组）、`summary`、`content`、`source`
  与时间戳；带字段长度/格式 CHECK 约束和 `updated_at` 触发器。
- `db/poc_entries.go` 提供列表、读取、创建、更新、删除；输入经
  `pocpack.NormalizeCustomEntry` 规范化：标题 200 字符、分类小写 slug、
  最多 20 个去重标签、摘要最多 400 字符、正文最多 120,000 字符、来源
  最多 500 字符。空摘要自动从正文派生。
- 自定义条目在 API 中使用 `custom-<数字 id>` 作为 ID；内嵌包保持
  `poc-<hash>`，两者不会冲突。

### API 与 Agent 工具

- 新增受鉴权接口：
  - `POST /api/poc-pack`：创建自定义条目，返回 201 与新条目；
  - `PUT /api/poc-pack/{custom-id}`：整体更新自定义条目；
  - `DELETE /api/poc-pack/{custom-id}`：删除自定义条目。
  对内置 `poc-...` 条目执行更新/删除返回 409。请求体上限 2 MiB，超过
  返回 413；字段校验失败返回 400。
- `GET /api/poc-pack` 现在把内嵌包与全部自定义条目合并后用
  `pocpack.Rank` 统一排序、搜索、过滤和分页；响应新增 `embedded_count`
  与 `custom_count`。`GET /api/poc-pack/{id}` 同时返回内置或自定义条目，
  条目带 `origin`（builtin/custom）与 `editable`。
- `poc_search` / `poc_get` 新增 `agent.PocExtraProvider` 扩展点；server
  在 `New` 中把它接到 PostgreSQL。Agent 现在可以搜索到人工录入的条目，
  用 `custom-...` id 读取全文；无 provider 时仍只用内嵌包。搜索结果
  仍走 data envelope，每次最多 20 条，内容仍被视为不可信参考资料。

### 前端

- **New POC entry** 按钮打开录入抽屉；**Custom** 条目详情提供 **Edit**、
  **Delete**。表单字段：标题、分类（带现有分类 datalist，也允许自定义
  slug）、标签（逗号分隔）、摘要、来源/参考、Markdown 正文；保存后刷新
  列表、打开详情并缓存结果，失败时就地显示服务端错误。
- 删除使用二次确认对话框；内置条目只显示 **Built-in** 徽标，不出现
  编辑/删除按钮。
- 页面文案改为“方法参考，不是漏洞证据”“仅保存 Markdown 文本，条目永远
  不会被执行”；新增/替换的词条补齐 10 个语言词典。
- `_state/poc-editor.ts` 抽取标签解析、编辑器回填和请求体构造逻辑，
  并加入 `poc-editor.test.mjs`（已纳入 `npm run test:poc-editor`）。

## 第四批：侧栏实时态势与仪表盘系统资源

### 轻量侧栏状态

- 新增 `GET /api/sidebar-status`（登录鉴权），一次返回
  `running_tasks`、`queued_tasks`、`paused_tasks`、`pending_approvals`；
  结果来自聚合 SQL（`db.SidebarCounts` 与 `CountPendingIntercepts`），
  不读取任务或审批列表，响应体保持很小。
- 计数口径：运行中 = 未删除、`status='running'`、未暂停且未排队；排队与
  暂停分别排除终态（done/failed/timeout）；待审批沿用既有
  `intercept_pending.status='pending'`。
- 侧栏导航用 React Query 每 8 秒轮询该接口（后台标签页暂停）：
  **Tasks** 显示蓝色运行中任务数，**Approval Records** 显示琥珀色待审批
  数；原先单独轮询 `/api/intercept/pending/count` 的徽标逻辑被合并，旧的
  审批计数接口保留兼容。

### 系统资源卡片

- 新增 `GET /api/system-resources`（登录鉴权）：
  - 跨平台 Go 运行时数据：Go 版本、CPU 数、GOMAXPROCS、goroutine 数、
    heap alloc/inuse/objects、进程运行时长；
  - Linux 主机视角：读取 `/proc/stat` 计算 CPU 使用率（首次请求取 100ms
    双样本），解析 `/proc/meminfo` 的 MemTotal/MemAvailable，读取 `/`
    的 `statfs` 得到磁盘用量；不引入新的 Go 依赖；
  - 非 Linux 平台返回 `host.available=false`，界面如实显示“此平台无法
    获取主机指标”，仍展示运行时数据。
- 仪表盘顶部统计卡之后新增 **System resources** 卡片，每 5 秒轮询：
  主机 CPU/内存/磁盘三栏（百分比、进度条、最近 12 个采样点约 60 秒的
  迷你趋势线），下方展示 Go 堆内存、Goroutines、Go 版本与 GOMAXPROCS。
  首次加载显示骨架，请求失败或尚无数据时显示 `No data` 而不是伪造数值。
- 容器内 `/proc` 与 `/` 反映的是面板容器看到的主机/文件系统视角，不是
  每个任务的 cgroup 限额；该接口只对已登录控制台用户开放，不返回环境
  变量、任务内容或其他进程数据。

## 第五批：Repeater 请求重放与响应对比

### 页面与入口

- 新增 `/function/repeater`（侧栏 **Evidence → Repeater**）。页面读取一条
  抓取请求或发现证据，编辑后通过现有录制代理重放，并与基线响应对比；
  新的请求和响应仍进入流量存储，不会自动改写或绑定到发现证据。
- 入口：
  - 流量详情抽屉头部 **Open in Repeater**，地址为
    `/function/repeater?exchange=<traffic id>`；
  - 发现详情 **Linked traffic** 每项的 **Repeater**，以及证据查看器的
    **Open in Repeater**，地址为
    `/function/repeater?finding=<finding id>&binding=<binding id>`，有任务
    上下文时附带 `context_task`；
  - Repeater 页面的 **Choose request** 请求选择器按最近流量搜索选择。
- 选择器复用 `GET /api/traffic`，250ms 防抖搜索，每次最多显示 50 条，
  展示方法、URL、状态、时间和 Content-Type；流量捕获关闭时显示明确提示。

### 数据加载

- `GET /api/traffic/exchange` 在原有 `req/resp/id/ts` 基础上补充
  `host/method/url/status/content_type/resp_len/rewritten`，使单独通过
  exchange id 打开时也能重建可编辑的方法和 URL；原有字段不变。
- 证据来源复用发现证据接口。
  `GET /api/exploration/findings/{id}/traffic/{binding_id}/body` 现在接受
  `length` 参数：未指定仍为 8 KiB，单次上限提高到 1 MiB；Repeater 以
  512 KiB 分页读取完整正文。
- 为与 `traffic/replay.go` 的边界一致，请求正文超过 8 MiB 时只保留预览并
  禁用发送；基线响应超过 2 MiB 时只加载前 2 MiB 参与对比并明确提示。
  二进制请求同样禁止重放；基线响应为二进制时仍比较状态码和响应头，但
  跳过正文对比。
- WebSocket/SSE 交换仍禁止重放，与 main 现有行为一致。

### 编辑、重放与对比

- 请求卡片支持方法、URL、逐行请求头增删改和正文编辑，以及沿用现有
  流量页的 **Apply capture rewrite rules** 选项。Host 仍由 URL 决定，
  hop-by-hop 与需服务端重算的头不发送，界面以删除线和提示标出。
- 重放继续调用既有的 operator-only `POST /api/traffic/replay`，没有新增
  Agent 工具或直连网络路径；错误状态（400/413/502/503/504）与现有
  Replay 面板一致。
- 响应卡片包含 **Original**、**Replay**、**Compare** 三个标签：
  - Original 显示流量详情或绑定时保存的基线响应；
  - Replay 显示本次重放的状态、耗时、响应头、原始响应，并保留截断与
    “未记录（passthrough）”提示；
  - Compare 比较状态码、响应头和正文。响应头按名称大小写不敏感分组，
    重复头（如 `Set-Cookie`）按值列表比较；正文用行级 LCS 差异显示新增/
    删除/未变行，并统计增加和删除行数。
- 对比限制：正文最多比较每个响应的前 2,000 行，超过时提示；基线超过
  2 MiB 或为二进制时不宣称响应完全一致。响应正文的 CRLF/LF 行尾归一后
  比较。流量详情中已溢出到 blob 存储的基线（只返回 `@blob` 指针预览）
  以及重放接口返回的截断响应都会显示预览/截断告警，也不会宣称完全一致。
- 新增 `web/src/lib/repeater.ts` 纯辅助函数（原始响应解析、请求表单
  初始化、响应头与正文对比）及 `npm run test:repeater` 单元测试，没有
  新增第三方依赖；界面新增/补充 29 个词条，覆盖全部 10 种语言。

## 第六批：自定义 POC 批量导入与导出

### API 与导入格式

- 新增两个受鉴权接口：`GET /api/poc-pack/export` 导出当前全部自定义
  条目，`POST /api/poc-pack/import` 批量导入。两者复用单条录入的校验与
  `pocEntryStore`，不会暴露或修改内嵌只读包。
- 导出信封为：
  ```json
  {"format":"artex-poc-pack","version":1,"exported_at":"2026-12-31T00:00:00Z","entries":[{"title":"...","category":"web","tags":[],"summary":"...","content":"...","source":"..."}]}
  ```
  条目不包含数据库 id、创建/更新时间；导出响应设置 `Cache-Control:
  no-store`，且只包含自定义条目。
- 导入要求 `format` 为 `artex-poc-pack`、`version` 为 `1`，`entries`
  非空，最多 200 条，请求体最多 32 MiB。每个条目仍由
  `pocpack.NormalizeCustomEntry` 校验并规范化（标题 200 字符、分类
  slug、标签最多 20 个、摘要 400 字符、来源 500 字符、正文 120,000
  字符等）。
- 导入先校验全部条目和格式；任一条不合法返回 400 且不写入。通过后按
  “标题 + 分类 + 正文”生成带长度前缀的 SHA-256 指纹，与现有自定义
  条目及本次导入中较早的条目重复者跳过，其余条目通过
  `db.CreatePocEntries` 在单个事务内写入。响应为
  `{"received":N,"imported":N,"skipped_duplicates":N}`。
- 去重只比较自定义条目，不比较内嵌包；导入不会覆盖已有条目。重复导入
  同一文件不会新增副本（全部被计为跳过）。

### 前端

- **POC Library** 工具栏新增 **Import** 与 **Export**：Export 在
  `custom_count` 为 0 时禁用，下载带 UTC 时间戳的
  `artex-poc-pack-*.json`；Import 打开对话框选择 JSON 文件。
- 导入前在浏览器校验信封、版本与条目字段形状；服务端校验错误在对话框
  内展示。成功后关闭对话框、回到第一页、刷新列表并提示导入条数与被跳过
  的重复条数。对话框明确显示每次最多 200 条、32 MiB 的限制。
- 新增 `_state/poc-transfer.ts`（信封解析、序列化、下载文件名）与
  `poc-transfer.test.mjs`；`npm run test:poc-editor` 现在覆盖 7 项测试。
  新增 16 个界面词条，补齐全部 10 种语言。
- 导入内容仍只作为不可信 Markdown 文本保存和展示，不执行任何附件或脚本。

## 第七批：FOFA 凭据的 Web 设置

### 存储与优先级

- 系统设置新增 **FOFA credentials** 卡片，用于配置面板内置
  `fofa_account` / `fofa_search` 使用的 FOFA 邮箱和 API 密钥。
- 设置键 `fofa_email` 与 `fofa_api_key` 加入 `secretSettingKeys`，复用
  现有 AES-256-GCM 静态加密。`GET /api/settings` 只返回
  `fofa_email_set`、`fofa_key_set` 与 `fofa_source`
  （`settings` / `environment` / `none`），从不回显邮箱或密钥。
- `PUT /api/settings` 接受这两个字段：省略表示保持、空字符串表示清除。
  保存或清除后必须仍是完整的一对，否则在写入任何设置前返回 400；含 NUL
  的值同样在写入前拒绝。保存失败且请求含 FOFA 凭据时返回通用错误，不把
  可能涉及秘密设置的底层错误直接回显。
- 保存成功后，Manager 的内存状态立即更新，下一次内置 FOFA 调用即使用
  新凭据；无需重启或重建 Agent。
- Server 启动时通过 `agent.SetFOFACredentialsProvider` 注册凭据来源。
  内置 FOFA 工具每次请求从 Manager 读取完整的一对凭据；没有保存对时
  回退到 `FOFA_EMAIL` / `FOFA_KEY`。已保存的凭据不会写入进程环境变量，
  也不会传给 runner/worker；错误脱敏覆盖当次请求所用的邮箱与密钥。
- 新增 `POST /api/settings/fofa/test`（登录鉴权）：未提供候选字段时测试
  当前生效凭据（保存对优先，否则环境变量）；提供候选字段时测试候选值，
  允许用已保存的一侧补齐，但不与环境变量中的半对混用。它只调用 FOFA 只读
  账户接口，不写入或更新设置，返回 `{ok, error}`；候选邮箱和密钥在错误中
  再次脱敏。接口使用与内置工具相同的全局 1 秒限速。

### 前端与限制

- 设置卡片不回显已保存值：已配置字段只显示“已配置（留空则不变）”提示，
  可以只填写需要更换的一侧；带确认对话框的清除操作会同时清除两半，随后
  自动回退到环境变量。界面显示当前来源，并在只填了一半时提示必须成对保存。
  新增 **Test credentials** 按钮：可用输入框中的新值（与已保存的一侧合并）
  测试，或留空测试当前生效凭据；测试不会保存内容，成功显示绿色状态，失败
  显示脱敏错误。
- 可选的禁用态 FOFA MCP 预置仍读取自身环境变量，不继承 Web 设置，以避免
  向 stdio 子进程注入密钥；Web 设置只影响面板内置工具。
- 新增 19 个界面词条，覆盖全部语言词典；同步更新工具描述、`fofa-recon`
  技能、README 与 `.env.example`。

## 第八批：代理池健康故障转移

### 行为与边界

- 设置键 `proxy_pool_auto_failover` 默认 `false`，通过已登录鉴权的
  `GET /api/settings` 返回、`PUT /api/settings` 修改；无需迁移或重启。
  设置页的 **Proxy pool** 卡片新增 **Automatic failover** 开关。
- 仅当开关为真时，Server 启动的后台循环每 30 秒检查当前活动条目，沿用
  手动 **Check** 的同一套逻辑：读取加密的 `proxy_check_url`，有 echo URL
  时经代理请求它并记录出口 IP，否则只做可达性检查。没有活动条目时不做
  任何事并清除失败计数；手动设置全局代理会按既有语义停用代理池，因此也
  不会被自动切换“恢复”。
- 只有完整结束且失败的检查才累计次数。连续 2 次失败后，从启用、非活动、
  且不是当前活动条目的候选中按 ID 升序选择，从当前活动 ID 之后开始并回绕，
  最多尝试 3 个。每个候选分别执行同样的健康检查并写入已有的检查结果；
  第一个通过的候选激活。全部失败、没有候选或检查过程出错时，当前条目保持
  活动。健康检查通过、活动条目变化、没有活动条目或关闭开关都会清除失败
  计数。第九批将该计数以非敏感设置 `proxy_pool_failover_state` 持久化，
  服务重启后继续累计尚未达到阈值的连续失败。
- 自动检查与手动检查共用 `Server.proxyChecks` 的逐条目防重入。手动 Check
  正在检查当前活动条目时，后台会跳过本轮；候选正被手动检查时只跳过该候选。
  后台检查时手动 Check 返回既有的 409。检查因关闭服务而取消、代理条目在
  检查中被编辑（结果被丢弃）或存储临时错误时，不计为健康失败，也不会触发
  切换。关闭开关会阻止后续候选检查；若在候选检查完成到激活之间关闭，也
  不会继续激活。
- 激活仍走 Manager 的统一保存与应用路径：在一个事务里校验地址、标记活动
  并写入 `global_proxy`，再更新录制代理、浏览器 MCP 配置和内存代理。
  `ActivateProxyPoolEntryIfUnchanged` 与手动激活、设置保存共用
  `globalProxyMu`；第九批为它增加了全局代理路线代次。后台从锁内快照取得
  活动 ID 和代次，锁内再次核对两者，任一变化就返回
  `errProxyPoolActiveChanged` 并放弃切换。手动填写代理、激活其他条目、
  重新应用当前条目或修改活动地址都会推进代次，因此同一活动 ID 的人工
  重放也不会被后台覆盖。代次只在内存中保存：重启后不存在仍在运行的检查，
  不需要把代次持久化。切换成功后仍以尽力而为方式重建 Agent。
- 自动切换只改变受全局代理覆盖的流量，不改变沙箱、目标范围、审批或录制
  规则，也不影响 `web_search_proxy`、LLM 代理等独立路由。
- 日志只含条目 ID、固定结果和检查模式，不包含代理地址、echo URL 或底层
  错误文本。

### 前端与多语言

- **Proxy pool** 卡片说明中明确写出：每 30 秒检查、连续 2 次失败、最多 3 个
  其他启用条目、按 ID 顺序、默认关闭、需要活动条目、不修改手动代理设置，
  以及“通过检查不代表目标接受该代理，且这不是目标封禁检测”。
- 开关保存复用全局代理写锁和失败提示。开启期间设置与代理池查询每 15 秒
  刷新一次，使自动切换后的活动徽标和全局代理卡片能更新；关闭后停止轮询。
- 新增 4 个界面词条，补齐全部 9 个语言词典文件（英文为源语言）。

## 第九批：故障转移收口与代理订阅

### 自动故障转移的持续状态

- 连续失败次数写入非敏感设置 `proxy_pool_failover_state`（JSON：
  `{"active_id":N,"failures":M}`），启动时读取，每次完成一轮检查后如有
  变化再保存。它仍只在当前活动 ID 下累计，达到阈值、健康检查通过、活动
  条目变化、没有活动条目或关闭开关时清零；损坏或越界的保存值被忽略并从
  空计数开始。保存失败不会回滚已经发生的健康检查或阻止本轮切换，只在日志
  中记录固定提示。
- `globalProxyGen` 在 `globalProxyMu` 下随每次全局代理路线写入或应用而
  递增：手动设置全局代理、激活任一池条目、重新应用当前活动条目、修改活动
  条目地址。后台在 `proxyFailoverSnapshot` 中取得活动条目和代次，激活前
  `ActivateProxyPoolEntryIfUnchanged` 在锁内同时核对活动 ID 与代次；任一
  变化都返回 `errProxyPoolActiveChanged`，不修改活动条目、全局代理或 Agent。
  这样“人工重新应用同一条目（ID 没变）”也不会被正在进行检查的后台覆盖。
- 路线代次只在内存中，重启后不存在仍在运行的检查，因此无需持久化；失败
  计数跨重启保留。SQLite 测试覆盖计数编码、合法范围、保存失败不致命；真实
  PostgreSQL 条件激活测试覆盖旧 ID、旧代次以及重新应用同一 ID 后拒绝旧代次。

### 代理订阅

- System Settings 的 **Proxy pool** 卡片新增一个加密保存的 HTTP/HTTPS
  订阅 URL（设置键 `proxy_subscription_url`）。`GET /api/settings` 只返回
  `proxy_subscription_url` 掩码、`proxy_subscription_url_set` 和
  `proxy_subscription_auto_refresh`；`PUT /api/settings` 省略字段表示保持，
  空字符串表示清除，且在写入任何设置前校验格式（最大 4096 字节、仅
  HTTP/HTTPS、必须有主机、无 fragment、端口合法）。含 NUL 同样提前拒绝。
- 新增受登录鉴权的 `POST /api/proxy-pool/subscription/import`。它只使用已
  保存的 URL，不接受请求体中的地址；同一时间只允许一个订阅导入，手动导入
  与后台刷新通过 `proxySubscriptionImportMu` 互斥，冲突返回 409。抓取和
  解析全部成功后才进入写事务；写事务开始前还会重读设置，若 URL 在抓取期间
  被修改或清除则丢弃整批结果。错误响应为固定文本，不包含 URL、令牌、解析
  到的 IP 或响应体，成功响应设置 `Cache-Control: no-store`。
- 支持三种输入：逐行 URI（`http://`、`https://`、`socks5://`，可带
  `#label` 名称）、上述 URI 列表的 Base64（标准/URL-safe、有/无填充），
  以及 Clash YAML 的 `proxies` 列表中 `type` 为 `http`、`https` 或
  `socks5` 的条目。名称去除控制字符并限制为 100 个 Unicode 字符；未命名
  条目使用 `Subscription N`。`vmess`、`vless`、`trojan`、`shadowsocks`、
  带 TLS 的 SOCKS5 及其他无法由当前全局代理使用的协议计入 `unsupported`，
  不会被当作可激活代理保存。
- 响应计数包括 `added`、`existing`、`limited`、`unsupported`、
  `invalid`、`duplicates`；第九批按累加式处理，第十批新增
  `updated`、`disabled`、`kept_active` 并改为带来源标记的同步清理（见下）。
  导入仍按规范化地址去重，达到 `MaxProxyPoolEntries` 后剩余新地址计入
  `limited`。导入本身不会激活任何条目，也不会改变全局代理或 Agent。
- 抓取由面板直连，显式忽略 `HTTP_PROXY` 等环境代理和系统全局代理，只接受
  URL guard 判定的公网地址。该 guard 对初始 URL、每次重定向和实际拨号的
  每个地址重新校验，阻止 DNS 重绑定；重定向沿用现有 guard 的跳数上限并
  逐跳重验；请求 20 秒超时；响应体最多 1 MiB；URI 输入最多 5,000 行、
  单行最多 8,192 字节；YAML 最多
  50,000 个节点并拒绝别名，避免展开攻击。只处理的数据不会被当作脚本执行。
  自建订阅源如位于私网，可将精确的 `host:port` 加入独立的
  `ARTEX_PROXY_SUBSCRIPTION_PRIVATE_ENDPOINTS`；它与
  `ARTEX_LLM_PRIVATE_ENDPOINTS` 互不通用，且只影响订阅抓取，不给任务
  工具或代理池中的新代理授予任何目标网络访问权限。
- 自动刷新开关 `proxy_subscription_auto_refresh` 默认关闭。开启且已有
  URL 时，面板每 6 小时在后台执行一次相同的抓取/导入（首次计划执行在启动
  后 6 小时）；手动刷新按钮始终可用（第十批改名为 **Refresh now**）。关闭
  开关或清除 URL 后不会再
  发起新的后台请求；已开始的抓取若在结束前发现开关关闭或 URL 被修改/清除，
  会在写事务前丢弃结果。界面清除 URL 时同时把开关退回关闭。写事务失败会
  回滚，不改变已有代理池；同步清理规则见第十批。

### 前端与多语言

- 订阅区域明确标注：仅 HTTP/HTTPS/SOCKS5、可用明文/Base64/Clash YAML、
  同步清理规则、手动条目不变、当前活动的已移除条目暂时保留、池上限仍生效、
  URL 加密且 API 不回显。
  导入结果显示新增、已存在、超出上限、不支持与无效数量，失败显示服务端
  固定错误；后台刷新开关带保存中禁用与 toast 反馈。第十批把结果提示扩展为
  更新、停用和保留活动数量，并显示最近刷新状态。
- 第九批新增 12 个界面词条，第十批再新增 7 个，补齐全部 9 个语言词典
  （英文为源语言），当前每种语言有 3291 条词条。
  `ARTEX_PROXY_SUBSCRIPTION_PRIVATE_ENDPOINTS` 已加入
  `.env.example`、Compose 与 ghcr Compose 透传，私有白名单需要重新创建面板
  容器才能生效。

## 第十批：订阅同步清理与刷新状态

### 来源标记与同步清理

- 新迁移 `0052_proxy_subscription_sync.sql` 为 `proxy_pool` 增加
  `subscription_managed BOOLEAN NOT NULL DEFAULT false`。只有走订阅接口新增
  的条目才写 `true`；手动创建、编辑后脱离订阅的条目以及迁移前已经存在的
  所有条目（包括第九批已导入的条目）都是 `false`，刷新不会猜测或改写它们。
- 刷新现在执行同步清理：按规范化地址匹配，新地址以 `subscription_managed=true`
  新增并保持启用；已有手动条目只计入 `existing`，不更新名称；由本订阅管理
  的条目若仍在订阅中，可在名称变化时更新标签（`updated`，不改启用状态），
  已被用户禁用的不会被重新启用；由本订阅管理但已从订阅消失的条目，若未
  活动且启用则停用（`disabled`），若当前活动则保持活动并计入
  `kept_active`，不会删除任何行。活动条目被移除后，需要人工切换；下一次
  刷新才会在它不再活动时停用。
- 对订阅条目手动修改标签或地址会立即使 `subscription_managed=false`，
  从订阅管理脱离；仅切换启用开关不会脱离。用户删除条目后，下次刷新若订阅
  仍包含该地址会重新添加。空订阅（没有任何可用 HTTP/HTTPS/SOCKS5 条目）
  在解析后以 422 拒绝，数据库层也用 `ErrProxyPoolEmptyImport` 拒绝空批次，
  避免异常 HTML 或临时空响应一次停用全部订阅条目前。所有匹配、停用和新增
  在同一事务内完成，失败回滚且不改变已有池；总数上限仍为 100 条，超出的
  新地址只计入 `limited`，过期条目的停用不删除行。
- `Request`/响应新增 `updated`、`disabled`、`kept_active` 计数；接口路径、
  加密 URL、SSRF 防护、后台开关与手动刷新互斥逻辑不变。刷新仍然不会自动
  激活任何代理，也不会改变全局代理、Agent、沙箱或任务范围。

### 最近刷新状态

- 每次实际开始的刷新（手动或后台）在结束时将最近状态写入非敏感设置
  `proxy_subscription_status`。`GET /api/settings` 返回结构
  `proxy_subscription_status`，字段包括 `last_attempt_at`、上次成功时间
  `last_success_at`、`ok`、触发来源 `trigger`（`manual`/`automatic`）、
  固定错误文本 `error` 和成功时的结果计数 `result`。失败的刷新保留之前的
  `last_success_at`；URL 被保存、替换或清除时状态清空。后台开关关闭、URL
  在抓取期间改变等在写入前中止的尝试不会覆盖状态。
- 设置页在订阅区域显示上次刷新时间、手动/自动来源、成功结果计数或脱敏
  错误。代理池条目新增 `subscription_managed` 字段，界面用 **Subscription**
  徽标区分订阅管理的条目；手动编辑名称或地址会移除该徽标（下一次读取时）。
  新增 7 个界面词条，补齐全部语言；当前每种语言 3291 条。

### 仍然保留的边界

- 仍只有一个保存 URL 的订阅源，没有多订阅源管理、订阅源级定时周期、
  刷新历史列表或订阅源删除时的批量回滚；来源标记仅用于当前单源清理。
- 迁移前或第九批已存在的导入条目继续视为手动条目，避免误删；只有本批之后
  新增的订阅条目参与自动停用。活动条目不会被强行停用或替换，仍由运维人员
  决定何时切换。
- 仍只支持 HTTP/HTTPS/SOCKS5；不包含 mihomo 协议转换、订阅测速、目标封禁
  检测或自动激活。

## 第十一批：真实离线 CVE 语料与武器库（知识库）

### 数据与只读边界

- 新 Go 包 `corpus` 打开 win 包真实 `redteam/cve.db` 和
  `redteam/knowledge.db`。部署副本包含 206,833 条 CVE（1999–2026 年）和
  575 条知识（496 条已验证、19 个分类、7 个类型）；原始 win 包不修改。
- 两个 SQLite 文件以 `mode=ro&immutable=1` 打开，复用现有
  `modernc.org/sqlite` 依赖，无 CGO、无新运行时，不迁移也不写入。这是
  独立文件语料，不增加 PostgreSQL 迁移。
- 新增 `config.KnowledgeDir`（环境变量 `ARTEX_KNOWLEDGE_DIR` > 配置
  `knowledge_dir` > 可执行文件同目录下 `knowledge`）和
  `server.WithKnowledgeDir`。缺少或损坏语料只记录告警，不阻止面板启动；
  对应 API 返回明确的 503，不会回退到假数据。运行中不热加载被替换文件。
- CVE 搜索使用原有 FTS5 `unicode61`、`bm25` 排名和英文/数字前缀匹配；
  用户输入先拆词再加引号并以参数绑定到 `MATCH`，输入的 FTS 运算符不会
  进入查询语法。中文等不能由 `unicode61` 切分的词使用多列参数化
  `LIKE ... ESCAPE '\'` 字面回退。分类、类型、年份、厂商等过滤同样绑定参数。
- 列表默认 20 条、最大 100 条；非法分页/过滤返回 400，未知条目 404，缺失
  语料 503。API 只选安全字段：历史验证备注、任务 ID/名称、目标资产、
  使用记录、命中次数和创建人不会出现在列表或详情。参考链接解析后只保留
  `http`/`https`，客户端再用 `httpHref` 校验，不预取链接。

### API 与前端

- 新增鉴权路由 `GET /api/knowledge/cves`（`q`、`year`、`vendor`、`limit`、
  `offset`）、`GET /api/knowledge/cves/{id}`、
  `GET /api/knowledge/pocs`（`q`、`category`、`kind`、`verified`、`limit`、
  `offset`）和 `GET /api/knowledge/pocs/{id}`（数字 ID 或稳定 code）。
- AI 与工具侧栏增加 **CVE 语料**（`/system/cve-corpus`）和
  **武器库（知识库）**（`/system/weapon-library`）。页面复用 React Query、
  Sheet、安全 Markdown 和现有 UI 组件，提供搜索、筛选、分页、详情、加载
  骨架、错误重试与空状态。
- CVE 页面显示 206,833 条规模、1999–2026 年下拉、厂商过滤和参考链接；
  知识库显示 575/496 条规模、分类/类型/验证筛选、标签、使用说明和参考
  内容。知识页面明确标注不可信、只读、永不执行，不提供执行或注册工具的
  入口。两者共新增 27 个界面词条，补齐 9 个语言词典（各 3318 条）。
- 知识条目的标题、描述、使用说明和正文本身仍可能包含历史目标痕迹；不返回
  专用元数据不等于正文已自动脱敏。界面提示、部署文档和备份说明均将其作为
  敏感资料处理。

### 仍然保留的边界

- 尚未把 `nuclei-templates` 的 14,365 个模板导入知识库，也没有模板执行、
  `redteam/pocs` 脚本执行或 Agent 工具注册入口。
- 知识库是历史参考资料的只读检索，不判断内容是否适用于授权目标，也不
  自动生成或验证发现。C2、Shell 管理、破甲模式、快速开始/外网打点/
  内网横向定制流程、上手说明应用内页面和垃圾清理页面仍未移植。

## 第十二批：Nuclei 模板只读索引与检索

### 构建器与索引边界

- 新 Go 包 `nuclei` 使用已有 `gopkg.in/yaml.v3` 解析 win 包
  `nuclei-templates` 的真实 YAML。14,057 个 `.yaml`/`.yml` 中 14,035 个
  有效模板全部纳入，22 个无顶层 `id` 的 profiles/helper 跳过，0 个解析
  错误、ID 唯一；6 个严重等级（含 266 个 `unknown`，主要是 workflows）
  和 11 个类型目录。最大模板 `wordpress-plugin-detect.yaml` 为 9,610,081
  字节。
- 新命令 `cmd/nuclei-index` 把 ID、名称、描述、严重等级、类型、标签、
  作者、CWE、CVSS、参考链接、相对来源路径、SHA-256、原始 YAML 写入
  派生 SQLite 索引，并为元数据与原始 YAML 建立 FTS5（`unicode61`）。
  构建过程只读模板；生成文件采用临时文件+备份替换，失败不破坏旧索引。
  当前真实索引 71,454,720 字节；导入数据库以 `mode=ro&immutable=1` 打开。
- 搜索继续把用户文本拆词、加引号并作为参数绑定到 `MATCH`，英文/数字
  使用前缀匹配，中文/假名/韩文使用参数化 `LIKE` 回退；severity、family
  和分页参数均校验。缺失或损坏索引不阻止面板启动，仅对应 API 返回 503。
- 详情 YAML 预览限制为 262,144 字符并返回 `raw_size`/`truncated`，避免
  9 MB 以上模板拖慢常规详情响应；完整原始 YAML 由鉴权下载路由返回附件，
  带 `Content-Disposition: attachment`、`Cache-Control: no-store` 和
  `X-Content-Type-Options: nosniff`。两者均不执行模板。

### API 与界面

- 新增鉴权路由 `GET /api/knowledge/nuclei`（`q`、`severity`、`family`、
  `limit`、`offset`）、`GET /api/knowledge/nuclei/{id}` 和
  `GET /api/knowledge/nuclei/{id}/download`。
- AI 与工具侧栏新增 **Nuclei 模板库**（`/system/nuclei-templates`）。
  页面提供全文搜索、严重等级/类型分面筛选、分页、详情抽屉、作者/CVSS/
  CWE/来源、参考链接、有界 YAML 预览和完整下载；固定提示模板内容不可信、
  永不执行，没有执行、扫描或注册为工具的入口。12 个新词条补齐 9 个语言
  词典（各 3330 条）；生产前端为 38 个路由。

### 仍然保留的边界

- 本批只提供模板检索与下载，不提供模板执行/发起扫描，不改变沙箱、目标
  审批、拦截、鉴权或范围；模板实际使用仍需独立的安全设计与授权流程。
- 模板正文是第三方/历史资料，可能过时或带有默认凭据、示例主机和攻击
  载荷；应视为不可信数据并验证适用版本与授权范围。

## 第十三批：快速开始就绪检查与上手说明

- 新增鉴权 API `GET /api/onboarding`：读取当前 `BuildVersion`、LLM 全局
  就绪状态、sandbox 模式、runner 健康状态和隔离状态。runner 探测限制为
  2 秒，错误只返回 `runner_unavailable`、`docker_unavailable`、
  `health_timeout` 或 `health_failed` 等固定代码，不返回 runner URL、token
  或原始错误；`ready` 要求 LLM 已配置、sandbox 为 required 且 probe 成功。
  缺少 runner 或 LLM 只体现在返回值中，不改变配置、不启动任务。
- 新增 `/quick-start`（总览 → 快速开始）：显示实时准备状态、LLM/沙箱/隔离
  阻断原因和配置链接，并提供任务、系统配置、上手说明及四个真实知识库
  页面（POC/CVE/知识库/Nuclei）的快捷入口。在未配置 LLM 或 runner 不可用
  时，页面会如实显示阻断原因和隔离降级，而不是伪造“可用”。2027-01-01
  本机已配置两者，当前接口返回 `ready=true`，但 Windows 面板本体的隔离
  仍为 `degraded`。
- 新增 `/guide`（总览 → 上手说明）：六步授权任务流程（授权与范围、模型、
  沙箱、任务模板、复核、报告），并明确提示不能为启动任务而关闭鉴权、范围
  检查、目标审批门禁或沙箱。
- 新增 24 个界面词条，补齐 9 个语言词典（各 3354 条）。生产前端为 40 个
  路由。没有实现批量添加目标、预设攻击场景按钮、数据窃取/变现快捷流程、
  C2/Shell 管理或任何新的执行能力；这些不在本批的安全边界内。

## 第十四批：只填网站的快速任务

- 任务页顶部在“新建任务”旁新增 **快速任务**。对话框只有一个网站字段：
  裸域名自动补 `https://`，拒绝带用户名/密码的 URL 和非 `http(s)` 协议，
  丢弃不会发送到服务器的 fragment。它自动生成名称、说明和可测试 Goal；
  Goal 包含目标网站与成功条件，明确不得做破坏性操作、拒绝服务、数据外泄、
  凭据窃取或范围外测试，并包含 80 字符下限的兜底。9 种语言的目标均已
  实测超过 80 字符。
- 创建参数从 `initialCreateTaskForm` 读取新建任务的默认值：standard worker、
  coverage 开启、turbo 开启、无 LLM 配置链/分类/凭据/拦截规则、10 分钟
  心跳、超时 0 等；由于网站就是本次范围，显式保持 `target_gate=true`，
  避免 `auto` 在仅有 Goal 网站时推导为关闭。后端会在创建后从 Goal 中
  `seedInitialOperatorScope`，不改变范围审批、鉴权或沙箱。
- 提交前实时调用 `/api/onboarding`。在 LLM 或 runner 不可用时，对话框明确
  列出阻断原因并禁用提交；环境就绪后才会发出创建请求。页面不提供绕过沙箱
  或启动无 LLM 任务的开关。2027-01-01 本机环境就绪后，对话框不再显示阻断，
  填写网站后提交按钮启用。
- 普通新建任务的 Goal 字段下方显示最低 80 字符、必须包含测试对象（URL、
  域名、IP 或路径）的提示和实时字符数，解释“goal is too short”后端错误。
  未修改后端 goal gate，短目标仍继续由服务端拒绝。
- 9 个新词条补齐全部语言（各 3363 条）。生产前端仍为 40 个路由；没有新增
  API、数据库迁移或执行能力。

## 维护修复：Next 16 静态导出的 RSC 分段路径（0.7.2-winpack.b19）

- 客户端导航出现点击后停留在旧页面或 `Loading…`，而后端、RSC 响应和 JS
  分块均正常。原因是 Next.js 16.5.3 在静态导出时把部分 RSC 分段载荷写入
  嵌套目录（如 `quick-start/__next.!KG1haW4p/quick-start/__PAGE__.txt`），
  浏览器预取却请求扁平文件名
  `quick-start/__next.!KG1haW4p.quick-start.__PAGE__.txt`。Go 静态服务的
  SPA 回退对不存在的文件返回了 `200 text/html`，客户端路由器收到非
  flight 内容后无法完成渲染。这是上游问题
  [vercel/next.js#85374](https://github.com/vercel/next.js/issues/85374)。
- 新增 `web/scripts/flatten-rsc-payloads.mjs`：构建后扫描 `out`，把每个
  `__next.*` 目录下的嵌套 `.txt` 载荷按浏览器请求的扁平点号文件名复制
  一份；保留原文件、路径冲突时报错、重复运行不会重复写入。`web/package.json`
  的 `build` 与 `build:static` 会在 `next build` 结束后自动执行它。当前
  导出生成 36 个扁平化副本。
- 没有修改后端路由、鉴权、沙箱、目标门禁或依赖版本，也没有改变页面功能。
  排查中曾临时试验 `optimisticRouting: false` 和 `loading.tsx`，确认都不能
  修复根因，最终版本已还原这两项试验，只保留 RSC 路径适配。
- 另记录本机部署环境修复：`ARTEX-PG16` 服务在运行中拒绝新后端连接，日志为
  `could not open shared memory segment "Global/PostgreSQL....": Permission
  denied`，导致 `[auth] session lookup failed` 与部分 API 500。面板和
  PostgreSQL 服务重启后，服务运行账户由 `NetworkService` 改为
  `LocalSystem`；数据库数据、鉴权规则和安全边界未变。详见部署目录的
  `DEPLOYMENT.zh-CN.md`。

## Windows 沙箱运行器部署（2027-01-01）

- 为让现有 Windows 原生面板 b19 真正执行容器沙箱，启用了
  `Microsoft-Windows-Subsystem-Linux` 与 `VirtualMachinePlatform`，安装
  WSL 3.0.5.0（内核 6.18.58.1）及 Docker Desktop 4.103.0（WSL2 后端、
  Linux 引擎 29.10.2）。Docker Desktop 的 `AutoStart` 设为 `true`，
  `admin` 加入 `docker-users`，`com.docker.service` 启动类型为 Automatic。
- 拉取并运行官方 GHCR 镜像 `ghcr.io/baarai/artex-runner:0.7.2`，仅发布到
  `127.0.0.1:8789` 且 `restart=unless-stopped`，保留 `no-new-privileges`、
  `cap-drop ALL` 与仅 `CHOWN` 的权限；worker 和 egress-proxy 使用
  `ghcr.io/baarai/artex-worker:0.7.2` 与
  `ghcr.io/baarai/artex-egress-proxy:0.7.2`。runner 挂载 Windows 绑定的
  `data\tasks`、`data\egress-audit`、只读 `skills` 和 Docker socket。
- 随机生成 runner 令牌并存入仅当前管理员和 SYSTEM 可读写的
  `credentials\runner.env`；部署目录的 `scripts\start-artex.ps1` 只在面板
  进程中加载 `ARTEX_RUNNER_URL` 与 `ARTEX_RUNNER_TOKEN`，不输出令牌。
  没有修改后端代码、schema、鉴权、目标门禁或沙箱要求。
- 验证：`/api/onboarding` 返回 `ready=true`、`llm_configured=true`、
  `sandbox.ready=true`、runner `v0.7.2`；无网络、无攻击性的探针让 worker
  以 `uid=10001` 运行并成功写入 `/workspace`；新无头 Chrome 的 13 项检查
  确认快速任务对话框显示“可以运行任务”，输入网站后提交按钮启用，且没有
  `POST /api/tasks`。Docker 引擎重启后 runner 自动恢复，`AutoStart` 保持
  `true`。
- 已知限制：这个混合部署未设置 `ARTEX_CAPTURE_UPSTREAM`，worker
  egress-proxy 的业务 HTTP(S) 流量不会进入 Windows 面板 8788 录制代理的
  录制链；egress 审计仍写入 `data\egress-audit`。需要 worker 流量录制时
  应进一步把录制代理接入 Docker 网络或改用官方完整 Compose 栈。

## 验证记录

已运行并通过：

```text
go test ./pocpack -count=1
go test ./agent -run 'Test(FOFA|POC|NewTools)' -count=1
go test ./agent -run '^TestDeferredBuiltinSchemaByteReduction$' -count=1
go test ./server -run 'Test(ShippedSkillsParseCleanly|MergedWinPackSkillsUseNativeTools|DeferrableBuiltinNames)' -count=1
go test ./intercept -run TestDeferrableBuiltin -count=1
go test ./db -run 'Test(FofaMCPSeedSpec|MergedWinPackSkillsHaveDefaultVisibility|SeedFofaMCP)' -count=1 -v
go build -o artex-merge-test.exe ./cmd/artex
# 第二批后端
go test ./pocpack -count=1
go test ./server -run 'Test(PocPack|EveryRouteHasPermission|NoRawRouteRegistration)' -count=1 -v
# 第二批前端
node node_modules/typescript/bin/tsc --noEmit
node scripts/check-i18n.mjs
node --test scripts/i18n.test.mjs
# Unix：NEXT_EXPORT=1 node node_modules/next/dist/bin/next build
# PowerShell：$env:NEXT_EXPORT='1'; node node_modules/next/dist/bin/next build
go build -tags embedui -o artex-embed-test.exe ./cmd/artex
# 第三批后端
go test ./pocpack -count=1
go test ./agent -run 'Test(POC|FOFA|NewTools)' -count=1
go test ./server -run 'Test(PocPack|PocCustom|PocEmbedded|PocExtra|EveryRouteHasPermission|NoRawRouteRegistration)' -count=1 -v
go test ./db -run 'TestPocEntriesCRUD|TestFofaMCPSeedSpec' -count=1 -v
# 第三批前端
node node_modules/typescript/bin/tsc --noEmit
node scripts/check-i18n.mjs
node --test 'src/app/(main)/system/poc-kb/_state/poc-editor.test.mjs'
# 第四批后端
go test ./server -run 'Test(SidebarStatus|SidebarAndResource|SystemResources|ParseCPUStat|ParseMemInfo|ResourcePercent|EveryRouteHasPermission|NoRawRouteRegistration)' -count=1 -v
go test ./db -run TestSidebarCountsQuery -count=1 -v
# Linux 交叉编译（验证 /proc 与 statfs 实现）
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/artex
# 第四批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:i18n
# 第五批后端
go test ./server -run 'Test(ClampEvidencePreviewLength|ExchangeViewShowsGzipText|TrafficReplay|AdversarialReplayRouteRejectsNonBoolApplyRules|EveryRouteHasPermission|NoRawRouteRegistration)' -count=1 -v
go test ./traffic -run 'Test.*Replay' -count=1
go build ./cmd/artex
# 第五批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:repeater
npm run test:replay
npm run test:i18n
# 第六批后端
go test ./server -run 'Test(PocPack|EveryRouteHasPermission|NoRawRouteRegistration)' -count=1 -v
go test ./db -run TestPocEntries -count=1 -v
go test ./agent -run 'Test(POC|FOFA|NewTools)' -count=1
go test ./pocpack -count=1
go build ./cmd/artex
# 第六批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:poc-editor
npm run test:i18n
# 第七批后端
go test ./agent -run 'Test(FOFA|POC|NewTools)' -count=1 -v
go test ./server -run 'Test(ValidateFofa|FOFAStatus|PutSettings|EveryRouteHasPermission|NoRawRouteRegistration)' -count=1 -v
go test ./agent -run TestCheckFOFACredentialsWithTestServer -count=1 -v
go test ./server -run TestTestFOFA -count=1 -v
go test ./db -run 'TestSecrets|TestRotateSecretKey' -count=1 -v
go build ./cmd/artex
# 第七批前端
node node_modules/typescript/bin/tsc --noEmit
node --test 'src/app/(main)/system/settings/_state/fofa-settings.test.mjs'
npm run test:i18n
npm run test:reducers
# 第八批后端
go test ./server -run 'Test(ProxyFailover|ProxyPoolAutoFailoverSetting|ActivateProxyPoolEntryIfUnchanged)' -count=1 -v
go test ./server -run 'Test(PutSettings|EveryRouteHasPermission|NoRawRouteRegistration)' -count=1 -v
go build ./cmd/artex
# 第八批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:i18n
npm run test:reducers
# 第九批后端
go test ./server -run 'Test(ProxyFailover|ProxySubscription|ValidateProxySubscriptionURL|ParseProxySubscription|ProxyPoolAutoFailoverSetting|ActivateProxyPoolEntryIfUnchanged|SyncSubscriptionProxyPool|PutSettings|EveryRouteHasPermission|NoRawRouteRegistration)' -count=1 -v
go test ./db -run 'TestSecrets|TestRotateSecretKey' -count=1 -v
go build ./cmd/artex
# 第九批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:i18n
npm run test:reducers
# 第十批后端
go test ./server -run 'Test(ProxyFailover|ProxySubscription|ValidateProxySubscriptionURL|ParseProxySubscription|ProxyPoolAutoFailoverSetting|ActivateProxyPoolEntryIfUnchanged|SyncSubscriptionProxyPool|PutSettings|EveryRouteHasPermission|NoRawRouteRegistration)' -count=1 -v
go test ./db -run 'TestSecrets|TestRotateSecretKey' -count=1 -v
go build ./cmd/artex
# 第十批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:i18n
npm run test:reducers
# 第十一批后端
go test ./corpus ./config -count=1
go test ./server -run 'TestKnowledge|TestEveryRouteHasPermission|TestNoRawRouteRegistration' -count=1 -v
go build -tags embedui ./cmd/artex
# 第十一批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:i18n
npm run test:navigation
npm run test:reducers
NEXT_EXPORT=1 npm run build
# 第十二批后端
go test ./nuclei -count=1
go test ./server -run 'Nuclei|Knowledge|TestEveryRouteHasPermission|TestNoRawRouteRegistration' -count=1
go run ./cmd/nuclei-index -templates <win 包 nuclei-templates> -out <临时索引>
go build -tags embedui ./cmd/artex
# 第十二批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:i18n
npm run test:navigation
npm run test:reducers
NEXT_EXPORT=1 npm run build
# 第十三批后端
go test ./server -run 'Onboarding|TestEveryRouteHasPermission|TestNoRawRouteRegistration' -count=1
go test ./nuclei ./corpus ./config -count=1
go build -tags embedui ./cmd/artex
# 第十三批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:i18n
NEXT_EXPORT=1 npm run build
# 第十四批前端
node node_modules/typescript/bin/tsc --noEmit
npm run test:i18n
npm run test:reducers
NEXT_EXPORT=1 npm run build
```

其中数据库预置测试在没有 PostgreSQL 配置时会按仓库既有约定跳过；
FOFA MCP 脚本另做了无网络的 stdio 初始化与 `tools/list` 冒烟，
返回 `fofa_search`、`fofa_account` 两个工具。

第二批的 `tsc --noEmit` 通过；i18n 检查通过，运行时测试 28 项全部通过；
Next 静态导出在 34 个页面中包含 `/system/poc-kb`；把 `web/out` 嵌入后
`go build -tags embedui ./cmd/artex` 成功。前端依赖已按 `package-lock.json`
安装到工作副本的 `web/node_modules`（构建产物 `web/.next`、`web/out` 和
`node_modules` 都是 `.gitignore` 已忽略的生成物）。

第三批的 `pocpack`、`agent`、`server` 针对性测试与 POC 迁移测试全部通过；
`tsc --noEmit`、`npm run test:i18n`（28 项）和 `npm run test:poc-editor`
（3 项）通过；Next 静态导出仍包含 `/system/poc-kb`；最终 `web/out` 嵌入后
`go build -tags embedui ./cmd/artex` 成功。由于本机没有可用 PostgreSQL，
真实数据库的 CRUD 测试仍按既有约定跳过（见下）。

第四批的侧栏状态、路由注册、CPU/内存解析与百分比计算测试全部通过；
Windows 与 Linux（`GOOS=linux GOARCH=amd64 CGO_ENABLED=0`）均编译成功，
确认 Linux 专用的 `/proc`、`statfs` 实现可用。`tsc --noEmit` 通过；
`npm run test:i18n`（28 项）与 `npm run test:poc-editor`（3 项）继续通过；
Next 静态导出（34 个路由）成功，最终 `web/out` 嵌入后
`go build -tags embedui ./cmd/artex` 成功。`TestSidebarCountsQuery` 因
本机无可用 PostgreSQL 按既有约定跳过，聚合 SQL 尚未在真实数据库上执行。

第五批的 11 项 Repeater 辅助测试通过；Node `test:replay` 8 项与
`test:i18n` 28 项通过；`tsc --noEmit` 通过。新增的
`TestClampEvidencePreviewLength`、`TestExchangeViewShowsGzipText`（同时
核对 `host/method/url/status` 元数据）、路由权限与路由注册测试通过，
`go test ./traffic -run 'Test.*Replay'` 通过。需要 PostgreSQL 的
`TestTrafficExchangeCarriesIdentity`、`TestTrafficReplayRoute*` 等按既有
约定跳过，真实流量重放的端到端验证仍需在带数据库的 Linux/CI 环境补跑；
`go build ./cmd/artex` 通过。Next 静态导出包含 `/function/repeater`，
最终 `web/out` 嵌入后 `go build -tags embedui ./cmd/artex` 成功。

第六批的 POC 批量导入/导出处理器测试、认证路由测试和重复键测试通过；
`go test ./agent -run 'Test(POC|FOFA|NewTools)'`、`go test ./pocpack` 与
`go build ./cmd/artex` 通过；`tsc --noEmit` 通过，`npm run test:poc-editor`
（7 项）与 `npm run test:i18n`（28 项）通过；Next 静态导出（35 个路由）
包含 `/system/poc-kb`，最终 `web/out` 嵌入后
`go build -tags embedui ./cmd/artex` 成功。`TestPocEntriesCRUD` 与
`TestPocEntriesBulkCreate` 因本机没有可用 PostgreSQL 跳过；批量写入事务
尚未在真实数据库上执行，需在带数据库的环境补跑。

第七批的 `TestFOFACredentialsProviderAndEnvFallback`、
`TestCheckFOFACredentialsWithTestServer`、`TestValidateFofaCredentialUpdate`、
`TestFOFAStatusAndCredentials`、`TestTestFOFAUsesCandidateOrConfiguredCredentials`、
`TestTestFOFARejectsInvalidRequests` 以及扩展后的 `PUT /api/settings` 校验
测试通过；`go test ./agent -run 'Test(FOFA|POC|NewTools)'`、`go test ./server -run
'Test(ValidateFofa|FOFAStatus|PutSettings|EveryRouteHasPermission|NoRawRouteRegistration)'`
与 `go build ./cmd/artex` 通过。`tsc --noEmit` 通过；FOFA 表单辅助测试 7 项
通过（`npm run test:reducers` 共 400 项全部通过），`npm run test:i18n`（28 项）
通过；Next 静态导出（35 个路由）包含
`/system/settings`，最终 `web/out` 嵌入后 `go build -tags embedui ./cmd/artex`
成功。需要 PostgreSQL 的 secrets / `TestRotateSecretKey` 真实数据库测试按既有
约定跳过；SQLite 上的设置校验测试通过，但加密设置写入与 Web UI 到数据库的
端到端验证仍需在带 PostgreSQL 的环境补跑。

第八批的候选过滤/回绕/上限、连续失败计数、活动条目变化中止、检查期间关闭
开关、候选忙碌或激活失败后继续尝试、存储异常、上下文取消和日志脱敏测试
全部通过；`TestProxyPoolAutoFailoverSetting` 在 SQLite 上验证了默认关闭、
PUT/GET 持久化与省略字段不改变已保存值。当时的活动条目条件激活测试
（第九批升级为 `ActivateProxyPoolEntryIfUnchanged`）需要 PostgreSQL，本机
按既有约定跳过；真实数据库上的条件激活与人工切换并发行为仍需在带数据库
的环境补跑。合并后的路由权限和路由注册测试、`go build
./cmd/artex` 通过；`tsc --noEmit`、`npm run test:i18n` 和
`npm run test:reducers` 通过。Next 静态导出（35 个路由）和将 `web/out`
嵌入后的 `go build -tags embedui ./cmd/artex` 成功。自动故障转移没有用真实
代理端点和真实数据库作端到端演练。

第九批的故障转移持久化与路线代次测试、订阅 URL 格式、URI/Base64/Clash
YAML 解析、私网拦截与独立白名单、响应大小限制、手动接口、订阅 URL 在抓取
期间被替换、后台刷新在抓取期间被关闭、自动刷新默认关闭以及设置脱敏测试
全部通过（SQLite/httptest；该相关 server 套件 29 个顶层测试通过）。
`TestActivateProxyPoolEntryIfUnchanged` 与
`TestSyncSubscriptionProxyPool` 需要 PostgreSQL，在本机跳过；真实数据库上的
路线代次条件激活、订阅批量写入事务和密钥轮换后新密文设置的读取仍需在带
数据库的环境补跑。路由权限、路由注册和设置校验回归测试通过；`go build
./cmd/artex`、`tsc --noEmit`、`npm run test:i18n`、`npm run test:reducers`、
Next 静态导出和嵌入 35 个路由前端的 `go build -tags embedui ./cmd/artex`
均通过。订阅抓取只用本地 httptest 服务验证，没有访问真实第三方订阅源。

第十批新增的同步清理与刷新状态测试通过（该相关 server 套件 31 个顶层测试
通过）：SQLite/httptest 覆盖空订阅拒绝、
成功状态、失败保留上次成功时间、固定错误文本、手动/自动触发来源、
`subscription_managed` API 字段、订阅刷新结果新计数和设置脱敏。
`TestSyncSubscriptionProxyPool` 需要 PostgreSQL，覆盖来源标记、已启用/停用
条目的名称更新、主动条目保留、停用过期条目、空批次拒绝、手动编辑脱离订阅
管理以及非法地址写前拒绝；本机跳过，仍需在带数据库的环境补跑。数据库迁移
`0052_proxy_subscription_sync.sql` 的真实数据库应用也需补跑；其余构建、类型、
i18n、reducer、Next 与嵌入构建均通过。

本机原生 Biome 可执行文件缺少运行库，无法执行 `npm run check`；因此使用
与项目同版本（2.5.1）的官方 Biome WASM API 格式化了本次修改的 TS/TSX
文件。WASM API 无法读取 `package.json` 的依赖声明，所报的
`noUndeclaredDependencies` 为工具限制；它仍报告了与既有文件同类的风格
提示（`useSortedClasses`、`noNestedTernary`），不阻断 Next 构建。

更大范围的 `go test ./agent ./intercept ./pocpack ./db ./server -count=1`
在 Windows 上仍列出若干既有失败（本批相关的技能解析、延迟工具声明、
FOFA/POC 工具测试均通过）。这些失败（例如 `TestSkillRelPath` 的路径
分隔符、`TestPromoteStagedUploads*`、`TestExecPython`、以及要求
`statat`/POSIX 路径的 `TestCodeToolPaths`）在未改动的原始 `main` 上
用相同测试复现，属于当前快照在 Windows 上的既有问题，不是本批回归。
完整数据库回归需要在带 PostgreSQL 的 Linux/CI 环境运行。本机尝试用
win 包自带的 PostgreSQL 启动一次性测试实例时，因缺少 VC++ 运行库
未能成功，因此 `TestSeedFofaMCP` 与 `TestPocEntriesCRUD` 在本机被跳过；
相关存储表按 db 包既有风格编写并经编译，CRUD API 的单元测试使用内存
store 覆盖，接入真实 PostgreSQL 的写入验证仍需在 Linux/CI 环境补跑。

第十一批的 37 个路由 Next 静态导出与嵌入构建通过；真实部署 API 验证了
206,833 条 CVE、2024 年 38,718 条、知识库 575/496 条、CVE/知识库搜索与
中文回退，以及 401/400/404 行为。无头 Chrome 登录后的真实页面验证 21 项
通过（搜索、详情抽屉、参考链接、中文文案、控制台 0 错误、0 未捕获异常）。
Go 单元测试同时覆盖注入样式输入、分页/过滤边界、缺失/损坏语料、私有字段
不泄露，以及查询前后数据库 SHA-256 不变。Biome WASM 对新页面给出的
`useSortedClasses` / `noNestedTernary` 与既有页面同类，不阻断 Next 构建。

第十二批的 `nuclei` 单元测试覆盖 YAML 解析、非模板跳过、重复 ID、FTS5
搜索、严重等级/类型筛选、分页、中文回退、注入样式输入、缺失/损坏索引、
有界预览与完整原文读取。真实 win 包索引构建统计为 14,035 模板、22 跳过、
0 解析错误、索引 71 MB；部署 API 验证了 14,035 条、log4j 50 条、
critical 1,985 条、http 11,654 条、workflows+unknown 207 条和 9.61 MB
模板完整下载。无头 Chrome 验证了新页面中文标题、真实数据、搜索、详情、
不可执行提示与浏览器下载（生成完整 935 字节 YAML），14 项通过且 0 控制台
错误；Next 静态导出为 38 个路由。

第十三批的 `onboarding` 测试覆盖未配置环境、健康 runner、Docker 不可用、
健康检查超时和未登录 401，并验证路由权限。部署 API 实测当前 Windows 实例
返回 `ready=false`、LLM 未配置、`sandbox.mode=required`、runner 不可用
（`health_timeout`）和隔离降级。无头 Chrome 验证快速开始页（实时阻断、
LLM/沙箱/隔离状态、快捷入口）与上手说明页 14 项通过，0 控制台错误；Next
静态导出为 40 个路由。未添加批量目标导入、攻击预设按钮、数据窃取流程、
C2/Shell 管理或新的执行能力。

第十四批的 URL 归一化、凭据/协议拒绝和 Goal 长度测试通过；reducer 套件
含新增 3 项共 403 项通过，`tsc --noEmit` 与 i18n（3270 个调用键、9 种语言
各 3363 条）通过；Next 静态导出仍为 40 个路由。无头 Chrome
验证按钮位于“新建任务”旁、网页可输入、环境阻断时禁用提交、普通表单显示
80 字符提示；通过拦截 `/api/onboarding` 与 `POST /api/tasks` 检查就绪路径，
请求中的 Goal 为 116 字符（zh-CN）、包含网站、`target_gate=true` 且其余
字段为默认值，25 项全部通过；没有向后端真正创建测试任务。

b19 的 RSC 扁平化适配器单元测试通过（嵌套路径映射、原文件保留、幂等）；
next.config 配置相关 4 项与 RSC 适配器 1 项测试通过，Next 静态导出仍为
40 个路由，并在构建后生成 36 个扁平化分段副本。部署后无头 Chrome 验证
任务、LLM、智能体、技能、Nuclei 模板等主要页面的客户端导航全部完整渲染；真实鼠标按钮审计 36 项通过
（顶部搜索/关闭、侧栏折叠、企业切换、用户菜单/偏好设置、侧栏“任务”与
“Nuclei 模板库”真实点击导航，以及快速任务、LLM 创建、创建智能体、
新建 Skill、新增 POC 条目），0 控制台错误/警告、0 未捕获异常、0 失败
请求。数据库恢复后管理员登录、任务列表、LLM 列表和三个知识库 API 均
正常，PostgreSQL 日志不再出现新的共享内存错误。测试环境本身限制了系统
`%TEMP%` 写入，构建使用工作区临时目录；这与应用功能无关。

## 明确留到后续的内容

- `nuclei-templates` 的脚本或模板执行入口，
  以及更完整的技能资料范围。第十二批已用 14,035 个有效模板建立只读 FTS5
  索引并提供完整 YAML 下载；仍没有脚本/模板执行入口，也不会把知识内容
  注册为可执行工具。
- IP 代理池的多订阅源管理与 mihomo 多协议自动化：第十批已支持单个保存
  URL 订阅的同步清理、来源标记和最近刷新状态（仅 HTTP/HTTPS/SOCKS5），
  仍不提供多订阅源管理、每个订阅源独立周期、刷新历史列表、mihomo 协议
  转换/网关、测速或目标封禁检测；这些仍需单独设计与默认沙箱出站策略的
  衔接。
- C2 会话管理与命令下发：包内无源码可复用，属于独立子系统。
- POC 条目的附件、图片、可执行脚本上传及 Markdown 归档导入尚未支持；
  当前批量导入/导出只处理自定义条目的 JSON 文本，不包含内嵌只读包，
  也不会覆盖已有条目。
- Repeater 的多标签会话、草稿持久化、二进制请求与 WebSocket/SSE 重放
  尚未支持；当前对比仅覆盖状态码、响应头与文本正文（每侧最多前 2,000
  行），不比较 HTTP 版本或状态短语。重放产生的新流量不会自动绑定到
  发现证据。
- 可选的禁用态 FOFA MCP 预置仍从自身环境读取 `FOFA_EMAIL` / `FOFA_KEY`，
  不继承 Web 设置或凭据测试结果；如需让该 MCP 也使用设置页凭据，需要另行
  设计向 stdio 子进程注入密钥的安全方案。

## 安全提示

- Nuclei 模板来自公开/历史数据库，包含检测规则、默认凭据和可能的攻击
  载荷，只能作为不可信参考数据。检索、预览和下载不会执行模板；实际扫描
  必须另经授权范围、沙箱 runner 和审批约束，不要把下载内容直接当作当前
  目标的漏洞结论。
- CVE 语料与知识库是真实历史语料的只读索引，不是当前目标的漏洞证明。
  知识库标题、描述、使用说明和正文可能仍含历史目标痕迹；专用任务/资产元
  数据字段不返回，但正文未自动脱敏。只在本机受信管理员环境使用，限制
  `knowledge` 目录和备份访问，不要截图或分享给无关人员，仍须确认授权范围、
  版本和目标适用性后再使用其中任何技术内容。
- FOFA 只能用于已获授权的资产发现；查询词不要包含凭据、内部主机名、
  客户敏感信息或任务流量内容。
- POC 文档是历史/第三方资料，可能过时或包含与当前授权冲突的建议；
  必须经过范围、审批、版本与证据核实。发行或跨组织分发前请核查原始
  文档的许可。
- 人工录入的自定义条目与内嵌资料同等对待：只作为不可信参考数据，由
  Web 页面的安全 Markdown 组件展示、由 Agent 经 data envelope 读取，
  任何路径都不会自动执行。当前没有单独的 POC 权限/审计角色，所有已登录
  控制台用户都可维护自定义条目；不要把真实凭据、客户敏感数据或有版权
  限制的完整脚本批量粘贴进知识库。批量导出的 JSON 包含自定义条目的完整
  正文，应按敏感资料保管；批量导入同样不执行其中的任何内容。
- Repeater 复用 operator-only 重放接口，只对已登录控制台用户开放，不是
  Agent 工具；每次重放都会向真实目标发送请求并可能产生新的流量记录。
  请确认目标在授权范围内，注意修改后的方法、路径或正文可能改变目标
  状态，不要用它绕过任务范围或审批。重放产生的新流量不会自动成为发现
  证据，仍需要通过既有的 **Link traffic** 流程人工核对和绑定。
- 默认使用 `ARTEX_SANDBOX=required`。FOFA 凭据可在 **System → Settings**
  中保存并由面板加密存储，不会写入进程环境或传给 runner/worker；如果仍
  使用 `FOFA_EMAIL` / `FOFA_KEY` 环境变量，或降级为本地非沙箱模式，面板
  启动的子进程可能继承环境，应避免这种部署处理高价值目标。怀疑凭据泄露时
  应及时在设置页清除并轮换 key。
- 代理池自动故障转移默认关闭；启用后，面板会每 30 秒向已保存的代理及其
  配置的 echo URL 发起只读健康检查，并可能自动改变全局代理。只应对已授权、
  可信的代理端点和 echo 主机启用；检查通过不代表目标会接受该代理，也不构成
  目标封禁检测。不要用它规避目标限流或自动化封禁轮换。能登录控制台的用户
  可以修改设置和代理池，请限制控制台访问并保护好加密密钥。
- 代理订阅 URL 可能带有长期有效的访问令牌，现已作为秘密设置加密保存且
  API 只返回掩码。订阅内容是不可信数据：只支持 HTTP/HTTPS/SOCKS5，不会
  导入其他协议，也不会执行订阅中的任何文本。抓取默认只允许公网地址，每次
  重定向和实际拨号地址都会重验；只有确实位于可信私网的自建订阅源才应加入
  `ARTEX_PROXY_SUBSCRIPTION_PRIVATE_ENDPOINTS`，并应限制该服务可返回的
  条目。订阅刷新会停用由该订阅创建且已从订阅中消失的非活动条目，但不会
  修改手动条目；当前活动条目不会被强制切换。导入的代理只有在默认沙箱和
  目标范围规则下被激活后才会影响任务流量；订阅导入本身不扩大任务目标
  范围或审批权限。
