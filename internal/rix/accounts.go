package rix

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

// Named accounts are an opt-in second (third, …) credential for a model provider, beside the
// default one rix auth and rix secret set keep. Nothing about the default changes. On disk:
//
//	config.json             "accounts": {"claude": {"work": {"token_file": PATH}},
//	                                     "codex":  {"client-x": {"auth_file": PATH}}}
//	accounts/AGENT/NAME/    the credential files rix auth --account saved (0700 dirs, 0600 files)
//	accounts/secrets.json   named secrets' accounts: {"GEMINI_API_KEY": {"work": "…"}} (0600)
//
// An account is named [a-z0-9][a-z0-9-]{0,31}; "default" is the unnamed one and can't be used.

var accountNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// DefaultAccount is the name the unnamed credentials go by where a name must be shown.
const DefaultAccount = "default"

// ValidAccount checks a named account's name.
func ValidAccount(name string) error {
	if name == DefaultAccount {
		return errors.New(`"default" is the unnamed account: leave --account out to use it`)
	}
	if !accountNameRe.MatchString(name) {
		return fmt.Errorf("%q isn't a valid account name. Use up to 32 lowercase letters, digits and dashes, starting with a letter or digit", name)
	}
	return nil
}

// AgentProviders are the model proxy's provider names for each agent's credentials.
var AgentProviders = map[string]string{"claude": "anthropic", "codex": "openai"}

// providerSecrets are the secret names that are a built-in provider's credential, with their kind.
var providerSecrets = map[string][2]string{
	"ANTHROPIC_API_KEY":       {"anthropic", "api_key"},
	"CLAUDE_CODE_OAUTH_TOKEN": {"anthropic", "oauth"},
	"OPENAI_API_KEY":          {"openai", "api_key"},
}

func accountsDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "accounts")
}

// AccountFile is where rix auth --account saves a credential setting's value.
func AccountFile(configPath, agent, account, setting string) string {
	return filepath.Join(accountsDir(configPath), agent, account, SecretFiles[[2]string{agent, setting}])
}

// AgentAccount is a named account's credentials for an agent: Credential as Agents gives it,
// or nil when there's no such account.
func (c *Config) AgentAccount(agent, account string) (map[string]string, error) {
	all, err := c.agentAccounts()
	if err != nil {
		return nil, err
	}
	return all[agent][account], nil
}

// agentAccounts reads the accounts section: agent → account → setting → file.
func (c *Config) agentAccounts() (map[string]map[string]map[string]string, error) {
	out := map[string]map[string]map[string]string{}
	raw, ok := c.Data["accounts"]
	if !ok || raw == nil {
		return out, nil
	}
	section, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Expected an object for accounts in %s", c.Path)
	}
	for _, agent := range sortedKeys(section) {
		if Credentials[agent] == nil {
			return nil, fmt.Errorf("Unknown agent %s in accounts in %s. Use claude or codex", agent, c.Path)
		}
		named, ok := section[agent].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("Expected an object for accounts.%s in %s", agent, c.Path)
		}
		out[agent] = map[string]map[string]string{}
		for _, name := range sortedKeys(named) {
			if err := ValidAccount(name); err != nil {
				return nil, fmt.Errorf("accounts.%s in %s: %v", agent, c.Path, err)
			}
			settings, ok := named[name].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("Expected an object for accounts.%s.%s in %s", agent, name, c.Path)
			}
			cred := map[string]string{}
			for _, setting := range sortedKeys(settings) {
				if _, known := Credentials[agent][setting]; !known {
					return nil, fmt.Errorf("Unknown setting accounts.%s.%s.%s in %s", agent, name, setting, c.Path)
				}
				s, ok := settings[setting].(string)
				if !ok || s == "" {
					return nil, fmt.Errorf("Expected a file path for accounts.%s.%s.%s in %s", agent, name, setting, c.Path)
				}
				path, err := sys.ConfiguredFile(s)
				if err != nil {
					return nil, err
				}
				if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 != 0 {
					return nil, fmt.Errorf("%s holds a credential for %s, so only you may read it. Run chmod 600 %s", path, AgentNames[agent], path)
				}
				cred[setting] = path
			}
			if len(cred) != 1 {
				return nil, fmt.Errorf("Choose one credential for accounts.%s.%s in %s", agent, name, c.Path)
			}
			out[agent][name] = cred
		}
	}
	return out, nil
}

