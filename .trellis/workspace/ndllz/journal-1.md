# Journal - ndllz (Part 1)

> AI development session journal
> Started: 2026-09-11

---



## Session 1: 分组模型支持多个别名

**Date**: 2026-09-14
**Task**: 分组模型支持多个别名
**Branch**: `main`

### Summary

把模型别名从「单值替换」改为「多值追加」：一个上游模型可配多个别名（上限 10），原模型 ID 始终可路由。后端改 state.ModelConfig 的 Alias 为 Aliases、新增导出的 ExternalModelNames 作为名称顺序不变量唯一来源、路由索引按「名称→上游」注册表注册并合并存量同 ID 多条目、唯一性校验改为名称所有权判定、存储与请求双向兼容旧单别名字段（存储侧不能用 alias_enabled 判定，否则存量别名全丢）。前端新增 TagInput 标签输入组件替换原单输入框+开关，projector 加同规则不变量，import-recovery 升版到 9。验证中确认 gateway/catalog/container/authkey 的 7 个测试失败在干净 HEAD 基线上同样存在，属预存 Windows 环境问题。

### Git Commits

| Hash | Message |
|------|---------|
| `e0d5ff9` | (see git log) |
| `c20b7eb` | (see git log) |
| `b3da5fe` | (see git log) |

### Status

[OK] **Completed**


## Session 2: 请求日志记录 Anthropic Beta 能力标记

**Date**: 2026-09-16
**Task**: 请求日志记录 Anthropic Beta 能力标记
**Branch**: `main`

### Summary

请求日志新增客户端声明的 Anthropic Beta 能力。dialect 从 Anthropic-Beta 请求头与请求体顶层 betas 数组取并集（trim、去重、排序、不归一大小写，任一来源解析失败只丢该来源、绝不报错），经 telemetry.RequestEvent 与 requestlog 投影（逗号分隔串、1024 字节 UTF-8 安全截断）落入 migration 0015 新增的 request_logs.anthropic_betas 列，control 响应暴露 anthropic_betas，前端日志详情展示完整 beta 串，列表与详情的客户端模型行对 context-1m-2025-08-07 显示 1M 徽标。两个关键决策：该字段是客户端自身声明、与 ClientModel 同级，不加入访问密钥作用域的内部字段脱敏；前端 itemFields 是严格白名单，后端加字段而前端未同步会让整个日志接口被判非法，故前后端放在同一提交、必须同版本部署。验证中确认 catalog/container/authkey/webui 的失败全部发生在本次未被触碰的文件上，根因是工作区 CRLF 行尾（release.yml 1702 行、Dockerfile 81 行、docker-compose.yml 30 行、go.mod 132 行、go.sum 342 行全部含 CR，go mod tidy -diff 报的整份 go.sum 差异同源），与本次改动无关；gateway 的两个失败为预存 Windows 平台问题；database_integration_test 的 0015 迁移链断言因缺 GPT_LOAD_DATABASE_TEST_DSN 无法本地验证。

### Git Commits

| Hash | Message |
|------|---------|
| `82bca076` | (see git log) |
| `d2b51c5f` | (see git log) |

### Status

[OK] **Completed**


## Session 3: 模型别名 1M 上下文后缀兼容

**Date**: 2026-09-16
**Task**: 模型别名 1M 上下文后缀兼容
**Branch**: `main`

### Summary

