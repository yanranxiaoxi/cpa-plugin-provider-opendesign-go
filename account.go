package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	abi "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	api "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

type architecture struct {
	Input    []string `json:"input_modalities"`
	Output   []string `json:"output_modalities"`
	Modality string   `json:"modality"`
}

func modalities(values []string, fallback string) []string {
	if len(values) == 0 {
		values = strings.Split(fallback, "+")
	}
	var out []string
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value != "" && !slices.Contains(out, value) {
			out = append(out, value)
		}
	}
	return out
}

// Only an explicit non-text output rules out chat. Older entries omit modalities.
func (a architecture) chatInputs() ([]string, bool) {
	input, output, _ := strings.Cut(a.Modality, "->")
	if output == "" {
		input = ""
	}
	outputs := modalities(a.Output, output)
	if len(outputs) != 0 && !slices.Contains(outputs, "text") {
		return nil, false
	}
	return modalities(a.Input, input), true
}

func (c client) models(k credential) (api.ModelResponse, error) {
	var catalog struct {
		Data []struct {
			ID           string
			Created      int64
			Enabled      *bool
			OwnedBy      string   `json:"owned_by"`
			Context      int64    `json:"context_length"`
			Output       int64    `json:"max_completion_tokens"`
			Parameters   []string `json:"supported_parameters"`
			Reasoning    bool     `json:"supports_reasoning"`
			Architecture architecture
			Metadata     struct {
				Context    int64 `json:"context_limit"`
				Output     int64 `json:"output_budget"`
				Capability string
				Cost       string
				Effort     string `json:"reasoning_effort"`
			}
		}
	}
	out := api.ModelResponse{Provider: provider, Models: []api.ModelInfo{}}
	if err := c.query(gateway+"/models", k.Runtime, "", nil, &catalog); err != nil {
		return out, err
	}
	if catalog.Data == nil {
		return out, errors.New("OpenDesign 未返回模型目录")
	}
	// CPA applies aliases and exclusions after catalog discovery.
	seen := map[string]bool{}
	for _, m := range catalog.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] || m.Enabled != nil && !*m.Enabled {
			continue
		}
		inputs, chat := m.Architecture.chatInputs()
		if !chat {
			continue
		}
		seen[id] = true
		context := cmp.Or(max(0, m.Context), max(0, m.Metadata.Context))
		output := cmp.Or(max(0, m.Output), max(0, m.Metadata.Output))
		var details []string
		if capability := strings.TrimSpace(m.Metadata.Capability); capability != "" {
			details = append(details, "能力："+capability)
		}
		if cost := strings.TrimSpace(m.Metadata.Cost); cost != "" {
			details = append(details, "成本档次："+cost)
		}
		// A default effort is not a list of allowed thinking levels.
		var thinking *api.ThinkingSupport
		if m.Reasoning {
			// Without a capability marker CPA strips reasoning before execution.
			thinking = &api.ThinkingSupport{}
		}
		if effort := strings.TrimSpace(m.Metadata.Effort); effort != "" {
			details = append(details, "默认思考："+effort)
		} else if m.Reasoning {
			details = append(details, "支持思考")
		}
		out.Models = append(out.Models, api.ModelInfo{
			ID: id, DisplayName: id, Object: "model", Created: m.Created,
			Thinking:    thinking,
			Description: strings.Join(details, " · "),
			OwnedBy:     cmp.Or(m.OwnedBy, provider), Type: provider,
			ContextLength: context, InputTokenLimit: context,
			MaxCompletionTokens: output, OutputTokenLimit: output,
			SupportedParameters:        m.Parameters,
			SupportedGenerationMethods: []string{"chat"},
			SupportedInputModalities:   inputs,
			SupportedOutputModalities:  []string{"text"},
		})
	}
	return out, nil
}

type funding struct {
	WorkspaceID string
	BalanceUSD  json.Number
	CodingPlan  struct {
		Tier    string
		Windows []struct {
			DurationSeconds                             int64
			RemainingCredits, LimitCredits, UsedCredits json.Number
			ResetsAt                                    string
		}
	}
}

