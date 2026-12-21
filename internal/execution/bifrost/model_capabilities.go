package bifrost

import (
	"strings"

	"github.com/maximhq/bifrost/core/schemas"
)

// gemini-helium 是 Vertex 上不带数字主版本号的 Gemini 4 系模型名。Bifrost 的
// 名称能力回退按 "gemini-<数字>" 判断思考能力，会把它的 reasoning_effort 静默
// 丢弃；这里通过官方能力解析入口为它声明与实测一致的能力：接受
// minimal/low/medium/high 思考等级，不接受 thinkingBudget。
var geminiCapabilityRecords = map[string]*schemas.ModelCapabilities{
	"gemini-helium": {
		SupportsReasoning:       schemas.Ptr(true),
		ReasoningEffortLevels:   []string{schemas.ReasoningEffortMinimal, schemas.ReasoningEffortLow, schemas.ReasoningEffortMedium, schemas.ReasoningEffortHigh},
		SupportsReasoningBudget: schemas.Ptr(false),
	},
}

func init() {
	schemas.SetCapabilityResolver(func(provider schemas.ModelProvider, model string) *schemas.ModelCapabilities {
		if provider != schemas.Vertex && provider != schemas.Gemini {
			return nil
		}
		return geminiCapabilityRecords[strings.ToLower(model)]
	})
}