Claude Code 从 /v1/models 读到 xxxx[1M] 判定为 1M 上下文模型，发起请求时却剥离后缀发送 xxxx，而路由索引里此前只有配置中显式写过的名字，基名落到 ReasonNoRouteTarget 最终响应 503。方案是让带后缀名与基名互为等价的可路由名称：新增零内部依赖的 internal/modelname 包承担后缀归一（state 依赖 parameteroverride，反向不可，后缀工具放进 state 会立刻成环），state 内新增 RoutableModelNames（ExternalModelNames 逐项展开后缀基名、派生名紧跟来源项、跳过空基名并去重），而 ExternalModelNames 的形状被前端 groups.ts 硬断言锁死为 [id, ...aliases]，因此派生名只进路由集合不进该函数。关键决策是改索引注册点而非改查找回退：appendExecutionTargets 是唯一注册点，同时喂给 ExecutionCandidates 与 ExecutionRouteCatalog，所以 /v1/models 遍历索引 key 时天然返回两个名称、列表代码无需改动，且巡检路径无需重复回退；冲突检测三个位置刻意不同口径——写路径 normalizeGroupModels 与编译期 validateCompileInput 改为 RoutableModelNames，读路径 validateGroupCollectionModels 保持 ExternalModelNames，因为升级前已存在的别名撞名若在读路径也报错会把分组列表与选项接口打成 500、用户失去修复入口，代价是存在一个窄窗口（保存通过但快照编译失败），该状态可恢复因为 Publish 编译失败时不发布新快照、旧配置继续服务；白名单匹配（scheduler 巡检与 gateway 列表两处）与参数覆盖 matches 改按后缀归一比较，两侧各自保留白名单为空即不限制的外层判断，无后缀时 Base 是恒等函数故既有行为逐字不变。验证上 13 条验收标准中 12 条有自动化覆盖并通过，第 12 条（前端模型页渲染）拆分为两部分：分组模型页依赖 client_models 形状、本任务保持该形状不变故成立，上游模型详情抽屉则属下述既有缺陷。质检阶段用一次性探针在真实服务夹具下实测，定位到一处与本任务无关但被扩大到新形态的跨层缺陷：上游模型详情页的 price.reference_count 按配置条目计数（price_reconcile.go），而前端 models.ts 断言它等于按名称展开的 associations.length，实测边界为无别名 1:1 通过、普通别名 1:2 即失败、单个后缀别名 1:3 失败、上游 ID 自身以 [1M] 结尾且无别名从 1:1 变为 1:2——即该断言自 alias 字段存在的那天起就不成立，与后缀无关，本任务只改变失败时的名称数而非是否失败；同一探针验证 reference_group_count 等于 group_count 与 client_model_count 等于去重后的 client_model 数在四种形态下全部成立，冲突被限定在单一字段口径上。该缺陷本任务不修（修它要么改 reference_count 口径牵动价格对账，要么改前端断言属独立契约变更，均属价格引用计数语义域），已留档于 backend/model-name-contract.md 的 Known cross-layer defect 段与设计工件第 7.1 节待独立任务评审。验证环境方面，全量 go test 首次崩在 gcToolchain 链接阶段的 os/exec CreateProcess（Exception 0xc0000005），改 -p 2 降并行度后跑通；5 个失败包逐包归因，catalog/authkey/webui 三个不依赖本次改动的包分别源于 Windows 文件回滚语义、Windows 路径格式与 CI 文本断言，container 与 gateway 的失败点与改动零交集，日志显示 config_snapshot_publish revision=1 编译成功；gofmt -l 报出 930 个文件与 go mod tidy -diff 报出整份 go.sum 差异均为 CRLF 检出噪声，未触碰的文件同样被列，判定方法是对被列文件去 CR 后与 gofmt 输出逐字节比对全部一致。

### Git Commits

| Hash | Message |
|------|---------|
| `fc7faf5c` | (see git log) |
| `03c828b0` | (see git log) |

### Status

[OK] **Completed**


## Session 4: 统一价格引用计数口径并修正跨层契约

**Date**: 2026-09-16
**Task**: 统一价格引用计数口径并修正跨层契约
**Branch**: `main`

### Summary

修复上游模型详情抽屉在带别名配置下打不开的缺陷：reference_count 由配置条目数改为 (分组, 客户端可见名称) 关联数，与 associations.length 共用 priceAssociationKey 去重键，一致性由结构保证而非巧合，前端断言一条未删。三语 sharedImpact 与 zh-CN errors.referenced 文案跟随，model_price_test.go 与 model_prices_http_test.go 两处期望值 3 改为 5。八形态实测（含旧格式单别名字段、同分组多条同 ID 条目、跨分组）逐字相等。spec 的 Known cross-layer defect 改写为陈述性计数契约并修正 how many client-visible names 这一不准确措辞，guide 增 Mistake 5 与一条跨层检查项。

