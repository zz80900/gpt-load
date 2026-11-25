# 自动同步模型追加上下文后缀别名

## Goal

自动同步新增模型时，除了现有的 `claude-<模型ID>` 别名，再追加一个 `claude-<模型ID>[1m]` 别名，让 Claude Code 从模型列表里识别到 `[1m]` 后缀并启用大上下文窗口。

示例：上游模型 ID `ABC` → 别名 `claude-ABC`、`claude-ABC[1m]`。

## 背景与现状

- 现有实现：`internal/control/group_model_auto_sync.go` 的 `claudePrefixedName` 为新同步模型生成单个 `claude-<id>` 别名；前端 `web/src/shared/models/model-aliases.ts` 的 `claudePrefixedAlias` 是同一规则的前端镜像，服务于「同步模型」对话框。
- `[1m]` 是 `modelname.ContextSuffixes` 里的上下文后缀：路由层会把它剥成基名，因此 `claude-ABC[1m]` 与 `claude-ABC` 指向同一上游，不产生新路由；价值在于 `client_models` / `/v1/models` 里出现带后缀名，Claude Code 据此启用大上下文。
- 现有跳过规则（空 ID、已带 `claude-` 前缀、ID 自带上下文后缀）保持不变。

## Requirements

### R1 后端自动同步生成两个别名

- `mergeAutoSyncModels` 为新追加的行生成 `claude-<id>` 与 `claude-<id>[1m]` 两个别名，顺序固定（基名在前）。
- `[1m]` 别名的长度上限（`maxModelNameBytes` = 255）独立校验：基名合法但加后缀超限时，只保留基名。
- 冲突判定沿用现有逻辑：任一别名已被组内其它上游认领时，该别名不加入；基名被占用时两个别名都不可用（后缀会派生基名，占用基名即占用两者）。

### R2 前端同步对话框保持一致

- `web/src/shared/models/model-aliases.ts` 的 `claudePrefixedAlias` 同步改为返回两个别名，`withClaudePrefixedAliases` 逐个别名检查认领集合后写入。

### R3 不追溯

- 本次只影响同步时新增的模型。已存在于分组内的模型（含此前自动同步写入的）不被追加 `[1m]` 别名。

## Acceptance Criteria

- [ ] AC1：自动同步新增上游模型 `ABC` 后，该行别名为 `["claude-ABC", "claude-ABC[1m]"]`。
- [ ] AC2：`client_models` 返回 `["ABC", "claude-ABC", "claude-ABC[1m]"]`（基名去重后按来源项顺序）。
- [ ] AC3：模型 ID 带 `[1m]` / `[1M]` 后缀时不生成任何别名（沿用现有规则）。
- [ ] AC3b：模型 ID 本身已是 `claude-<id>[1m]` 形式时不生成任何别名（`claude-` 前缀跳过规则已覆盖，需测试锁定）。
- [ ] AC4：`claude-<id>` 已满 255 字节时只加基名别名，不加 `[1m]` 变体。
- [ ] AC5：前端「同步模型」对话框确认的新增行同样带两个别名。
- [ ] AC6：`go test ./internal/control/...` 与前端 `vue-tsc`/lint 通过。

## Constraints

- 不新增依赖；不改数据库 schema；不改 API 契约。
- 后端与前端同一规则必须同步修改，不留下口径漂移。

## Out of Scope

- 回填已同步模型、批量重写存量别名。
- 别名顺序、数量上限（`maxAliasesPerModel`）等既有规则的调整。
- 自动同步周期、UI 展示变更。
