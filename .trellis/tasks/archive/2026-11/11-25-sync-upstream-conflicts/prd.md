# 同步上游 10 个提交并解决合并冲突

## Goal

把上游 `tbphp/gpt-load` 的 10 个新提交合并进 fork 的 `main`，解决持续失败 10 次的自动同步（issue #9），恢复 `Sync Upstream` 定时任务。

## 背景与现状

- `sync-upstream.yml` 每 6 小时自动合并上游，冲突时在 issue #9 追加评论并失败。已连续失败 10 次（2026-11-19 起）。
- 冲突文件（issue 记录）：`.github/workflows/release.yml`、`internal/channel/route_golden_test.go`、`internal/gateway/dialects_integration_test.go`、`internal/state/snapshot.go`。
- 上游本次带来：Gemini 原生 Decisions 协议（#985）、auto model 与 guardrails 使用 Gemini Decisions（#987）、透传压缩响应解码（#988）、header 兜底规则（#979）、依赖与 CI 升级、Go 1.27.4 构建。
- fork 侧语义必须保留：模型别名（含通配符与 `[1m]` 上下文后缀）在对外名称集合、决策模型占位、guardrails 可用性判断中都要按「全部名称」而非「首选名称」处理。

## Requirements

### R1 解决合并冲突

- `release.yml`：维持删除。该文件属上游发布链路（Docker Hub / Windows 安装包），fork 用 `private-image.yml` 发布私有镜像。
- `snapshot.go`：采用上游的 `supportsDecisions`（涵盖 Jev 与 Gemini 原生决策两种协议），同时保留 fork 的 `ExternalModelNames` 复数登记与 `slices.Contains` 匹配。
- `dialects_integration_test.go`：双方新增的测试函数全部保留。
- `route_golden_test.go`：重算合并后的 golden digest（本地实测，不猜）。

### R2 验证

- 本地 Go 工具链（便携版，不入系统 PATH）跑通受影响包测试：`internal/channel`、`internal/state`、`internal/gateway`、`internal/control`、`internal/modelname`。
- `gofmt -l .` 为空、`go vet ./...` 通过。
- push 后 `Fork CI` 成功。

### R3 收尾

- 合并提交 push 到 `origin/main`。
- 关闭 issue #9（冲突已解决，定时同步恢复）。
- 按需发布私有镜像（本次合并包含 Go 源码变更，`sync-upstream` 会自动发布，也可手动触发）。

## Acceptance Criteria

- [ ] AC1：`git diff --name-only --diff-filter=U` 为空，工作区无冲突标记。
- [ ] AC2：`.github/workflows/release.yml` 在合并结果中不存在。
- [ ] AC3：`snapshot.go` 的决策模型登记包含全部对外名（别名占位），guardrails 可用性按全部对外名匹配。
- [ ] AC4：`internal/channel` 与 `internal/gateway` 测试全绿，golden digest 为实测值。
- [ ] AC5：`go vet ./...` 通过，`gofmt -l .` 无输出。
- [ ] AC6：push 后 Fork CI 成功，issue #9 关闭。

## Constraints

- 不 `git commit --amend`；合并提交沿用仓库的 merge 提交流程。
- fork 已有语义（别名、上下文后缀、通配符）不得因合并回退。
- 便携 Go 工具链放在仓库外（`D:\code_ai\.tools`），不修改系统 PATH。

## Out of Scope

- 上游新增功能的适配或 UI 改动。
- `sync-upstream.yml` 本身的逻辑调整。
