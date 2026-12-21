# 修复上游 issues 并同步上游代码

## Goal

完成进行中的 `upstream/main` 合并（解决 6 个前端冲突），推送 `origin/main` 并关闭 fork 自动同步 issue #12；同时修复上游仓库 3 个 bug/建议类 issue：#1071、#1058、#1060。

## 子任务

- `12-21-sync-upstream-conflicts`：解决上游合并冲突、验证并推送，关闭 issue #12（先做，其它子任务基于合并后的基线）。
- `12-21-image-response-cpu`：修复 #1071 大图片 `b64_json` 响应 CPU 随响应体线性升高。
- `12-21-vertex-helium-reasoning-effort`：修复 #1058 Vertex `gemini-helium` 走 `openai-completions` 转换时 `reasoning_effort` 被丢弃。
- `12-21-affinity-prefix-bytes-config`：实现 #1060 affinity 提示词前缀截断长度可配置。

## 范围约束

- 上游 enhancement 类大 issue（Copilot 接入、插件系统、Gemini Live API、计费模式、模型价格来源、免费模型限额）不在本次范围。
- 保留 fork 的多别名模型契约与 Claude 适配开关等既有 fork 定制，不因合并回退。
- 本次修复仅提交到 fork 的 `origin/main`，不向上游仓库提交 PR。

## Acceptance Criteria

- [ ] AC1：合并完成且无冲突文件，`origin/main` 已推送，fork issue #12 已关闭。
- [ ] AC2：#1071、#1058、#1060 三个子任务各自验收通过并归档。
- [ ] AC3：`go test ./...` 与前端 type-check / lint 通过。

## 约束

- 遵循项目 Trellis 流程与 `.trellis/spec/backend/model-name-contract.md` 的上游合并三项检查。
- 不 `git commit --amend`。

## Out of Scope

- 向上游 tbphp/gpt-load 提交 PR 或 issue 评论。
- 上游其他 enhancement issue。
