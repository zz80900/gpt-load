# 修复 #1071 大图片响应 CPU 线性升高

## Goal

`/v1/images/generations`、`/v1/images/edits` 返回大体积 `b64_json` 响应时，网关响应处理不再对整包 JSON 做重复解码与拷贝，使 CPU 与临时内存开销回到与普通大响应转发同一量级。

上游 issue：https://github.com/tbphp/gpt-load/issues/1071

## 背景与根因（16MB 响应实测）

- `imagesCredentialLiteralsRemain` 用 `json.Decoder.Decode(&any)` 物化整棵 JSON 值树（含 b64 字符串），单次约 84MB 分配；流式图片事件同样走它。
- 模型别名路由下 `needsModelRewrite` 恒为真，即使响应顶层没有 `model` 字段也会调用 `RewriteResponseModel`：`decodeJSONObject` 把 `data` 数组复制为 `json.RawMessage`，无字段时再 `bytes.Clone`，随后又做一次凭据扫描（再 84MB），最后 `prepareSuccessRepresentation` 再 `bytes.Clone` 一次；合计约 285MB 分配 / 125ms。
- 无改写路径也有约 100MB 分配 / 48ms。

## Requirements

- R1：图片凭据检查改为零物化流式扫描：`json.Valid` 预校验后按字节遍历，`b64_json` 的字符串值按原始跨度跳过，其余字符串值解码后检查凭据字面量；无效 JSON 或尾随数据回退原文子串检查（保持 fail-closed 语义）。流式 SSE 事件路径同样受益。
- R2：模型名改写先做轻量检测（复用 embeddings 的 `responseModelRewriteRequired`），仅当响应顶层 `model` 非空且与目标不同才改写。
- R3：OpenAI Images 响应改写只字节级拼接替换顶层 `model` 值，不解码其余字段（`internal/platform/jsonscan` 提供零分配扫描辅助）；字段缺失时不再整包复制；重复字段/非对象/无效 JSON 回退原整对象解码路径。
- R4：图片 opaque 响应在写出前不再重复 `bytes.Clone`（与 embeddings 相同的同步消费边界）。
- R5：不改变既有安全与协议语义：凭据残留仍拒绝、改写结果等价、现有测试全部通过。

## Acceptance Criteria

- [x] `internal/platform/jsonscan` 单元测试通过。
- [x] 新增 `TestImagesCredentialScanSkipsOnlyB64JSONStrings`（b64 跳过、转义凭据、非字符串 b64 递归、无效 JSON 回退）通过。
- [x] 新增 `TestOpenAIImagesResponseRewriteSplicesTopLevelModelOnly`（大 b64 保留、无 model 原样、重复字段回退、非法 JSON 报错）通过。
- [x] `go test ./internal/gateway ./internal/dialect ./internal/platform/jsonscan` 通过（仅剩两个已知 Windows 误报：SSE fixture CRLF、慢读 TCP deadline）。
- [x] 16MB 响应基准：无改写 48.6ms/100.8MB → 25.7ms/0.1MB；别名路由 125ms/285MB → 44ms/0.1MB（无 model 字段）/ 90ms/16.9MB（含 model 字段）。

## Out of Scope

- 普通对话/Responses 响应的非图片大字段优化。
- 图片请求侧 multipart/JSON 处理优化。
