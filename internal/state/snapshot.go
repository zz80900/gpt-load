// Package state owns immutable runtime configuration snapshots.
package state

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gpt-load/internal/accessquota"
	"gpt-load/internal/automodel"
	"gpt-load/internal/catalog"
	"gpt-load/internal/channel"
	"gpt-load/internal/connection"
	"gpt-load/internal/execution"
	"gpt-load/internal/health"
	"gpt-load/internal/jev"
	"gpt-load/internal/modelname"
	"gpt-load/internal/outboundproxy"
	"gpt-load/internal/parameteroverride"
	"gpt-load/internal/platform/config"
	"gpt-load/internal/pricing"
	"gpt-load/internal/protocol"
	"gpt-load/internal/requestaudit"
	"gpt-load/internal/requestredact"
)

const maxSafeAccessKeyEpochMS = int64(9_007_199_254_740_991)

type CompileInput struct {
	RequestRedaction     []requestredact.Rule
	Jev                  *jev.Config
	RequestAudit         *requestaudit.Config
	AutoModel            *automodel.Config
	SystemSettings       config.Settings
	ChannelRegistry      *channel.Registry
	Groups               []GroupConfig
	Credentials          []CredentialConfig
	AccessKeys           []AccessKeyConfig
	ClientModelOverrides map[string]catalog.ClientModelOverrides
	GlobalProxy          *outboundproxy.Config
	EnvironmentProxy     *outboundproxy.Config
}

type GroupConfig struct {
	Priority           int32
	PriceMultiplier    *pricing.PriceMultiplier
	ID                 uint
	Name               string
	ChannelID          channel.ID
	ConnectionType     string
	Params             json.RawMessage
	ValidationProtocol protocol.Protocol
	ValidationModel    string
	Models             []ModelConfig
	Settings           config.Settings
	WeightManual       *int
	Enabled            bool
	Proxy              *outboundproxy.Config
}

// CredentialConfig contains only non-secret credential metadata required to
// validate a runtime configuration publication.
type CredentialConfig struct {
	ID                 uint
	GroupID            uint
	Status             CredentialStatus
	WeightManual       *int
	Version            uint64
	IdentityGeneration uint64
	Fingerprint        string
}

type ModelConfig struct {
	ID      string
	Aliases []string
}

// ExternalModelNames 返回模型对客户端可见的全部名称：上游 ID 在首位，其后是
// 各别名，顺序与配置一致。空白项、与 ID 相同的项以及重复项都会被丢弃，保证同一
// 模型不会把同一个名字注册两次。
//
// 返回顺序稳定（ID 恒在首位）是 client_models 可被前端断言、以及路由索引去重的
// 前提，改动时必须保持。
func ExternalModelNames(model ModelConfig) []string {
	id := strings.TrimSpace(model.ID)
	names := make([]string, 0, 1+len(model.Aliases))
	if id != "" {
		names = append(names, id)
	}
	for _, alias := range model.Aliases {
		trimmed := strings.TrimSpace(alias)
		if trimmed == "" || trimmed == id || slices.Contains(names, trimmed) {
			continue
		}
		names = append(names, trimmed)
	}
	return names
}

// ExternalName 是客户端可见、访问密钥模型过滤使用的模型名。
func (model ModelConfig) ExternalName() string {
	return externalModelName(model)
}

// externalModelName 返回模型的首选对外名：即 ExternalModelNames 的首项（上游 ID）。
// fork 的模型可持多个别名，需要匹配「任一对外名」的调用点应改用
// slices.Contains(ExternalModelNames(model), name)，而不是与单个名字比较。
func externalModelName(model ModelConfig) string {
	names := ExternalModelNames(model)
	if len(names) == 0 {
		return strings.TrimSpace(model.ID)
	}
	return names[0]
}

// RoutableModelNames 返回模型在路由索引里认领的全部名称：ExternalModelNames 的
// 每一项，其后紧跟该项剥掉上下文后缀的基名。
//
// 与 ExternalModelNames 的分工：后者是「配置里写过、对客户端可见」的名称集合，
// 其形状被前端 client_models 断言锁死，不能含派生名；本函数额外展开后缀基名，
// 供路由索引、模型页、写路径与编译期冲突检测使用——这些消费点要的是「哪些名称
// 可路由」，而不是「配置里写过哪些名称」。客户端（Claude Code 一类）用带后缀名
// 判断大上下文、用基名发起请求，因此带后缀别名必须同时以基名路由。
//
// 派生名紧跟来源项（[id, id基名, 别名1, 别名1基名, ...]），使模型页成对展示；
// 无后缀的项不产生派生名，因此无后缀配置下本函数与 ExternalModelNames 逐项相等。
// 重复项只保留首次出现：id=xxxx 且别名=xxxx[1M] 时，派生基名与 id 同名，只注册一次。
//
// 含 '*' 的通配符别名以字面量出现在返回值里，也照常参与后缀派生（claude-*[1m] 会额外
// 贡献 claude-*）。但本函数的返回值**不再等价于「精确查找能命中的键集合」**：模式的
// 匹配集合是无穷的，无法枚举成索引键，它由 ModelPatternIndex 单独承接。调用方若需要
// 「客户端能枚举出的具体名称」，必须用 ConcreteRoutableModelNames；写路径与编译期的
// 冲突检测则需要本函数的完整集合，因为同名模式跨上游 ID 同样构成冲突。
func RoutableModelNames(model ModelConfig) []string {
	names := ExternalModelNames(model)
	routable := make([]string, 0, 2*len(names))
	claimed := make(map[string]struct{}, 2*len(names))
	for _, name := range names {
		if _, duplicate := claimed[name]; !duplicate {
			claimed[name] = struct{}{}
			routable = append(routable, name)
		}
		base := modelname.Base(name)
		if base == name {
			continue
		}
		if _, duplicate := claimed[base]; duplicate {
			continue
		}
		claimed[base] = struct{}{}
		routable = append(routable, base)
	}
	return routable
}

