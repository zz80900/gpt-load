# 修复 #1058 gemini-helium reasoning_effort 丢弃

## Goal

修复 Google Vertex AI 渠道上游模型为 `gemini-helium`、客户端走 `openai-completions`（`route_mode: "converted"`）时 `reasoning_effort` 被 Bifrost 转换层静默丢弃的问题，并让分组 `parameter_overrides` 可在转换路由透传 `generationConfig`。

上游 issue：https://github.com/tbphp/gpt-load/issues/1058

## 背景

- Bifrost 1.21.0 的 Gemini 能力回退按 `gemini-<数字>` 判断：`isGemini3Plus` / `isGemini4Plus` / `defaultSupportsReasoning` 均不识别 `gemini-helium`，`ResolveModelCaps` 无 datasheet 记录时 `SupportsReasoning(false)` 返回 false，`convertParamsToGenerationConfig` 跳过 `ThinkingConfig` 构造。
- `geminiThinkingLevelSupport` 表也未收录 `gemini-helium`，`minimal` 会被保守降级为 `low`。
- 实测 Vertex 的 `gemini-helium` 支持 `minimal` / `low` / `medium` / `high` 思考等级，不接受 `thinkingBudget`（传 0 会 400）。
- fork 的 `google_vertex` converted 路由未开启 `BifrostContextKeyPassthroughExtraParams`，分组 parameter overrides 的 `generationConfig.thinkingConfig` 无法透传。

## Requirements

- R1：`gemini-helium`（Vertex / Gemini provider）经 Bifrost 能力解析时声明为支持思考与 effort 等级 `minimal/low/medium/high`，不支持 thinkingBudget；其他 provider/model 不受影响（解析器返回 nil，维持原回退逻辑）。
- R2：`openai-completions` 转换路径的 `reasoning_effort: "minimal"` 转换为 `generationConfig.thinkingConfig.thinkingLevel = "minimal"`，不产生 `thinkingBudget`。
- R3：Vertex converted 路由开启 `BifrostContextKeyPassthroughExtraParams`，允许分组 parameter overrides 透传 `generationConfig`；native 路由不受影响。

## Acceptance Criteria

- [x] `TestVertexGeminiHeliumPreservesReasoningEffort`：Bifrost Chat→Gemini 转换得到 `thinkingLevel=minimal` 且无 `thinkingBudget`。
- [x] `TestVertexConvertedChatKeepsGeminiHeliumReasoningEffort`：经 fork `prepare()`（openai-completions → converted Vertex）后转换结果保留 `minimal`。
- [x] `TestGeminiCapabilityRecordsStayScoped`：能力记录不泄漏到其他 provider，不拦截数字版本模型。
- [x] `TestSDKContextEnablesExtraParamPassthroughForConvertedVertex`：converted Vertex 开启透传，native 不开启。
- [x] `go test ./internal/execution/bifrost` 全量通过。

## Out of Scope

- 修改 Bifrost 依赖源码（使用其公开的 `schemas.SetCapabilityResolver` 入口）。
- 为其他未知版本的 Gemini 机型补充能力记录。