### Git Commits

| Hash | Message |
|------|---------|
| `7f41ae51` | (see git log) |
| `15fc1afe` | (see git log) |

### Status

[OK] **Completed**


## Session 5: 上游合并与 modern 前端多别名功能同步

**Date**: 2026-09-17
**Task**: 上游合并与 modern 前端多别名功能同步
**Branch**: `main`

### Summary

合并 upstream/main 四个新提交（双前端架构/分组用量索引/身份分组过滤器/登录吉祥物），迁移编号顺延保住已发布的 0015，control 层与 modern API 层适配多别名契约；随后以 Trellis 任务 09-17-modern-model-alias-parity 把多别名/通配符/Claude 适配开关完整同步到 modern 前端：别名纯逻辑单源到 web/src/shared/models/model-aliases.ts（classic 改 re-export），新增 AppTagInput 组件，GroupModelPicker 四列布局，三入口适配 {id, aliases} 形状，三语文案；spec 登记前端单源条款。type-check/lint/build 全绿，后端零改动。

### Git Commits

| Hash | Message |
|------|---------|
| `1000c41b` | (see git log) |
| `a5030fc0` | (see git log) |

### Status

[OK] **Completed**


## Session 6: 私有迁移号段与上游隔离

**Date**: 2026-09-20
**Task**: 私有迁移号段与上游隔离
**Branch**: `main`

### Summary

把 fork 自有迁移移出上游编号空间：上游迁移恢复原名原文照收，私有迁移改用 <上游当前编号>_zz_<名称> 锚定式命名；校验器由「编号==位置」改为「ID 严格字典序递增」；新增启动时幂等改写存量账本的兼容层（含 MySQL #building 恢复标记）。发布 v2.0.0-zz.10 并将 latest 挪至其上。

### Git Commits

| Hash | Message |
|------|---------|
| `8d84d30c` | (see git log) |

### Status

[OK] **Completed**


## Session 7: 分组排序：未启用置后，发布 zz.11

**Date**: 2026-09-20
**Task**: 分组排序：未启用置后，发布 zz.11
**Branch**: `main`

### Summary

modern 分组列表此前只在 priority 模式把未启用分组置后，默认的 recent 与 name 视图下仍混在中间。在排序比较器最前加一层暂停分区（复用既有 isPaused，口径为禁用或权重 0），三种模式统一置后，原有三条比较规则未动故 priority 无行为变化。发布 v2.0.0-zz.11 并挪动 latest。前端无测试设施，行为正确性靠逐分支真值表验证。检查中另发现 usage/access-keys 的分组下拉仍未置后，属产品一致性缺口，未擅自扩大范围。

### Git Commits

| Hash | Message |
|------|---------|
| `5a194b16` | (see git log) |

### Status

[OK] **Completed**


## Session 8: 网关强制 fast mode 与 defer_loading 一致性修复

**Date**: 2026-10-10
**Task**: 网关强制 fast mode 与 defer_loading 一致性修复
**Branch**: `main`

### Summary

探查 anthropic→openai-responses 转换链路的字段语义:探针实测确认 anthropic 的 service_tier 只有 auto/standard_only 语义、speed 才是 fast mode 载体,且二者经转换层默认都到不了上游;实现 applyConvertedFastMode(speed:fast→service_tier:priority,RouteConverted 门禁保护 DeepSeek native Anthropic 路由);修复上游 400 Invalid Value 'tools.defer_loading'. Deferred tools require tools.tool_search:转换路由在无 tool_search 声明时剥离孤儿 defer_loading(含 namespace 递归,CPA 路径不受影响);新增 .trellis/spec/backend/converted-route-fields.md 记录转换路由字段契约;两任务均经独立复核与变异核验,联调手工验收待执行。

### Git Commits

| Hash | Message |
|------|---------|
| `b84da7b1` | (see git log) |
| `e6c72b97` | (see git log) |
| `96a2bd9f` | (see git log) |

