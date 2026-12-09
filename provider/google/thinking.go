package google

import (
	"fmt"
	"strings"

	"github.com/cuatroochenta-idi/looper-agent/provider"
	"google.golang.org/genai"
)

func (p *Provider) applyThinking(model string, config *genai.GenerateContentConfig, rc *provider.ReasoningConfig) error {
	effort, budget := p.defaultEffort, p.defaultThinkingBudget
	include := p.defaultIncludeThoughts || p.includeReasoning
	if rc != nil {
		effort, budget = rc.Effort, rc.BudgetTokens
		include = rc.IncludeInOutput
	}

	thinking := genai.ThinkingConfig{IncludeThoughts: include}
	model = modelName(model)
	if usesThinkingLevels(model) {
		if effort == provider.ReasoningEffortNone && budget > 0 {
			switch {
			case budget <= 1024:
				effort = provider.ReasoningEffortLow
			case budget <= 4096:
				effort = provider.ReasoningEffortMedium
			default:
				effort = provider.ReasoningEffortHigh
			}
			if strings.HasPrefix(model, "gemini-3-pro") && effort == provider.ReasoningEffortMedium {
				effort = provider.ReasoningEffortHigh
			}
		}

		level, err := thinkingLevel(model, effort)
		if err != nil {
			return err
		}
		thinking.ThinkingLevel = level
	} else {
		if effort == provider.ReasoningEffortDisabled {
			if strings.HasPrefix(model, "gemini-2.5-pro") {
				return fmt.Errorf("google: %s requires thinking", model)
			}
			thinking.ThinkingBudget = genai.Ptr(int32(0))
		} else {
			if budget <= 0 {
				budget = effortToBudget(effort)
			}
			if budget > 0 {
				thinking.ThinkingBudget = genai.Ptr(int32(budget))
			}
		}
	}

	if thinking.IncludeThoughts || thinking.ThinkingBudget != nil || thinking.ThinkingLevel != "" {
		config.ThinkingConfig = &thinking
	}
	return nil
}

func modelName(model string) string {
	if i := strings.LastIndexByte(model, '/'); i >= 0 {
		return model[i+1:]
	}
	return model
}

func usesThinkingLevels(model string) bool {
	return strings.HasPrefix(model, "gemini-3-") || strings.HasPrefix(model, "gemini-3.") || isGemini4(model) ||
		strings.HasPrefix(model, "gemini-flash-") || model == "gemini-pro-latest" ||
		model == "gemini-2.5-pro" || model == "gemini-2.5-flash"
}

func thinkingLevel(model string, effort provider.ReasoningEffort) (genai.ThinkingLevel, error) {
	switch effort {
	case provider.ReasoningEffortNone:
		return "", nil
	case provider.ReasoningEffortMinimal:
		switch {
		case strings.HasPrefix(model, "gemini-3.8-"), strings.HasPrefix(model, "gemini-3.7-"),
			strings.HasPrefix(model, "gemini-3-pro"), strings.HasPrefix(model, "gemini-3.1-pro"),
			isGemini4(model), model == "gemini-2.5-pro":
			break
		default:
			return genai.ThinkingLevelMinimal, nil
		}
	case provider.ReasoningEffortLow:
		return genai.ThinkingLevelLow, nil
	case provider.ReasoningEffortMedium:
		if !strings.HasPrefix(model, "gemini-3-pro") {
			return genai.ThinkingLevelMedium, nil
		}
	case provider.ReasoningEffortHigh:
		return genai.ThinkingLevelHigh, nil
	case provider.ReasoningEffortXHigh:
		if strings.HasPrefix(model, "gemini-4-neon") || strings.HasPrefix(model, "gemini-4-hydrogen") {
			return genai.ThinkingLevelXhigh, nil
		}
	}
	return "", fmt.Errorf("google: %s does not support reasoning effort %q", model, effort)
}

func effortToBudget(e provider.ReasoningEffort) int {
	switch e {
	case provider.ReasoningEffortMinimal:
		return 256
	case provider.ReasoningEffortLow:
		return 1024
	case provider.ReasoningEffortMedium:
		return 4096
	case provider.ReasoningEffortHigh, provider.ReasoningEffortXHigh, provider.ReasoningEffortMax:
		return 16384
	default:
		return 0
	}
}

func isGemini4(model string) bool {
	return strings.HasPrefix(modelName(model), "gemini-4-")
}

func usesFixedSampling(model string) bool {
	name := modelName(model)
	return isGemini4(model) ||
		strings.HasPrefix(name, "gemini-3.6-") || strings.HasPrefix(name, "gemini-3.7-") ||
		strings.HasPrefix(name, "gemini-3.8-") || name == "gemini-2.5-pro"
}
