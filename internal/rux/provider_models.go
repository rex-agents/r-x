package rux

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"

	"github.com/rex-agents/r-x/internal/harness"
)

// Every agent's engine (provider and model) can change during a session. The conversation
// so far goes along as context for the next turn, since engines don't share history.

// codexModels lists the models Codex offers, from its catalog.
func codexModels(ctx context.Context) ([]string, error) {
	out := []string{codexEngine}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "codex", "debug", "models").Output()
	if err != nil {
		return out, err
	}
	var cat struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &cat); err != nil {
		return out, err
	}
	for _, m := range cat.Models {
		if m.Slug != "" && m.Visibility != "hide" {
			out = append(out, codexEngine+"/"+m.Slug)
		}
	}
	return out, nil
}

// listProviderModels lists a configured provider's models as full specs (provider/model).
func listProviderModels(ctx context.Context, cfg harnessConfig, provider string) ([]string, error) {
	if provider == claudeCode {
		return []string{claudeCode, claudeCode + "/opus", claudeCode + "/sonnet", claudeCode + "/haiku"}, nil
	}
	if provider == codexEngine {
		return codexModels(ctx)
	}
	pc, ok := cfg.provider(provider)
	if !ok {
		return nil, fmt.Errorf("no provider named %s", provider)
	}
	key, _ := apiKey(pc.Key)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var ids []string
	var err error
	if pc.Kind == "anthropic" {
		ids, err = harness.ListAnthropicModels(ctx, key, normBase(pc.Kind, pc.BaseURL))
	} else {
		ids, err = harness.ListOpenAIModels(ctx, normBase(pc.Kind, pc.BaseURL), key, pc.Headers)
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = provider + "/" + id
	}
	return out, err
}