### Status

[OK] **Completed**


## Session 9: 同步上游 30 提交并发布 v2.0.0-zz.22

**Date**: 2026-10-15
**Task**: 同步上游 30 提交并发布 v2.0.0-zz.22
**Branch**: `main`

### Summary

合并 upstream/main（30 提交、681 文件）；9 处冲突按双方各自新增解决：runtime.go 的 groupModelSync 与上游 cpaModelCatalog 并存、迁移链 0029_zz 与 0030 按字典序相邻、requestlog 字段合并、删除上游带回来的 release.yml。7 处上游测试代码由单数 Alias 适配为 fork 的 Aliases。发现并修复自发失误：初次 merge commit 漏暂存后期适配（工作区校验通过掩盖了提交内容），补 7f8ebd86 后提交层面复核。发布 v2.0.0-zz.22：Actions 曾被禁（dispatch 与 push 均失效、仅 schedule 残留，API 侧信号全为假阳性），大哥网页启用后触发成功，run 38671421401 success，latest 与 tag digest 一致，fork-ci 全绿。关闭上游同步冲突 issue #5。

### Git Commits

| Hash | Message |
|------|---------|
| `da224aa7` | (see git log) |
| `7f8ebd86` | (see git log) |

### Status

[OK] **Completed**


## Session 10: New API Anthropic count_tokens 503 fix

**Date**: 2026-11-12
**Task**: New API Anthropic count_tokens 503 fix
**Branch**: `main`

### Summary

Diagnosed Claude Code's per-turn /v1/messages/count_tokens 503s as a missing (Anthropic, count_tokens) route in the New API channel; added the native route, a scheduler regression test, updated the route golden digest, and recorded the channel route coverage spec.

### Git Commits

| Hash | Message |
|------|---------|
| `1b423e94` | (see git log) |
| `dd44d9a9` | (see git log) |

### Status

[OK] **Completed**


## Session 11: Group create model save failure fix

**Date**: 2026-11-12
**Task**: Group create model save failure fix
**Branch**: `main`

### Summary

Modern group creation failed before dispatch whenever a model row existed: begin() called structuredClone on a payload containing Vue-reactive aliases arrays, which throws DataCloneError; the panel swallowed it as a generic create failure. Switched the shared boundary to a JSON round-trip clone, verified with a Node repro, type-check and eslint, and recorded the frontend spec.

### Git Commits

| Hash | Message |
|------|---------|
| `325ca357` | (see git log) |
| `2f61ee06` | (see git log) |

### Status

[OK] **Completed**


## Session 12: Auto-sync [1m] context suffix alias

**Date**: 2026-11-25
**Task**: Auto-sync [1m] context suffix alias
**Branch**: `main`

### Summary

Auto-synced models now also get claude-<id>[1m] alongside claude-<id> (backend merge + frontend sync dialog mirror); ids already claude-prefixed or carrying a context suffix are skipped. Released private image v2.0.0-zz.44 (digest sha256:d1d5acbc..., latest advanced); fork-ci green with gofmt/go vet.

### Git Commits

| Hash | Message |
|------|---------|
| `3a097990` | (see git log) |

### Status

[OK] **Completed**


## Session 13: Sync upstream 10 commits and resolve issue #9

**Date**: 2026-11-25
**Task**: Sync upstream 10 commits and resolve issue #9
**Branch**: `main`

### Summary

Merged upstream/main (10 commits) resolving long-standing conflicts: kept release.yml deleted, adopted upstream supportsDecisions while preserving fork alias-occupancy semantics, kept both sides' gateway tests, recomputed golden route digest, fixed two singular Alias usages. Verified channel/state/control/gateway/modelname tests and go vet locally with a portable Go 1.27.4 toolchain; Fork CI green; issue #9 closed.

### Git Commits

| Hash | Message |
|------|---------|
| `a960a1e0` | (see git log) |
| `9d71e0e3` | (see git log) |

### Status

[OK] **Completed**