// ConcreteModelNames 返回可被枚举展示的具体模型名：ExternalModelNames 去掉通配符模式。
//
// 供「客户端可用名称」的展示面使用（分组选项候选集、首页名称聚合与客户端配置生成器）。
// 不要把本函数的返回值用回 client_models：那个契约的形状是 [id, ...aliases]，前端对
// 它逐项硬断言，模式必须以字面量出现在其中。
func ConcreteModelNames(model ModelConfig) []string {
	return withoutPatterns(ExternalModelNames(model))
}

// ConcreteRoutableModelNames 返回可枚举的具体可路由名：RoutableModelNames 去掉通配符模式。
//
// 模型页的名称列表、上游关联明细与价格引用计数都用它，三处必须同口径——它们共同定义
// reference_count / associations.length / client_model_count，前端对这几个数字做单点
// 交叉断言，任一处漏改都会让整个模型页渲染失败。
func ConcreteRoutableModelNames(model ModelConfig) []string {
	return withoutPatterns(RoutableModelNames(model))
}

// withoutPatterns 过滤含 '*' 的通配符模式。判定只经由 modelname.IsPattern，保证
// 「什么算模式」在全项目只有一个定义。
func withoutPatterns(names []string) []string {
	concrete := make([]string, 0, len(names))
	for _, name := range names {
		if modelname.IsPattern(name) {
			continue
		}
		concrete = append(concrete, name)
	}
	return concrete
}

// modelNameConflictError 生成跨条目重名错误。冲突名可能根本没在用户的配置文本里
// 出现过——它是别名剥掉 [1M]/[1m] 后缀派生出来的等价名。只报名字，用户按名字在
// 配置里找不到重复项，无法定位冲突，因此派生重名要连来源与占用者一起说明。
func modelNameConflictError(models []ModelConfig, groupID uint, name, id, ownerID string, external []string) error {
	if !slices.Contains(external, name) {
		return fmt.Errorf(
			"group %d has duplicate routed model %q: model %q derives it from %q by stripping the context suffix, but model %q already claims it",
			groupID, name, id, derivedNameSource(external, name), ownerID,
		)
	}
	if source := derivedNameSource(modelExternalNames(models, ownerID), name); source != "" {
		return fmt.Errorf(
			"group %d has duplicate external model %q: model %q already claims it by stripping the context suffix from %q",
			groupID, name, ownerID, source,
		)
	}
	return fmt.Errorf("group %d has duplicate external model %q", groupID, name)
}

// derivedNameSource 返回 names 中剥掉上下文后缀后等于 name 的那一项；空串表示 name
// 本身就是显式名称，而不是后缀派生出来的。
func derivedNameSource(names []string, name string) string {
	for _, candidate := range names {
		if candidate != name && modelname.Base(candidate) == name {
			return candidate
		}
	}
	return ""
}

// modelExternalNames 汇总 models 里归属 ownerID 的全部条目的对外名称。claimed 只
// 记录认领者 ID，报错时要把名称还原到具体配置项上只能回查；该查找只发生在重名
// 报错路径，线性扫描足够。
func modelExternalNames(models []ModelConfig, ownerID string) []string {
	names := make([]string, 0, 2)
	for _, model := range models {
		if strings.TrimSpace(model.ID) == ownerID {
			names = append(names, ExternalModelNames(model)...)
		}
	}
	return names
}

// supportsDecisions 判断模型能否承接内部决策调用（Jev 或 Google 原生决策协议）。
func supportsDecisions(target channel.ResolvedTarget, modelID string) bool {
	for _, clientProtocol := range jev.Protocols() {
		if _, supported := target.ModeForModel(clientProtocol, execution.OperationDecisionsCreate, modelID); supported {
			return true
		}
	}
	return false
}

type AccessKeyConfig struct {
	ConcurrencyLimit  *int64
	KeyPrefix         string
	PriceMultiplier   *pricing.PriceMultiplier
	ID                uint
	Name              string
	KeyHash           string
	KeySuffix         string
	Status            AccessKeyStatus
	Filters           FilterSet
	ExpiresAtMS       *int64
	AllowedPeerCIDRs  []netip.Prefix
	RPMLimit          int64
	CostLimitRules    []accessquota.Rule
	RecordRequestBody bool
}

type AccessKeyStatus string

const (
	AccessKeyStatusActive   AccessKeyStatus = "active"
	AccessKeyStatusDisabled AccessKeyStatus = "disabled"
)

type FilterSet struct {
	Groups    map[uint]struct{}
	Protocols map[protocol.Protocol]struct{}
	Models    map[string]struct{}
}

type RouteTarget struct {
	GroupID         uint
	UpstreamModelID string
	Mode            channel.RouteMode
	ResolvedTarget  channel.ResolvedTarget
}

// NoModelRouteKey identifies operations whose upstream resource ID, rather
// than a model, determines the target after affinity resolution.
const NoModelRouteKey = ""

// ExecutionCandidateIndex indexes targets by client protocol, logical
// operation, and external model. Resource operations use NoModelRouteKey.
type ExecutionCandidateIndex map[protocol.Protocol]map[execution.Operation]map[string][]RouteTarget

// ModelPattern 是一条通配符模式及其认领的全部目标。Pattern 保留原样模式串，
// 供冲突报错与巡检展示使用。
type ModelPattern struct {
	Pattern string
	Targets []RouteTarget
}

