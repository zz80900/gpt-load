package dialect

import (
	"net/http"

	"gpt-load/internal/execution"
	"gpt-load/internal/pricing"
	"gpt-load/internal/protocol"
	"gpt-load/internal/reasoning"
	"gpt-load/internal/usage"
)

type ParsedRequest struct {
	Method   string
	Path     string
	RawQuery string
	Header   http.Header
	Body     []byte
	// AffinityPrefixBytes 限制 affinity 前缀每类消息的截断字节数；0 表示使用默认 4KB。
	AffinityPrefixBytes int
}

type RequestMetadata struct {
	Model                    *string
	Stream                   bool
	AffinityPrefix           []byte
	PromptCacheKey           string `json:"-"`
	Operation                execution.Operation
	RouteRequirement         execution.RouteRequirement
	ResponsesStorePreference execution.ResponsesStorePreference
	PreviousResponseID       string
	ResponseResourceID       string
	ObserveUsage             bool
	PricingMode              pricing.Mode
	UsageDiagnostics         usage.Diagnostics
	Reasoning                reasoning.Config
	// AnthropicBetas 是客户端声明的 beta 能力，仅 Anthropic 协议填充；其余协议留空。
	AnthropicBetas []string
	// AdvisorModels 是请求里 advisor 工具声明的模型，上游会按这些模型执行并计费。
	AdvisorModels []string
}

type Dialect interface {
	Protocol() protocol.Protocol
	InspectRequest(req *ParsedRequest) (RequestMetadata, error)
}

type ModelRewriter interface {
	RewriteRequestModel(req *ParsedRequest, upstreamModel string) (*ParsedRequest, error)
	RewriteResponseModel(body []byte, externalModel string) ([]byte, error)
}

// ResponseModelInspector optionally exposes provider-declared model identities
// from one non-streaming response object or SSE data payload. Inspection is
// observational: malformed or absent fields return no models and never change
// proxy behavior.
type ResponseModelInspector interface {
	InspectResponseModels(payload []byte) []string
}
