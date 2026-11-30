package rux

import (
	"context"
	"errors"
	"fmt"

	"github.com/rex-agents/r-x/internal/rux/quorum"
)

// leaderVault is the VaultSource named "leader": model credentials from the pack's vault
// host, over the quorum link. Register it with SetVaultSource("leader", ...) and the pack's
// view with SetPackSource(quorum.NewPackAdapter(node)).
//
// A named account's secrets go by NAME@ACCOUNT on the vault host (ANTHROPIC_API_KEY@work,
// GEMINI_API_KEY@work), which its policy allows one by one or as PROVIDER@ACCOUNT.
type leaderVault struct {
	node   *quorum.Node
	thread string // audit label when the proxy doesn't say which thread asks
}

// NewLeaderVault returns the "leader" VaultSource for a quorum node.
func NewLeaderVault(n *quorum.Node) VaultSource { return &leaderVault{node: n, thread: "proxy"} }

func (v *leaderVault) Credential(ctx context.Context, thread, provider, account string) (Credential, error) {
	if thread == "" {
		thread = v.thread
	}
	var names []string
	switch provider {
	case "anthropic":
		names = []string{"ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN"}
	case "openai":
		names = []string{"OPENAI_API_KEY"}
	default:
		return Credential{}, fmt.Errorf("unknown provider %q", provider)
	}
	var last error
	for _, n := range names {
		s, err := v.node.Vault().Get(ctx, thread, n+atAccount(account))
		if err == nil && s.Value != "" {
			return credentialFor(s.Value), nil
		}
		// Unreachable or denied end the search: trying another name would hit the same wall.
		if err != nil && !isMissing(err) {
			return Credential{}, err
		}
		last = err
	}
	if account != "" {
		return Credential{}, fmt.Errorf("the vault host has no %s account named %s (the thread is pinned to it, so the default isn't used): %w", provider, account, last)
	}
	return Credential{}, fmt.Errorf("the vault host has none of %v: %w", names, last)
}

func isMissing(err error) bool { return errors.Is(err, quorum.ErrSecretMissing) }

// Secret asks the vault host for one named secret, such as a configured provider's key, in the
// default account or a named one. The vault host's policy must allow it
// (rux quorum policy allow MEMBER NAME, or NAME@ACCOUNT).
func (v *leaderVault) Secret(ctx context.Context, thread, name, account string) (string, error) {
	if thread == "" {
		thread = v.thread
	}
	full := name + atAccount(account)
	s, err := v.node.Vault().Get(ctx, thread, full)
	if err != nil {
		if isMissing(err) {
			return "", fmt.Errorf("the vault host has no %s: %w", full, err)
		}
		return "", err
	}
	if s.Value == "" {
		return "", fmt.Errorf("the vault host has no %s", full)
	}
	return s.Value, nil
}