// ModelPatternIndex 按客户端协议与逻辑操作索引通配符模式。每个切片在构建期按特异性
// 降序排定，因此查找是「首个命中即返回」，结果只由配置内容决定，与配置顺序、map
// 遍历顺序无关。
//
// 模式必须与 ExecutionCandidateIndex 分开存放：后者的键会被 /v1/models 直接枚举成
// 模型列表，把 claude-* 这样的模式放进去等于向客户端广播一个不存在且有歧义的模型名。
// 而模式的匹配集合是无穷的，也无法在构建期展开成具体键。
type ModelPatternIndex map[protocol.Protocol]map[execution.Operation][]ModelPattern

// modelPatternBuilder 是 Compile 期间的模式聚合器。同一个模式串在多个分组里出现时
// 必须合并成一条（与精确名称跨分组聚合的行为一致），因此先按模式串聚合，构建结束后
// 再由 finalizeModelPatternIndex 转成排好序的 ModelPatternIndex。
type modelPatternBuilder map[protocol.Protocol]map[execution.Operation]map[string]*ModelPattern

type TimeoutConfig struct {
	FirstByte  time.Duration
	Request    time.Duration
	StreamIdle time.Duration
}

type HeaderRules struct {
	Set     map[string]string
	Remove  []string
	Default map[string]string
}

// ConfiguredNames 标记显式设置或移除的字段，兜底不覆盖订阅渠道自带的请求头。
func (rules HeaderRules) ConfiguredNames() []string {
	if len(rules.Set)+len(rules.Remove) == 0 {
		return nil
	}
	names := make([]string, 0, len(rules.Set)+len(rules.Remove))
	for name := range rules.Set {
		names = append(names, name)
	}
	return append(names, rules.Remove...)
}

type GroupView struct {
	ErrorRules                health.ErrorRules
	Priority                  int32
	ConcurrencyLimit          int64
	PriceMultiplier           pricing.PriceMultiplier
	ID                        uint
	Name                      string
	ChannelID                 channel.ID
	ConnectionType            string
	Params                    json.RawMessage
	ResolvedTarget            channel.ResolvedTarget
	ValidationProtocol        protocol.Protocol
	ValidationModel           string
	ClientProtocols           []protocol.Protocol
	Models                    []ModelConfig
	Timeouts                  TimeoutConfig
	HeaderRules               HeaderRules
	BlacklistThreshold        int
	AffinityEnabled           bool
	CodexLiveMode             CodexLiveMode
	ResponsesWebsocketEnabled bool
	EmptyResponseRetry        bool
	WeightManual              *int
	Proxy                     outboundproxy.Effective
	ParameterOverrides        parameteroverride.Rules
}

type GroupCatalogView struct {
	Priority       int32
	ID             uint
	Name           string
	ChannelID      channel.ID
	ConnectionType string
	Enabled        bool
	WeightManual   *int
}

type AccessKeyView struct {
	ConcurrencyLimit  *int64
	KeyPrefix         string
	PriceMultiplier   pricing.PriceMultiplier
	ID                uint
	Name              string
	KeySuffix         string
	Status            AccessKeyStatus
	Filters           FilterSet
	ExpiresAtMS       *int64
	AllowedPeerCIDRs  []netip.Prefix
	RPMLimit          int64
	CostLimitRules    []accessquota.Rule
	RecordRequestBody bool
}

type ConfigSnapshot struct {
	RequestRedaction       *requestredact.Compiled
	Jev                    jev.Config
	RequestAudit           requestaudit.Config
	AutoModels             *automodel.Compiled
	Revision               uint64
	Settings               RuntimeSettings
	ExecutionCandidates    ExecutionCandidateIndex
	ExecutionRouteCatalog  ExecutionCandidateIndex
	ExecutionPatterns      ModelPatternIndex
	ExecutionRoutePatterns ModelPatternIndex
	Groups                 map[uint]GroupView
	AccessKeysByHash       map[string]AccessKeyView
	GroupCatalog           map[uint]GroupCatalogView
	AccessKeysByID         map[uint]AccessKeyView
	ClientModelOverrides   map[string]catalog.ClientModelOverrides
	GlobalProxy            outboundproxy.Effective
}