// Keep control-plane failures separate from model credential errors. Preserve
// rate-limit hints and never use the runtime key as a billing fallback.
func controlError(err error) error {
	var upstream *abi.Error
	if errors.As(err, &upstream) {
		switch upstream.HTTPStatus {
		case http.StatusUnauthorized:
			return errors.New("OpenDesign 额度密钥未通过认证（401），请重新进行设备授权；模型密钥独立")
		case http.StatusForbidden:
			return errors.New("OpenDesign 拒绝查询额度（403），请检查当前工作区和账单权限；模型密钥独立")
		default:
			return upstream
		}
	}
	return fmt.Errorf("OpenDesign 额度查询失败，请稍后重试：%w", err)
}

func (c client) quota(k credential) (api.QuotaFetchResponse, error) {
	var workspace struct{ ActiveWorkspaceID, WorkspaceID string }
	var out api.QuotaFetchResponse
	if k.Disabled {
		return out, errors.New("OpenDesign 凭据已禁用")
	}
	if k.Control == "" || strings.ContainsAny(k.Control, " \t\r\n") {
		return out, errors.New("OpenDesign 缺少有效的额度密钥，请重新进行设备授权；模型密钥独立")
	}
	if err := c.query(control+"/workspaces/current", k.Control, "", nil, &workspace); err != nil {
		return out, controlError(err)
	}
	id := cmp.Or(workspace.ActiveWorkspaceID, workspace.WorkspaceID)
	if id == "" {
		return out, errors.New("OpenDesign 未返回当前工作区")
	}
	var data funding
	if err := c.query(control+"/workspaces/"+url.PathEscape(id)+"/billing/funding-check", k.Control, id, nil, &data); err != nil {
		return out, controlError(err)
	}
	if data.WorkspaceID != "" && id != data.WorkspaceID {
		return out, errors.New("OpenDesign 工作区不匹配")
	}
	if tier := data.CodingPlan.Tier; tier != "" {
		out.Subscription = &api.QuotaSubscription{Plan: tier, TierID: tier, TierName: tier}
	}
	if balance, err := data.BalanceUSD.Float64(); err == nil {
		out.Summary = []api.QuotaMetric{{Key: "balance", Label: "工作区余额", Value: balance, Format: "currency", Currency: "USD"}}
	}
	group := api.QuotaGroup{DisplayName: "Coding Plan"}
	for _, w := range data.CodingPlan.Windows {
		limit, err := w.LimitCredits.Float64()
		if err != nil || limit <= 0 || w.DurationSeconds <= 0 {
			continue
		}
		remaining, err := w.RemainingCredits.Float64()
		if err != nil {
			used, e := w.UsedCredits.Float64()
			if e != nil {
				continue
			}
			remaining = limit - used
		}
		duration := fmt.Sprintf("%ds", w.DurationSeconds)
		// CPAMC recognizes weekly or week, not 7d, on the quota timeline.
		if w.DurationSeconds == 7*86400 {
			duration = "weekly"
		} else if w.DurationSeconds%86400 == 0 {
			duration = fmt.Sprintf("%dd", w.DurationSeconds/86400)
		} else if w.DurationSeconds%3600 == 0 {
			duration = fmt.Sprintf("%dh", w.DurationSeconds/3600)
		}
		b := api.QuotaBucket{Window: duration, RemainingFraction: math.Max(0, math.Min(1, remaining/limit)), Description: fmt.Sprintf("%s · %g / %g credits", duration, remaining, limit)}
		if reset, e := time.Parse(time.RFC3339, w.ResetsAt); e == nil {
			b.ResetTime = reset.UTC().Format(time.RFC3339)
		}
		group.Buckets = append(group.Buckets, b)
	}
	if len(group.Buckets) > 0 {
		out.Groups = []api.QuotaGroup{group}
	} else if len(out.Summary) == 0 {
		return out, errors.New("OpenDesign 未返回可用的额度数据")
	}
	return out, nil
}