// AgentsFor is Agents with the named accounts chosen, {agent: account}, in place of each
// agent's default credential. An account that isn't there is an error, never the default.
func (c *Config) AgentsFor(accounts map[string]string) (map[string]*Agent, error) {
	agents, err := c.Agents()
	if err != nil {
		return nil, err
	}
	for _, agent := range AgentOrder {
		name := accounts[agent]
		if name == "" || name == DefaultAccount {
			continue
		}
		cred, err := c.AgentAccount(agent, name)
		if err != nil {
			return nil, err
		}
		if cred == nil {
			return nil, fmt.Errorf("No %s account named %s in rix. Add it with rix auth %s --account %s", AgentNames[agent], name, agent, name)
		}
		a := *agents[agent]
		a.Credential = cred
		agents[agent] = &a
	}
	return agents, nil
}

// ---- named secrets' accounts ----

func accountSecretsPath() string {
	return filepath.Join(accountsDir(ConfigLocation("")), "secrets.json")
}

// LoadAccountSecrets reads every named secret's accounts: {NAME: {account: value}}.
func LoadAccountSecrets() (map[string]map[string]string, error) {
	path := accountSecretsPath()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s holds secrets, so only you may read it. Run chmod 600 %s", path, path)
	}
	out := map[string]map[string]string{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("Could not read %s: %v", path, err)
	}
	return out, nil
}

// UpdateAccountSecrets locks the named secrets' accounts, lets fn change them and saves them.
func UpdateAccountSecrets(fn func(map[string]map[string]string) error) error {
	path := accountSecretsPath()
	if _, err := sys.PrivateDir(filepath.Dir(path)); err != nil {
		return err
	}
	lock, err := sys.WaitLock(path + ".lock")
	if err != nil {
		return err
	}
	defer lock.Unlock()
	secrets, err := LoadAccountSecrets()
	if err != nil {
		return err
	}
	if err := fn(secrets); err != nil {
		return err
	}
	for k, v := range secrets {
		if len(v) == 0 {
			delete(secrets, k)
		}
	}
	data, err := json.MarshalIndent(secrets, "", "  ")
	if err != nil {
		return err
	}
	return sys.WritePrivate(path, string(data)+"\n")
}

// AccountSecret is one named secret's value in an account, and whether it's there.
func AccountSecret(name, account string) (string, bool, error) {
	all, err := LoadAccountSecrets()
	if err != nil {
		return "", false, err
	}
	v, ok := all[name][account]
	return v, ok, nil
}

// ---- listing and removing ----

// AccountInfo is one named account as rix account ls shows it. It never carries a value.
type AccountInfo struct {
	// Provider is the model proxy's name for it: anthropic (rix auth claude, ANTHROPIC_API_KEY,
	// CLAUDE_CODE_OAUTH_TOKEN), openai (rix auth codex, OPENAI_API_KEY), or else the secret's name.
	Provider string `json:"provider"`
	Name     string `json:"name"`
	// Kind is api_key, oauth (a Claude subscription token), chatgpt_login (a Codex login file)
	// or secret (any other named secret).
	Kind string `json:"kind"`
	// Agent is the agent rix auth --account stored it for, or Secret the secret it's an account of.
	Agent  string `json:"agent,omitempty"`
	Secret string `json:"secret,omitempty"`
}

var settingKinds = map[string]string{"token_file": "oauth", "api_key_file": "api_key", "auth_file": "chatgpt_login"}