func Compile(input CompileInput) (*ConfigSnapshot, error) {
	if err := validateCompileInput(input); err != nil {
		return nil, err
	}
	runtimeSettings, err := ResolveRuntimeSettings(input.SystemSettings)
	if err != nil {
		return nil, err
	}
	redaction, err := requestredact.Compile(input.RequestRedaction)
	if err != nil {
		return nil, err
	}
	autoConfig := automodel.DefaultConfig()
	if input.AutoModel != nil {
		autoConfig = *input.AutoModel
	}
	shared := jev.DefaultConfig()
	if input.Jev != nil {
		shared = *input.Jev
	} else {
		shared.Model, shared.TimeoutSeconds = autoConfig.Model, autoConfig.TimeoutSeconds
	}
	sharedRaw, _ := json.Marshal(shared)
	shared, err = jev.Decode(sharedRaw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", jev.ErrInvalidConfig, err)
	}
	autoConfig.Model, autoConfig.TimeoutSeconds = shared.Model, shared.TimeoutSeconds
	audit := requestaudit.DefaultConfig()
	if input.RequestAudit != nil {
		audit = *input.RequestAudit
	}
	auditRaw, _ := json.Marshal(audit)
	audit, err = requestaudit.Decode(auditRaw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", requestaudit.ErrInvalidConfig, err)
	}
	ordinaryModels := map[string]struct{}{}
	decisionModels := map[string]struct{}{}
	for _, group := range input.Groups {
		for _, model := range group.Models {
			// 自动模型不能占用分组对外暴露的任何名字，别名也算占用，
			// 因此这里用复数版把 ID 与全部别名一并登记。
			for _, name := range ExternalModelNames(model) {
				ordinaryModels[name] = struct{}{}
			}
		}
		if !group.Enabled {
			continue
		}
		target, resolveErr := input.ChannelRegistry.Resolve(group.ChannelID, group.Params)
		if resolveErr != nil {
			continue
		}
		for _, model := range group.Models {
			if supportsDecisions(target, model.ID) {
				// 与 ordinaryModels 同理：决策能力登记的是全部对外可见名，
				// 别名也要占位，故用复数版而非单数 externalModelName。
				for _, name := range ExternalModelNames(model) {
					decisionModels[name] = struct{}{}
				}
			}
		}
	}
	if audit.Enabled && (shared.GroupID == 0 || shared.Model == "") {
		return nil, fmt.Errorf("%w: guardrails require an explicit Jev group and model", requestaudit.ErrInvalidConfig)
	}
	if (autoConfig.Enabled || audit.Enabled) && shared.GroupID != 0 {
		available := false
		for _, group := range input.Groups {
			if group.ID != shared.GroupID || !group.Enabled {
				continue
			}
			target, resolveErr := input.ChannelRegistry.Resolve(group.ChannelID, group.Params)
			if resolveErr != nil {
				continue
			}
			for _, model := range group.Models {
				if supportsDecisions(target, model.ID) && slices.Contains(ExternalModelNames(model), shared.Model) {
					available = true
				}
			}
		}
		if !available {
			return nil, fmt.Errorf("%w: configured Jev route unavailable", jev.ErrInvalidConfig)
		}
	}
	autoModels, err := automodel.Compile(autoConfig, ordinaryModels, decisionModels)
	if err != nil {
		return nil, fmt.Errorf("compile automatic models: %w", err)
	}
	globalProxy, err := outboundproxy.Resolve(nil, nil, input.GlobalProxy, input.EnvironmentProxy)
	if err != nil {
		return nil, fmt.Errorf("compile global proxy: %w", err)
	}

	snapshot := &ConfigSnapshot{
		RequestRedaction: redaction,
		Jev:              shared, RequestAudit: audit,
		AutoModels:            autoModels,
		Settings:              runtimeSettings,
		ExecutionCandidates:   make(ExecutionCandidateIndex),
		ExecutionRouteCatalog: make(ExecutionCandidateIndex),
		Groups:                make(map[uint]GroupView),
		AccessKeysByHash:      make(map[string]AccessKeyView),
		GroupCatalog:          make(map[uint]GroupCatalogView),
		AccessKeysByID:        make(map[uint]AccessKeyView),
		ClientModelOverrides:  cloneClientModelOverrides(input.ClientModelOverrides),
		GlobalProxy:           globalProxy,
	}

	patterns := make(modelPatternBuilder)
	routePatterns := make(modelPatternBuilder)

	for _, group := range input.Groups {
		catalogView := GroupCatalogView{
			Priority: group.Priority,
			ID:       group.ID, Name: group.Name, Enabled: group.Enabled,
			ChannelID:      group.ChannelID,
			ConnectionType: connection.Normalize(group.ConnectionType),
			WeightManual:   cloneWeight(group.WeightManual),
		}
		snapshot.GroupCatalog[group.ID] = catalogView
		if err := appendExecutionTargets(
			snapshot.ExecutionRouteCatalog, routePatterns, input.ChannelRegistry, group,
		); err != nil {
			return nil, err
		}
		resolved, err := ResolveGroupRuntimeSettings(runtimeSettings, group.Settings)
		if err != nil {
			return nil, fmt.Errorf("compile group %d settings: %w", group.ID, err)
		}
		groupProxy, err := outboundproxy.Resolve(nil, group.Proxy, input.GlobalProxy, input.EnvironmentProxy)
		if err != nil {
			return nil, fmt.Errorf("compile group %d proxy: %w", group.ID, err)
		}
		if !group.Enabled {
			continue
		}

		view := GroupView{
			ErrorRules:                resolved.ErrorRules,
			Priority:                  group.Priority,
			PriceMultiplier:           resolvePriceMultiplier(group.PriceMultiplier),
			ID:                        group.ID,
			Name:                      group.Name,
			ValidationProtocol:        group.ValidationProtocol,
			ValidationModel:           strings.TrimSpace(group.ValidationModel),
			Models:                    append([]ModelConfig(nil), group.Models...),
			Timeouts:                  resolved.Timeouts,
			HeaderRules:               resolved.HeaderRules,
			BlacklistThreshold:        resolved.BlacklistThreshold,
			AffinityEnabled:           resolved.AffinityEnabled,
			CodexLiveMode:             resolved.CodexLiveMode,
			ResponsesWebsocketEnabled: resolved.ResponsesWebsocketEnabled,
			EmptyResponseRetry:        resolved.EmptyResponseRetry,
			ConcurrencyLimit:          resolved.ConcurrencyLimit,
			WeightManual:              cloneWeight(group.WeightManual),
			ConnectionType:            connection.Normalize(group.ConnectionType),
			Proxy:                     groupProxy,
			ParameterOverrides:        resolved.ParameterOverrides,
		}
		params, err := input.ChannelRegistry.ValidateParams(group.ChannelID, group.Params)
		if err != nil {
			return nil, fmt.Errorf("compile group %d params: %w", group.ID, err)
		}
		target, err := input.ChannelRegistry.Resolve(group.ChannelID, group.Params)
		if err != nil {
			return nil, fmt.Errorf("compile group %d channel: %w", group.ID, err)
		}
		descriptor, _ := input.ChannelRegistry.Get(group.ChannelID)
		view.ChannelID = group.ChannelID
		view.Params = params.CanonicalJSON()
		view.ResolvedTarget = cloneResolvedTarget(target)
		view.ClientProtocols = append([]protocol.Protocol(nil), descriptor.ClientProtocols...)
		if err := appendExecutionTargets(
			snapshot.ExecutionCandidates, patterns, input.ChannelRegistry, group,
		); err != nil {
			return nil, err
		}
		snapshot.Groups[group.ID] = view
	}

	for _, accessKey := range input.AccessKeys {
		snapshot.AccessKeysByID[accessKey.ID] = newAccessKeyView(accessKey)
		if accessKey.Status == AccessKeyStatusActive {
			snapshot.AccessKeysByHash[accessKey.KeyHash] = newAccessKeyView(accessKey)
		}
	}

	sortExecutionRouteIndex(snapshot.ExecutionCandidates)
	sortExecutionRouteIndex(snapshot.ExecutionRouteCatalog)
	// 模式索引在构建期完成排序与去重后即不可变：快照发布后数据面只持读锁并发访问，
	// 且 Manager.Matches 对整个快照做 reflect.DeepEqual。
	snapshot.ExecutionPatterns = finalizeModelPatternIndex(patterns)
	snapshot.ExecutionRoutePatterns = finalizeModelPatternIndex(routePatterns)
	return snapshot, nil
}

