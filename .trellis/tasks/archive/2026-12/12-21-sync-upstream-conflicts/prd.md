# 同步上游 main 并解决合并冲突

## Goal

完成进行中的 `git merge upstream/main`（合入 7 个上游提交），解决 6 个现代前端冲突文件，验证后完成合并提交、推送 `origin/main` 并关闭 fork issue #12（「上游同步冲突：需要人工处理」）。

## 背景与现状

- `upstream/main` 新增 7 个提交：Go 1.27.5 / BusyBox 升级、HTTP 请求体上限可配置、Gemini/Vertex/Antigravity 中途 system 消息、group model aliases 与原始模型 ID（#1049）、CPA 8.1.31 + Bifrost 1.21.0、web 依赖升级、Responses compact/input token 权限校验。
- 冲突文件 6 个（均由上游 #1049 改动 fork 已定制的 group 前端文件引起）：
  `GroupCreatePanel.vue`、`GroupModelPicker.vue`、`GroupModelSyncDialog.vue`、`GroupModelsPanel.vue`、`group-create-rules.ts`、`i18n/locales/group-create.ts`。
- fork 与上游的模型契约已分叉：fork 是 `ModelDraft { id, aliases: string[] }`（后端 `GroupModel{ID, Aliases []string}`，对外名 `[id, ...aliases]`），上游 #1049 是单别名 `{ id, alias, alias_enabled }` + `includeOriginal` 显式开关。
- 冲突解决原则：保留 fork 多别名契约与 Claude 适配开关 UI；吸收上游 #1049 中与契约无关的改进（`groupModels`、`modelRoutes`、`sortModelsForDisplay`、`ModelSelectionDialog` 的 `:current` routes、同步对话框 additions/removals 逻辑、移除 `getGroupModelNames` 等）。

## Requirements

- R1：6 个冲突文件全部解决，冲突标记清零，无未合并路径。
- R2：上游合并三项检查通过：无单数 `ModelConfig.Alias` 构造、`route_golden_test.go` 的 digest 通过、`.github/workflows/release.yml` 不存在。
- R3：Go 编译与测试通过；前端 `type-check`、`eslint` 通过。
- R4：完成合并提交，推送 `origin/main`，关闭 issue #12。

## Acceptance Criteria

- [ ] AC1：`git diff --name-only --diff-filter=U` 为空。
- [ ] AC2：三项合并检查通过。
- [ ] AC3：`go build ./...`、受影响 Go 测试、`vue-tsc --noEmit`、`eslint` 通过。
- [ ] AC4：合并提交已推送 `origin/main`，issue #12 已关闭。

## Constraints

- 不 `git commit --amend`。
- 不引入上游单别名契约或 `includeOriginal` 字段（fork 后端不支持）。

## Out of Scope

- 上游 #1049 的 UI 重做（tag 内联编辑、includeOriginal 开关）。
- 三个 issue 修复子任务的内容。