// ListAccounts is every named account, sorted by provider, name and kind.
func ListAccounts(c *Config) ([]AccountInfo, error) {
	var out []AccountInfo
	agents, err := c.agentAccounts()
	if err != nil {
		return nil, err
	}
	for agent, named := range agents {
		for name, cred := range named {
			for setting := range cred {
				out = append(out, AccountInfo{Provider: AgentProviders[agent], Name: name, Kind: settingKinds[setting], Agent: agent})
			}
		}
	}
	secrets, err := LoadAccountSecrets()
	if err != nil {
		return nil, err
	}
	for secret, named := range secrets {
		for name := range named {
			info := AccountInfo{Provider: secret, Name: name, Kind: "secret", Secret: secret}
			if p, ok := providerSecrets[secret]; ok {
				info.Provider, info.Kind = p[0], p[1]
			}
			out = append(out, info)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Kind+a.Secret < b.Kind+b.Secret
	})
	return out, nil
}

// RemoveAccount forgets a named account: for anthropic or openai, the agent credential and the
// provider's secrets in that account; for anything else, the secret of that name in it. It
// reports whether there was anything to remove.
func RemoveAccount(provider, name string) (bool, error) {
	if err := ValidAccount(name); err != nil {
		return false, err
	}
	removed := false
	path := ConfigLocation("")
	for agent, p := range AgentProviders {
		if p != provider {
			continue
		}
		var dir string
		err := UpdateThen(path, func(data map[string]any) error {
			section, _ := data["accounts"].(map[string]any)
			named, _ := section[agent].(map[string]any)
			if _, ok := named[name]; !ok {
				return nil
			}
			delete(named, name)
			if len(named) == 0 {
				delete(section, agent)
			}
			if len(section) == 0 {
				delete(data, "accounts")
			}
			removed, dir = true, filepath.Join(accountsDir(path), agent, name)
			return nil
		}, func() {
			if dir != "" {
				os.RemoveAll(dir) // only rix's own copies; a referenced Codex login file stays
			}
		})
		if err != nil {
			return removed, err
		}
	}
	err := UpdateAccountSecrets(func(s map[string]map[string]string) error {
		for secret, named := range s {
			p, builtin := providerSecrets[secret]
			if (builtin && p[0] == provider) || secret == provider {
				if _, ok := named[name]; ok {
					delete(named, name)
					removed = true
				}
			}
		}
		return nil
	})
	return removed, err
}

func accountCommand() *cobra.Command {
	c := &cobra.Command{
		Use:   "account",
		Short: "list and remove named model accounts",
		Long: "Named accounts are extra credentials for a model provider, beside the default one. Add one with\n" +
			"rix auth claude --account NAME, rix auth codex --account NAME, or rix secret set KEY --account NAME.\n" +
			"rux projects choose which account each provider uses.",
	}
	var asJSON bool
	ls := &cobra.Command{
		Use:   "ls",
		Short: "list named accounts (provider, name, kind; never values)",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := LoadConfig("")
			if err != nil {
				return err
			}
			list, err := ListAccounts(cfg)
			if err != nil {
				return err
			}
			if asJSON {
				if list == nil {
					list = []AccountInfo{}
				}
				return json.NewEncoder(ui.Stdout()).Encode(map[string]any{"accounts": list})
			}
			if len(list) == 0 {
				ui.Info("No named accounts. Every provider uses its default credential")
				ui.Hint("Add one with " + ui.Code("rix auth claude --account NAME"))
				return nil
			}
			var rows [][]string
			for _, a := range list {
				from := a.Secret
				if a.Agent != "" {
					from = "rix auth " + a.Agent
				}
				rows = append(rows, []string{a.Provider, ui.Bold(a.Name), a.Kind, from})
			}
			ui.Table([]string{"provider", "account", "kind", "from"}, rows)
			return nil
		},
	}
	ls.Flags().BoolVar(&asJSON, "json", false, `print {"accounts": [{"provider", "name", "kind", ...}]}`)
	rm := &cobra.Command{
		Use:   "rm PROVIDER NAME",
		Short: "forget a named account, such as rix account rm anthropic work",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			removed, err := RemoveAccount(args[0], args[1])
			if err != nil {
				return err
			}
			if !removed {
				ui.Skip("No %s account named %s", args[0], args[1])
				return nil
			}
			ui.Done("Removed the %s account %s", args[0], ui.Bold(args[1]))
			ui.Info("Threads pinned to it fail their model requests until you add it again")
			return nil
		},
	}
	c.AddCommand(ls, rm)
	return c
}