func newAccessKeyView(input AccessKeyConfig) AccessKeyView {
	rules := append([]accessquota.Rule(nil), input.CostLimitRules...)
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].Kind != rules[j].Kind {
			return rules[i].Kind == accessquota.KindTotal
		}
		if rules[i].PeriodSeconds != rules[j].PeriodSeconds {
			return rules[i].PeriodSeconds < rules[j].PeriodSeconds
		}
		return rules[i].ID < rules[j].ID
	})
	return AccessKeyView{
		PriceMultiplier: resolvePriceMultiplier(input.PriceMultiplier),
		ID:              input.ID, Name: input.Name, Status: input.Status,
		KeySuffix:         input.KeySuffix,
		KeyPrefix:         input.KeyPrefix,
		Filters:           cloneFilterSet(input.Filters),
		ExpiresAtMS:       cloneAccessKeyExpiry(input.ExpiresAtMS),
		AllowedPeerCIDRs:  cloneAllowedPeerCIDRs(input.AllowedPeerCIDRs),
		RPMLimit:          input.RPMLimit,
		ConcurrencyLimit:  cloneAccessKeyExpiry(input.ConcurrencyLimit),
		CostLimitRules:    rules,
		RecordRequestBody: input.RecordRequestBody,
	}
}

// AccessQuotaDefinitions returns a caller-owned rules map for runtime reconciliation.
func (snapshot *ConfigSnapshot) AccessQuotaDefinitions() map[uint][]accessquota.Rule {
	definitions := make(map[uint][]accessquota.Rule)
	if snapshot == nil {
		return definitions
	}
	for accessKeyID, view := range snapshot.AccessKeysByID {
		if len(view.CostLimitRules) == 0 {
			continue
		}
		definitions[accessKeyID] = append([]accessquota.Rule(nil), view.CostLimitRules...)
	}
	return definitions
}

// modelRegistration 是路由索引的注册单元：一个对外名称指向一个上游模型。
type modelRegistration struct {
	upstreamID string
	name       string
}

func appendExecutionTargets(
	index ExecutionCandidateIndex,
	patterns modelPatternBuilder,
	registry *channel.Registry,
	group GroupConfig,
) error {
	target, err := registry.Resolve(group.ChannelID, group.Params)
	if err != nil {
		return fmt.Errorf("compile group %d channel: %w", group.ID, err)
	}
	descriptor, ok := registry.Get(group.ChannelID)
	if !ok {
		return fmt.Errorf("compile group %d channel: unknown channel %q", group.ID, group.ChannelID)
	}
	// Codex Live 由客户端提供模型，不依赖分组的模型映射。
	if group.ChannelID == channel.Codex {
		mode, ok := target.Mode(protocol.CodexLive, execution.OperationLiveCall)
		if !ok {
			return fmt.Errorf("compile group %d channel has no Codex live route", group.ID)
		}
		appendExecutionTarget(index, protocol.CodexLive, execution.OperationLiveCall, NoModelRouteKey, RouteTarget{
			GroupID: group.ID, Mode: mode, ResolvedTarget: cloneResolvedTarget(target),
		})
	}
	// 其他操作仍要求分组配置模型；无模型资源请求也不能绕过。
	if len(group.Models) == 0 {
		return nil
	}
	// 注册表只与分组模型有关，与协议、操作无关，因此在这里算一次即可。
	// 同一上游模型的多个配置条目（单别名时代的存量写法）会为同一个名字重复认领，
	// 这里按名称去重：否则同一 (名称 → 上游) 会在索引里出现两次，放大该目标的候选
	// 权重，并让失败重试反复落到同一个 target。
	// 名称集合用 RoutableModelNames 而非 ExternalModelNames：带上下文后缀的别名
	// 要连同基名一起注册，基名才可能出现在 /v1/models 里并被请求命中。
	registrations := make([]modelRegistration, 0, len(group.Models))
	claimed := make(map[string]struct{}, len(group.Models))
	for _, model := range group.Models {
		upstreamID := strings.TrimSpace(model.ID)
		// 内置 Codex Live 模型由客户端提供，不参与分组的模型映射注册。
		if group.ChannelID == channel.Codex && upstreamID == channel.CodexLiveModelID {
			continue
		}
		for _, name := range RoutableModelNames(model) {
			if _, duplicate := claimed[name]; duplicate {
				continue
			}
			claimed[name] = struct{}{}
			registrations = append(registrations, modelRegistration{upstreamID: upstreamID, name: name})
		}
	}
	for _, clientProtocol := range descriptor.ClientProtocols {
		for _, operation := range target.Operations(clientProtocol) {
			if operation == execution.OperationListModels || operation == execution.OperationProbe ||
				operation == execution.OperationLiveCall {
				continue
			}
			mode, ok := target.Mode(clientProtocol, operation)
			if !ok {
				return fmt.Errorf("compile group %d channel has no route mode for %q/%q", group.ID, clientProtocol, operation)
			}
			switch operation {
			case execution.OperationResponsesRetrieve,
				execution.OperationResponsesDelete,
				execution.OperationResponsesCancel,
				execution.OperationResponsesInputItems:
				appendExecutionTarget(index, clientProtocol, operation, NoModelRouteKey, RouteTarget{
					GroupID: group.ID, Mode: mode, ResolvedTarget: cloneResolvedTarget(target),
				})
			case execution.OperationResponsesPassthrough,
				execution.OperationMistralVoices:
				appendExecutionTarget(index, clientProtocol, operation, NoModelRouteKey, RouteTarget{
					GroupID: group.ID, Mode: mode, ResolvedTarget: cloneResolvedTarget(target),
				})
				fallthrough
			case execution.OperationChatCompletion,
				execution.OperationResponsesCreate,
				execution.OperationResponsesCompact,
				execution.OperationResponsesInputTokens,
				execution.OperationWebSearch,
				execution.OperationCountTokens,
				execution.OperationImagesGenerate,
				execution.OperationImagesEdit,
				execution.OperationEmbeddingsCreate, execution.OperationRerank,
				execution.OperationDecisionsCreate,
				execution.OperationAudioSpeech,
				execution.OperationMistralOCR,
				execution.OperationMistralFIM,
				execution.OperationMistralAudioTranscription,
				execution.OperationMistralModeration,
				execution.OperationMistralChatModeration,
				execution.OperationMistralClassification,
				execution.OperationMistralRealtimeTranscription:
				for _, registration := range registrations {
					modelMode, supported := target.ModeForModel(clientProtocol, operation, registration.upstreamID)
					if !supported {
						// 模型相关路由可排除当前模型，不影响分组中的其他模型和协议。
						continue
					}
					routeTarget := RouteTarget{
						GroupID: group.ID, UpstreamModelID: registration.upstreamID,
						Mode: modelMode, ResolvedTarget: cloneResolvedTarget(target),
					}
					// 模式与具体名称分流：模式的可匹配集合是无穷的，无法在构建期展开成
					// 索引键；而精确索引的键会被 /v1/models 直接枚举成模型列表，把
					// claude-* 放进去等于向客户端广播一个不存在的模型名。分流谓词只有
					// 一个（modelname.IsPattern），两者不可能同时命中。
					if modelname.IsPattern(registration.name) {
						appendModelPattern(patterns, clientProtocol, operation, registration.name, routeTarget)
						continue
					}
					appendExecutionTarget(index, clientProtocol, operation, registration.name, routeTarget)
				}
			default:
				return fmt.Errorf("compile group %d channel has unsupported routable operation %q", group.ID, operation)
			}
		}
	}
	return nil
}

