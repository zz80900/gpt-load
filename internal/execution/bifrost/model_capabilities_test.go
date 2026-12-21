package bifrost

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/maximhq/bifrost/core/providers/gemini"
	"github.com/maximhq/bifrost/core/schemas"

	"gpt-load/internal/channel"
	"gpt-load/internal/execution"
	"gpt-load/internal/protocol"
)

func assertMinimalThinkingConfig(t *testing.T, converted *gemini.GeminiGenerationRequest) {
	t.Helper()
	thinking := converted.GenerationConfig.ThinkingConfig
	if thinking == nil || thinking.ThinkingLevel == nil || *thinking.ThinkingLevel != schemas.ReasoningEffortMinimal {
		t.Fatalf("thinkingConfig = %#v, want thinkingLevel minimal", thinking)
	}
	if thinking.ThinkingBudget != nil {
		t.Fatalf("thinkingBudget = %v, want nil for gemini-helium", *thinking.ThinkingBudget)
	}
}

func TestVertexGeminiHeliumPreservesReasoningEffort(t *testing.T) {
	t.Parallel()

	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	defer ctx.Cancel()
	request := &schemas.BifrostChatRequest{
		Provider: schemas.Vertex,
		Model:    "gemini-helium",
		Input: []schemas.ChatMessage{{
			Role:    schemas.ChatMessageRoleUser,
			Content: &schemas.ChatMessageContent{ContentStr: schemas.Ptr("hi")},
		}},
		Params: &schemas.ChatParameters{
			Reasoning: &schemas.ChatReasoning{Effort: schemas.Ptr(schemas.ReasoningEffortMinimal)},
		},
	}
	converted, err := gemini.ToGeminiChatCompletionRequest(ctx, request)
	if err != nil {
		t.Fatalf("ToGeminiChatCompletionRequest() error = %v", err)
	}
	assertMinimalThinkingConfig(t, converted)
}

func TestVertexConvertedChatKeepsGeminiHeliumReasoningEffort(t *testing.T) {
	t.Parallel()

	runtime := newTestRuntime(t)
	spec := freezeTestAttempt(execution.AttemptSpec{
		RequestID: "vertex-helium-request", AttemptID: "vertex-helium-attempt", Sequence: 1,
		ChannelID:      string(channel.GoogleVertex),
		ClientProtocol: protocol.OpenAICompletions, Operation: execution.OperationChatCompletion,
		ClientModel: "public", UpstreamModel: "gemini-helium",
		Method: http.MethodPost, Path: "/v1/chat/completions",
		Header:       http.Header{"Content-Type": {"application/json"}},
		Body:         []byte(`{"model":"public","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"minimal","max_tokens":16}`),
		TargetConfig: json.RawMessage(`{"location":"global"}`),
		Credential: execution.NewCredentialSnapshot(9, 1, 1, []byte(
			`{"service_account_json":"{\"type\":\"service_account\",\"project_id\":\"test-project\",\"client_email\":\"test@example.com\",\"private_key\":\"synthetic\"}"}`)),
	})
	prepared, failure := runtime.prepare(spec, false)
	if failure != nil {
		t.Fatalf("prepare() failure = %+v", failure)
	}
	if prepared.request == nil {
		t.Fatal("prepared chat request is nil")
	}
	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	defer ctx.Cancel()
	converted, err := gemini.ToGeminiChatCompletionRequest(ctx, prepared.request)
	if err != nil {
		t.Fatalf("ToGeminiChatCompletionRequest() error = %v", err)
	}
	assertMinimalThinkingConfig(t, converted)
}

func TestGeminiCapabilityRecordsStayScoped(t *testing.T) {
	t.Parallel()

	if caps := schemas.ResolveModelCaps(schemas.Vertex, "gemini-helium"); !caps.SupportsReasoning(false) ||
		!caps.SupportsReasoningEffort(false) || caps.SupportsReasoningBudget(true) {
		t.Fatalf("gemini-helium caps = %+v", caps)
	}
	if got := schemas.ResolveModelCaps(schemas.Vertex, "gemini-helium").NormalizeReasoningEffort(schemas.ReasoningEffortMinimal, nil); got != schemas.ReasoningEffortMinimal {
		t.Fatalf("normalized minimal effort = %q", got)
	}
	if caps := schemas.ResolveModelCaps(schemas.OpenAI, "gemini-helium"); caps.Record() != nil {
		t.Fatal("capability record leaked to another provider")
	}
	if caps := schemas.ResolveModelCaps(schemas.Vertex, "gemini-4-neon"); caps.Record() != nil {
		t.Fatal("capability record intercepted a numeric-version model")
	}
}
