package rux

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rux/quorum"
)

// leaderVault is the VaultSource named "leader": credentials from the pack's vault host, over
// the quorum link: model keys, the GitHub token and actions' secrets. Register it with
// SetVaultSource("leader", ...) and the pack's view with SetPackSource(quorum.NewPackAdapter(node)).
//
// A named account's secrets go by NAME@ACCOUNT on the vault host (ANTHROPIC_API_KEY@work,
// GEMINI_API_KEY@work), which its policy allows one by one or as PROVIDER@ACCOUNT.
//
// There is no fallback to this host's rix: a thread on the leader vault whose vault host is
// unreachable, or whose policy denies a secret, gets an error naming the secret (and, for a
// denial, the policy command), never a credential from somewhere else. The quorum's LeaderVault
// caches what the vault host answered, in memory, for its VaultTTL (10 minutes).
type leaderVault struct {
	node   *quorum.Node
	thread string // audit label when the proxy doesn't say which thread asks
}

// NewLeaderVault returns the "leader" VaultSource for a quorum node.
func NewLeaderVault(n *quorum.Node) VaultSource { return &leaderVault{node: n, thread: "proxy"} }

// get asks the vault host for one secret, with an error that says what to do about it.
func (v *leaderVault) get(ctx context.Context, thread, name string) (quorum.Secret, error) {
	if thread == "" {
		thread = v.thread
	}
	s, err := v.node.Vault().Get(ctx, thread, name)
	if err != nil {
		return s, v.explain(name, err)
	}
	return s, nil
}

// explain turns a vault host's refusal into an error naming the secret and the way out.
func (v *leaderVault) explain(name string, err error) error {
	me, host := v.node.Name(), v.node.Config().VaultHost
	switch {
	case errors.Is(err, quorum.ErrVaultDenied):
		return fmt.Errorf("%w: the vault host %s doesn't let %s read %s. On the vault host, run: rux quorum policy allow %s %s",
			quorum.ErrVaultDenied, host, me, name, me, name)
	case errors.Is(err, quorum.ErrVaultUnreachable):
		return fmt.Errorf("%s comes from the vault host, which isn't reachable, and this authority's vault is the leader's, so its own rix isn't used instead: %w", name, err)
	case errors.Is(err, quorum.ErrNotInPack):
		return fmt.Errorf("%s: this thread's vault is the leader's, but this authority isn't in a pack: %w", name, err)
	}
	return err
}

func (v *leaderVault) Credential(ctx context.Context, thread, provider, account string) (Credential, error) {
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
		s, err := v.get(ctx, thread, n+atAccount(account))
		if err == nil && s.Value != "" {
			return credentialFor(s.Value), nil
		}
		// Unreachable or denied end the search: trying another name would hit the same wall.
		if err != nil && !isMissing(err) {
			return Credential{}, err
		}
		last = err
	}
	if provider == "openai" {
		// No API key: the vault host's Codex ChatGPT sign-in (policy name codex[@ACCOUNT]),
		// which it refreshes itself and sends as an access token only.
		s, err := v.get(ctx, thread, "codex"+atAccount(account))
		switch {
		case err == nil && s.Value != "" && s.Fields["kind"] == "chatgpt":
			c := Credential{Kind: "chatgpt", Value: s.Value, Account: s.Fields["account_id"]}
			c.Expires, _ = time.Parse(time.RFC3339, s.Fields["expires"])
			return c, nil
		case err == nil && s.Value != "":
			return credentialFor(s.Value), nil
		case err != nil && !isMissing(err):
			return Credential{}, err
		}
		if account != "" {
			return Credential{}, fmt.Errorf("the vault host has no openai account named %s, as an API key or a ChatGPT sign-in (the thread is pinned to it, so the default isn't used). On the vault host, run: rix auth codex --account %s --api-key, or rix auth codex --account %s --auth-file PATH", account, account, account)
		}
		return Credential{}, errors.New("the vault host has no OpenAI API key or Codex ChatGPT sign-in. On the vault host, store a key with: rix secret set OPENAI_API_KEY, or sign in with: codex login, then: rix auth codex")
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
	full := name + atAccount(account)
	s, err := v.get(ctx, thread, full)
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

// Secrets asks the vault host for each of an action's secrets. Each is policed and audited on
// its own, by its full name (NAME or NAME@ACCOUNT).
func (v *leaderVault) Secrets(ctx context.Context, thread string, names []string) (map[string]string, error) {
	out := map[string]string{}
	for _, n := range names {
		s, err := v.get(ctx, thread, n)
		if err == nil && s.Value == "" {
			err = quorum.ErrSecretMissing
		}
		if err != nil {
			if isMissing(err) {
				return nil, fmt.Errorf("the vault host %s has no secret %s. Store it there with: %s", v.node.Config().VaultHost, n, secretSetHint(n))
			}
			return nil, err
		}
		out[n] = s.Value
	}
	return out, nil
}

// GitHub asks the vault host for its GitHub token (the policy name github).
func (v *leaderVault) GitHub(ctx context.Context, thread string) (*rixGitHubCred, error) {
	s, err := v.get(ctx, thread, "github")
	if err == nil && s.Value == "" {
		err = quorum.ErrSecretMissing
	}
	if err != nil {
		if isMissing(err) {
			return nil, fmt.Errorf("the vault host %s has no GitHub token (%v). Add one there with: rix auth github", v.node.Config().VaultHost, err)
		}
		return nil, err
	}
	src := "vault host " + v.node.Config().VaultHost
	if f := strings.TrimSpace(s.Fields["source"]); f != "" {
		src += " (" + f + ")"
	}
	return &rixGitHubCred{Username: s.Fields["username"], Password: s.Value, Source: src}, nil
}