func appendExecutionTarget(
	index ExecutionCandidateIndex,
	clientProtocol protocol.Protocol,
	operation execution.Operation,
	externalModel string,
	target RouteTarget,
) {
	if index[clientProtocol] == nil {
		index[clientProtocol] = make(map[execution.Operation]map[string][]RouteTarget)
	}
	if index[clientProtocol][operation] == nil {
		index[clientProtocol][operation] = make(map[string][]RouteTarget)
	}
	index[clientProtocol][operation][externalModel] = append(
		index[clientProtocol][operation][externalModel],
		target,
	)
}

// appendModelPattern 把一个目标登记到模式聚合器下的对应模式串。同一模式串在多个分组
// 里出现时聚合到同一条目，与精确名称跨分组聚合的行为一致。
func appendModelPattern(
	builder modelPatternBuilder,
	clientProtocol protocol.Protocol,
	operation execution.Operation,
	pattern string,
	target RouteTarget,
) {
	if builder[clientProtocol] == nil {
		builder[clientProtocol] = make(map[execution.Operation]map[string]*ModelPattern)
	}
	if builder[clientProtocol][operation] == nil {
		builder[clientProtocol][operation] = make(map[string]*ModelPattern)
	}
	entry, exists := builder[clientProtocol][operation][pattern]
	if !exists {
		entry = &ModelPattern{Pattern: pattern}
		builder[clientProtocol][operation][pattern] = entry
	}
	entry.Targets = append(entry.Targets, target)
}

func cloneResolvedTarget(target channel.ResolvedTarget) channel.ResolvedTarget {
	target.TargetConfig = append(json.RawMessage(nil), target.TargetConfig...)
	return target
}

// lessRouteTarget 是全项目唯一的目标优先级定义：原生路由优先，其后按分组 ID、上游
// 模型 ID 升序。精确索引与模式索引共用它，避免两条路径的目标排序分叉。
func lessRouteTarget(left, right RouteTarget) bool {
	if left.Mode != right.Mode {
		return left.Mode == channel.RouteNative
	}
	if left.GroupID != right.GroupID {
		return left.GroupID < right.GroupID
	}
	return left.UpstreamModelID < right.UpstreamModelID
}

func sortExecutionRouteIndex(index ExecutionCandidateIndex) {
	for _, byOperation := range index {
		for _, byModel := range byOperation {
			for model := range byModel {
				sort.Slice(byModel[model], func(i, j int) bool {
					return lessRouteTarget(byModel[model][i], byModel[model][j])
				})
			}
		}
	}
}

// finalizeModelPatternIndex 把构建期的聚合器转成不可变的查找索引：每个
// (协议, 操作) 下的模式按特异性降序排定，因此查找是「首个命中即返回」，且结果只由
// 配置内容决定，与配置顺序、map 遍历顺序无关。
//
// 排序必须在构建期完成：快照发布后数据面只持读锁并发访问，请求路径不做排序与分配；
// 且 Manager.Matches 用 reflect.DeepEqual 比较整个快照，构建期若依赖 map 迭代顺序，
// 每次比对都会判定为「配置已变更」，表现为随机的 503 configuration_changed。
func finalizeModelPatternIndex(builder modelPatternBuilder) ModelPatternIndex {
	index := make(ModelPatternIndex, len(builder))
	for clientProtocol, byOperation := range builder {
		index[clientProtocol] = make(map[execution.Operation][]ModelPattern, len(byOperation))
		for operation, byPattern := range byOperation {
			patterns := make([]ModelPattern, 0, len(byPattern))
			for _, entry := range byPattern {
				sort.Slice(entry.Targets, func(i, j int) bool {
					return lessRouteTarget(entry.Targets[i], entry.Targets[j])
				})
				patterns = append(patterns, *entry)
			}
			sort.Slice(patterns, func(i, j int) bool {
				return lessModelPattern(patterns[i].Pattern, patterns[j].Pattern)
			})
			index[clientProtocol][operation] = patterns
		}
	}
	return index
}