// updateAccountConfig is rix auth --account's change to the config: accounts.AGENT.NAME gets
// the new settings (values saved under accounts/AGENT/NAME/), or goes when there are none.
// Files the account no longer uses are added to obsolete, to go once the config is saved.
func updateAccountConfig(path string, data map[string]any, agent, account string, update map[string]string, saved, obsolete *[]string) error {
	section, _ := data["accounts"].(map[string]any)
	if section == nil {
		section = map[string]any{}
	}
	named, _ := section[agent].(map[string]any)
	if named == nil {
		named = map[string]any{}
	}
	for key := range SecretFiles {
		if key[0] == agent {
			if _, kept := update[key[1]]; !kept {
				*obsolete = append(*obsolete, AccountFile(path, agent, account, key[1]))
			}
		}
	}
	settings := map[string]any{}
	for setting, value := range update {
		if v, ok := strings.CutPrefix(value, "@"); ok {
			settings[setting] = v
			continue
		}
		file := AccountFile(path, agent, account, setting)
		if _, err := sys.PrivateDir(filepath.Dir(file)); err != nil {
			return err
		}
		if err := sys.WritePrivate(file, value+"\n"); err != nil {
			return err
		}
		*saved = append(*saved, file)
		settings[setting] = file
	}
	if len(settings) == 0 {
		delete(named, account)
	} else {
		named[account] = settings
	}
	if len(named) == 0 {
		delete(section, agent)
	} else {
		section[agent] = named
	}
	if len(section) == 0 {
		delete(data, "accounts")
	} else {
		data["accounts"] = section
	}
	return nil
}

// rememberAccounts records the accounts a guest signs its agents in with, after checking them.
// Agents it doesn't name keep theirs; "default" puts one back on the default credential.
func rememberAccounts(guest string, accounts map[string]string) error {
	state, err := loadState(guest)
	if err != nil {
		return err
	}
	clean := map[string]string{}
	for k, v := range state.Accounts {
		clean[k] = v
	}
	for agent, name := range accounts {
		if Credentials[agent] == nil {
			return fmt.Errorf("Unknown agent %s in the launch's accounts. Use claude or codex", agent)
		}
		if name == "" || name == DefaultAccount {
			delete(clean, agent)
			continue
		}
		if err := ValidAccount(name); err != nil {
			return err
		}
		clean[agent] = name
	}
	state.Accounts = clean
	if len(clean) == 0 {
		state.Accounts = nil
	}
	return saveState(guest, state)
}

// accountLabel is " (account NAME)" for messages, or "" for the default.
func accountLabel(account string) string {
	if account == "" {
		return ""
	}
	return " (account " + account + ")"
}

// parseAccountArgs reads --account AGENT=NAME flags.
func parseAccountArgs(values []string) (map[string]string, error) {
	out := map[string]string{}
	for _, item := range values {
		agent, name, ok := strings.Cut(strings.TrimSpace(item), "=")
		if !ok || Credentials[agent] == nil {
			return nil, fmt.Errorf("Expected AGENT=ACCOUNT for --account, such as claude=work, not %q", item)
		}
		if name != DefaultAccount {
			if err := ValidAccount(name); err != nil {
				return nil, err
			}
		}
		out[agent] = name
	}
	return out, nil
}
