# Opaque Response Representation & Bifrost Model Capabilities

> Contracts that keep large opaque payloads (images, embeddings, rerank) cheap to
> forward and teach Bifrost about models its name heuristics miss.

## 1. Opaque response representations stay zero-materialization

`prepareSuccessRepresentation` marks `openai-images`, embeddings and rerank as
opaque (`opaqueRepresentation`). For these protocols the upstream body can carry
tens of MB of `b64_json` / embedding vectors, so:

- **Never decode the whole body into a value tree** to check credentials.
  `imagesCredentialLiteralsRemain` validates with `json.Valid`, then walks bytes
  with `internal/platform/jsonscan` (`SkipSpace` / `StringEnd` / `ValueEnd`),
  skipping `b64_json` string values by raw span and decoding only the other
  strings. Invalid JSON or trailing data falls back to the raw substring scan
  (fail-closed). The same function serves the streaming image SSE event path in
  `execution_forward.go`.
- **Do not clone opaque bodies at the response boundary.** `embeddings` and
  `OpenAIImages` share the upstream attempt buffer through to the downstream
  write; only other protocols/clone paths keep `bytes.Clone(downstreamPlain)`.
- **Skip model rewrite when unnecessary.** `responseModelRewriteRequired` scans
  only the top-level `model` (struct envelope + `json.RawMessage`) and returns
  `required=false` when the field is absent, `null`, or already equals the
  client model. Both embeddings and OpenAI Images call it before invoking
  `RewriteResponseModel`.
- **Splice, don't decode, for OpenAI Images model rewrite.**
  `rewriteOptionalJSONFieldSplice` (used by `OpenAIImages.RewriteResponseModel`)
  scans unique top-level members, replaces the `model` value with
  `json.Marshal(model)` and re-emits the top-level members **sorted by key** —
  the old map+Marshal encoding sorted top-level keys, and streaming split-event
  tests pin that exact output (`TestCodexImagesGatewayPreservesSplitCompletedEvent`).
  Values are copied as raw spans (no sub-decode). Absent field, duplicate field,
  non-object root or invalid JSON → falls back to `rewriteOptionalJSONField`
  (clone/error semantics unchanged;
  `TestModelRewritersRequireRequestModelAndCloneAbsentResponse`).

Guards: `internal/platform/jsonscan/jsonscan_test.go`,
`internal/gateway/images_response_representation_test.go`
(`TestImagesCredentialScanSkipsOnlyB64JSONStrings`),
`internal/dialect/openai_images_test.go`
(`TestOpenAIImagesResponseRewriteSplicesTopLevelModelOnly`).

## 2. Versionless Gemini models need a Bifrost capability record

Bifrost's name-based capability fallbacks parse `gemini-<digits>`; Vertex model
IDs such as `gemini-helium` (and future name-versioned Gemini 4 models) miss
them, so `defaultSupportsReasoning` / `isGemini4Plus` / the thinking-level table
silently drop `reasoning_effort` and clamp levels.

- Install records through the public `schemas.SetCapabilityResolver` hook in
  `internal/execution/bifrost/model_capabilities.go` (package `init`). gpt-load
  installs no other resolver; return `nil` for every pair without a record so
  existing fallbacks remain unchanged.
- Scope records by provider (`schemas.Vertex`, optionally `schemas.Gemini`) and
  lowercase model name. For `gemini-helium`: `SupportsReasoning=true`,
  `ReasoningEffortLevels=[minimal,low,medium,high]`, `SupportsReasoningBudget=false`
  (Vertex rejects `thinkingBudget` with 400; effort must land on `thinkingLevel`).
- Verify through the real conversion entry, not just `ResolveModelCaps`:
  `gemini.ToGeminiChatCompletionRequest(ctx, prepared.request)` must emit
  `generationConfig.thinkingConfig.thinkingLevel=minimal` and no `thinkingBudget`
  (`TestVertexConvertedChatKeepsGeminiHeliumReasoningEffort`).
- Converted Vertex routes also enable `BifrostContextKeyPassthroughExtraParams`
  so group `parameter_overrides` can pass `generationConfig` as a fallback for
  models still missing a record (`TestSDKContextEnablesExtraParamPassthroughForConvertedVertex`).