// lessModelPattern 定义重叠模式的裁决顺序：字面前缀更长者优先（claude-sonnet-* 比
// claude-* 更具体），前缀等长时字面字符更多者优先（claude-*-5 比 claude-* 更具体），
// 仍相同时按字节序取小以保证全序。
func lessModelPattern(left, right string) bool {
	leftPrefix, leftLiterals := modelname.PatternSpecificity(left)
	rightPrefix, rightLiterals := modelname.PatternSpecificity(right)
	if leftPrefix != rightPrefix {
		return leftPrefix > rightPrefix
	}
	if leftLiterals != rightLiterals {
		return leftLiterals > rightLiterals
	}
	return left < right
}

func validateCompileInput(input CompileInput) error {
	for model, overrides := range input.ClientModelOverrides {
		if !utf8.ValidString(model) || model == "" || strings.TrimSpace(model) != model {
			return fmt.Errorf("client model override has invalid model name")
		}
		if err := overrides.Validate(); err != nil {
			return fmt.Errorf("client model override %q: %w", model, err)
		}
		if overrides.IsEmpty() {
			return fmt.Errorf("client model override %q is empty", model)
		}
	}
	groupIDs := make(map[uint]struct{}, len(input.Groups))
	for _, group := range input.Groups {
		if group.ID == 0 {
			return fmt.Errorf("group id is required")
		}
		if _, duplicate := groupIDs[group.ID]; duplicate {
			return fmt.Errorf("duplicate group id %d", group.ID)
		}
		groupIDs[group.ID] = struct{}{}
		if group.PriceMultiplier != nil && !group.PriceMultiplier.Valid() {
			return fmt.Errorf("group %d price multiplier is invalid", group.ID)
		}
		if input.ChannelRegistry == nil {
			return fmt.Errorf("group %d channel registry is required", group.ID)
		}
		if group.ChannelID == "" {
			return fmt.Errorf("group %d channel id is required", group.ID)
		}
		if _, ok := input.ChannelRegistry.Get(group.ChannelID); !ok {
			return fmt.Errorf("group %d has unknown channel %q", group.ID, group.ChannelID)
		}
		connectionType := connection.Normalize(group.ConnectionType)
		if !input.ChannelRegistry.SupportsConnectionType(group.ChannelID, connectionType) {
			return fmt.Errorf("group %d channel %q does not support connection type %q", group.ID, group.ChannelID, connectionType)
		}
		target, err := input.ChannelRegistry.Resolve(group.ChannelID, group.Params)
		if err != nil {
			return fmt.Errorf("group %d channel %q: %w", group.ID, group.ChannelID, err)
		}
		if group.ValidationProtocol != "" {
			if _, ok := target.Mode(group.ValidationProtocol, execution.OperationProbe); !ok || connectionType == "subscription" {
				return fmt.Errorf("group %d validation protocol is unsupported", group.ID)
			}
		}
		if err := validateManualWeight(fmt.Sprintf("group %d", group.ID), group.WeightManual); err != nil {
			return err
		}
		// 名称 → 认领它的上游模型 ID。同一 ID 的多个条目（单别名时代用户借它
		// 表达「一个模型两个名」的存量写法）允许重复认领同一个名字；只有跨 ID
		// 认领同名才构成冲突——那会让该名称解析到两个不同上游，路由结果将由
		// 候选排序而非配置决定。名称集合必须与索引注册同口径（RoutableModelNames），
		// 否则会出现「编译通过但索引里两个上游抢一个名字」或反向的不一致。
		claimed := make(map[string]string, len(group.Models))
		for _, model := range group.Models {
			id := strings.TrimSpace(model.ID)
			if id == "" {
				return fmt.Errorf("group %d model id is required", group.ID)
			}
			external := ExternalModelNames(model)
			for _, name := range RoutableModelNames(model) {
				if ownerID, exists := claimed[name]; exists && ownerID != id {
					return modelNameConflictError(group.Models, group.ID, name, id, ownerID, external)
				}
				claimed[name] = id
			}
		}
	}

	credentialIDs := make(map[uint]struct{}, len(input.Credentials))
	for _, credential := range input.Credentials {
		if credential.ID == 0 {
			return fmt.Errorf("credential id is required")
		}
		if _, duplicate := credentialIDs[credential.ID]; duplicate {
			return fmt.Errorf("duplicate credential id %d", credential.ID)
		}
		credentialIDs[credential.ID] = struct{}{}
		if credential.GroupID == 0 {
			return fmt.Errorf("credential %d group id is required", credential.ID)
		}
		if _, ok := groupIDs[credential.GroupID]; !ok {
			return fmt.Errorf("credential %d belongs to unknown group %d", credential.ID, credential.GroupID)
		}
		switch credential.Status {
		case CredentialStatusActive, CredentialStatusDisabled:
		default:
			return fmt.Errorf("credential %d has invalid status %q", credential.ID, credential.Status)
		}
		if err := validateManualWeight(fmt.Sprintf("credential %d", credential.ID), credential.WeightManual); err != nil {
			return err
		}
		if credential.Version == 0 {
			return fmt.Errorf("credential %d version is required", credential.ID)
		}
		if credential.IdentityGeneration == 0 {
			return fmt.Errorf("credential %d identity generation is required", credential.ID)
		}
		if strings.TrimSpace(credential.Fingerprint) == "" {
			return fmt.Errorf("credential %d fingerprint is required", credential.ID)
		}
	}

	accessKeyIDs := make(map[uint]struct{}, len(input.AccessKeys))
	hashes := make(map[string]struct{}, len(input.AccessKeys))
	quotaDefinitions := make(map[uint][]accessquota.Rule)
	for _, accessKey := range input.AccessKeys {
		if accessKey.ID == 0 {
			return fmt.Errorf("access key id is required")
		}
		if _, duplicate := accessKeyIDs[accessKey.ID]; duplicate {
			return fmt.Errorf("duplicate access key id %d", accessKey.ID)
		}
		accessKeyIDs[accessKey.ID] = struct{}{}
		if accessKey.PriceMultiplier != nil && !accessKey.PriceMultiplier.Valid() {
			return fmt.Errorf("access key %d price multiplier is invalid", accessKey.ID)
		}
		if accessKey.ConcurrencyLimit != nil && (*accessKey.ConcurrencyLimit < 0 || *accessKey.ConcurrencyLimit > maxJSONSafeInteger) {
			return fmt.Errorf("access key %d has invalid concurrency limit", accessKey.ID)
		}
		if accessKey.RPMLimit < 0 {
			return fmt.Errorf("access key %d rpm limit must not be negative", accessKey.ID)
		}
		if accessKey.ExpiresAtMS != nil &&
			(*accessKey.ExpiresAtMS < 0 || *accessKey.ExpiresAtMS > maxSafeAccessKeyEpochMS) {
			return fmt.Errorf("access key %d expiry must be a safe millisecond value", accessKey.ID)
		}
		if err := validateAllowedPeerCIDRs(accessKey.ID, accessKey.AllowedPeerCIDRs); err != nil {
			return err
		}
		switch accessKey.Status {
		case AccessKeyStatusActive, AccessKeyStatusDisabled:
		default:
			return fmt.Errorf("access key %d has invalid status %q", accessKey.ID, accessKey.Status)
		}
		if strings.TrimSpace(accessKey.KeyHash) == "" {
			return fmt.Errorf("access key %d key hash is required", accessKey.ID)
		}
		if _, duplicate := hashes[accessKey.KeyHash]; duplicate {
			return fmt.Errorf("duplicate access key hash %q", accessKey.KeyHash)
		}
		hashes[accessKey.KeyHash] = struct{}{}
		if err := validateFilterSet(accessKey.ID, accessKey.Filters); err != nil {
			return err
		}
		if len(accessKey.CostLimitRules) > 0 {
			quotaDefinitions[accessKey.ID] = accessKey.CostLimitRules
		}
	}
	if err := accessquota.ValidateDefinitions(quotaDefinitions); err != nil {
		return fmt.Errorf("validate access key cost limit rules: %w", err)
	}
	return nil
}

