# 支持配置 affinity 前缀截断长度 #1060

## Goal

把 affinity 提示词前缀的截断长度从编译期常量 4KB 改为可配置的运行时全局设置 `affinity_prompt_prefix_bytes`（默认 4096），让在首条 user 消息前注入固定引导文本的客户端（如 Pi coding agent）可以把截断长度调大，从而按真实会话文本生成不同的 affinity key。

上游 issue：https://github.com/tbphp/gpt-load/issues/1060

## Requirements

- R1：新增运行时设置 key `affinity_prompt_prefix_bytes`，默认 4096，取值范围 1024–1,048,576 的整数；非法值拒绝；全局设置，不能按分组覆盖。
- R2：`inspectPromptAffinityPrefix` 接收可配置的每类消息截断字节数；0/未提供时回退默认 4KB；保持 UTF-8 边界安全。
- R3：HTTP 数据面（OpenAI/Responses/Anthropic/Gemini 对话请求）与 WebSocket（Responses `response.create`）的 affinity 前缀都使用该设置；转发各尝试时沿用首次解析出的值。
- R4：控制面 `GET /api/settings` 返回该字段，`PUT /api/settings` 可更新/恢复默认；classic 与 modern 设置页都能展示、校验并保存该字段。
- R5：默认值保持 4KB，现有行为与 affinity 缓存 key 不变。

## Acceptance Criteria

- [x] `go test ./internal/state ./internal/dialect ./internal/control` 通过（含新增/更新的默认值、校验、设置读写与自定义前缀测试）。
- [x] 新增 WebSocket 前缀测试 `TestInspectWebsocketRequestHonorsAffinityPrefixBytes` 通过。
- [x] `vue-tsc --noEmit`、`eslint --max-warnings=0`、prettier 通过。
- [x] 设置范围前后端一致：1024–1,048,576，单位字节；i18n 三语种文案齐全。

## Out of Scope

- 分组级 override（上游建议中列为备选；affinity_ttl / affinity_capacity 同样为全局设置）。
- 「忽略客户端引导消息 / 优先 prompt_cache_key」的独立方案。