func validateFilterSet(accessKeyID uint, filters FilterSet) error {
	for p := range filters.Protocols {
		if !p.Valid() {
			return fmt.Errorf("access key %d filter has invalid protocol %q", accessKeyID, p)
		}
	}
	for model := range filters.Models {
		if strings.TrimSpace(model) == "" {
			return fmt.Errorf("access key %d filter model is required", accessKeyID)
		}
	}
	return nil
}

func cloneFilterSet(source FilterSet) FilterSet {
	cloned := FilterSet{}
	if source.Groups != nil {
		cloned.Groups = make(map[uint]struct{}, len(source.Groups))
		for id := range source.Groups {
			cloned.Groups[id] = struct{}{}
		}
	}
	if source.Protocols != nil {
		cloned.Protocols = make(map[protocol.Protocol]struct{}, len(source.Protocols))
		for p := range source.Protocols {
			cloned.Protocols[p] = struct{}{}
		}
	}
	if source.Models != nil {
		cloned.Models = make(map[string]struct{}, len(source.Models))
		for model := range source.Models {
			cloned.Models[model] = struct{}{}
		}
	}
	return cloned
}

func validateAllowedPeerCIDRs(accessKeyID uint, prefixes []netip.Prefix) error {
	if len(prefixes) > 64 {
		return fmt.Errorf("access key %d allowed peer CIDR count exceeds limit", accessKeyID)
	}
	seen := make(map[netip.Prefix]struct{}, len(prefixes))
	for _, prefix := range prefixes {
		if !prefix.IsValid() || prefix.Addr().Zone() != "" || prefix.Addr().Is4In6() || prefix != prefix.Masked() {
			return fmt.Errorf("access key %d has invalid allowed peer CIDR", accessKeyID)
		}
		if _, duplicate := seen[prefix]; duplicate {
			return fmt.Errorf("access key %d has duplicate allowed peer CIDR", accessKeyID)
		}
		seen[prefix] = struct{}{}
	}
	return nil
}

func cloneAccessKeyExpiry(source *int64) *int64 {
	if source == nil {
		return nil
	}
	cloned := *source
	return &cloned
}

func cloneAllowedPeerCIDRs(source []netip.Prefix) []netip.Prefix {
	if source == nil {
		return nil
	}
	return append(make([]netip.Prefix, 0, len(source)), source...)
}

func resolvePriceMultiplier(value *pricing.PriceMultiplier) pricing.PriceMultiplier {
	if value == nil {
		return pricing.DefaultPriceMultiplier
	}
	return *value
}

func cloneClientModelOverrides(input map[string]catalog.ClientModelOverrides) map[string]catalog.ClientModelOverrides {
	if input == nil {
		return nil
	}
	cloned := make(map[string]catalog.ClientModelOverrides, len(input))
	for model, overrides := range input {
		cloned[model] = overrides.Clone()
	}
	return cloned
}
