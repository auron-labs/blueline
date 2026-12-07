package agent

// Models and reasoning efforts a provider exposes. Nothing is listed for a
// provider that does not report them.

import (
	"blueline/internal/hideconsole"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	acp "github.com/caelis-labs/acp-go-sdk"
)

// Choice is one selectable model or effort. Group names the provider a model
// is listed under when the agent reports its models grouped.
type Choice struct{ ID, Name, Group string }

// Efforts are the reasoning efforts a model offers.
type Efforts struct {
	Choices []Choice
	Default string // ID of the effort used when none is chosen
}

// Options lists what a provider lets a request choose. Both lists are empty
// when the provider exposes neither.
type Options struct {
	Models       []Choice
	DefaultModel string // ID of the model used when none is chosen
	Efforts      Efforts
	ByModel      map[string]Efforts // efforts that differ by model; others use Efforts
}

// EffortsFor returns the efforts a model accepts, falling back to the
// provider-wide list.
func (o Options) EffortsFor(model string) Efforts {
	if model == "" {
		model = o.DefaultModel
	}
	if efforts, ok := o.ByModel[model]; ok {
		return efforts
	}
	return o.Efforts
}

const optionsTimeout = 20 * time.Second

// Options asks the provider which models and efforts it offers. dir is the
// working directory for providers that must start a session to say.
func (p Provider) Options(ctx context.Context, dir string) (Options, error) {
	ctx, cancel := context.WithTimeout(ctx, optionsTimeout)
	defer cancel()
	if p.codex {
		return codexOptions(ctx, p.executable)
	}
	if p.claude {
		return claudeOptions(), nil
	}
	return acpOptions(ctx, p, dir)
}

// codexOptions reads the model catalog the installed Codex reports, keeping
// the models it lists for selection.
func codexOptions(ctx context.Context, executable string) (Options, error) {
	cmd := hideconsole.CommandContext(ctx, executable, "debug", "models")
	isolateAgentProcess(cmd)
	out, err := cmd.Output()
	if err != nil {
		return Options{}, fmt.Errorf("list Codex models: %w", err)
	}
	var catalog struct {
		Models []struct {
			Slug                     string `json:"slug"`
			DisplayName              string `json:"display_name"`
			Visibility               string `json:"visibility"`
			DefaultReasoningLevel    string `json:"default_reasoning_level"`
			SupportedReasoningLevels []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(out, &catalog); err != nil {
		return Options{}, fmt.Errorf("read Codex models: %w", err)
	}
	opts := Options{ByModel: map[string]Efforts{}}
	for _, m := range catalog.Models {
		if m.Visibility != "list" || m.Slug == "" {
			continue
		}
		set := Efforts{Default: m.DefaultReasoningLevel}
		for _, level := range m.SupportedReasoningLevels {
			set.Choices = append(set.Choices, Choice{ID: level.Effort, Name: effortName(level.Effort)})
		}
		name := m.DisplayName
		if name == "" {
			name = m.Slug
		}
		opts.Models = append(opts.Models, Choice{ID: m.Slug, Name: name})
		opts.ByModel[m.Slug] = set
	}
	if len(opts.Models) > 0 {
		opts.DefaultModel = opts.Models[0].ID
	}
	return opts, nil
}

// claudeOptions lists the model aliases the Claude Code CLI accepts, which
// always mean the latest model of that family, and its reasoning efforts. The
// CLI has no command that lists them, so they are fixed. Haiku takes no effort.
func claudeOptions() Options {
	efforts := Efforts{}
	for _, id := range []string{"low", "medium", "high", "xhigh", "max"} {
		efforts.Choices = append(efforts.Choices, Choice{ID: id, Name: effortName(id)})
	}
	return Options{
		Models:       []Choice{{ID: "sonnet", Name: "Sonnet"}, {ID: "opus", Name: "Opus"}, {ID: "haiku", Name: "Haiku"}, {ID: "fable", Name: "Fable"}},
		DefaultModel: "sonnet",
		Efforts:      efforts,
		ByModel:      map[string]Efforts{"haiku": {}},
	}
}

func effortName(id string) string {
	if id == "xhigh" {
		return "Extra high"
	}
	r, size := utf8.DecodeRuneInString(id)
	return string(unicode.ToUpper(r)) + id[size:]
}

// acpOptions starts a session without tools, only to read the options the
// agent advertises for it.
func acpOptions(ctx context.Context, provider Provider, dir string) (opts Options, err error) {
	process, _, stop, err := startACP(ctx, &agentACPClient{}, provider, dir)
	if err != nil {
		return Options{}, err
	}
	defer func() { err = stop(ctx, err) }()
	if _, err = initializeACP(ctx, process.Connection); err != nil {
		return Options{}, err
	}
	session, err := process.Connection.NewSession(ctx, acp.NewSessionRequest{Cwd: dir, McpServers: []acp.McpServer{}})
	if err != nil {
		return Options{}, fmt.Errorf("create ACP session: %w", err)
	}
	return acpConfigOptions(session.ConfigOptions), nil
}

// acpConfigOptions reads the model and reasoning selectors from a session's
// configuration options.
func acpConfigOptions(configs []acp.SessionConfigOption) Options {
	var opts Options
	if effort := acpSelect(configs, acp.SessionConfigOptionCategoryThoughtLevel); effort != nil {
		opts.Efforts = Efforts{Choices: acpChoices(effort, false), Default: string(effort.CurrentValue)}
	}
	if model := acpSelect(configs, acp.SessionConfigOptionCategoryModel); model != nil {
		opts.Models, opts.DefaultModel = acpChoices(model, true), string(model.CurrentValue)
		dropEffortNames(opts.Models, opts.Efforts.Choices)
	}
	return opts
}

// dropEffortNames removes an effort from the name of a model that also has a
// Reasoning selector. Some agents list one model per effort ("SWE-2.1 Medium")
// next to that selector, so the name would contradict the level chosen. Words
// inside parentheses belong to a combination of models and stay; a name that
// would then match another model's keeps its effort. The selector lists only
// the levels of the current model, so the usual effort words count as well.
func dropEffortNames(models, efforts []Choice) {
	if len(efforts) == 0 {
		return
	}
	words := []string{"Low", "Medium", "High", "XHigh", "Max"}
	for _, e := range efforts {
		words = append(words, e.Name)
	}
	stripped := make([]string, len(models))
	counts := map[string]int{}
	for i, m := range models {
		depth := 0
		var kept []string
		for _, word := range strings.Fields(m.Name) {
			isEffort := depth == 0 && slices.ContainsFunc(words, func(w string) bool { return strings.EqualFold(w, word) })
			if !isEffort {
				kept = append(kept, word)
			}
			depth += strings.Count(word, "(") - strings.Count(word, ")")
		}
		stripped[i] = strings.Join(kept, " ")
		if stripped[i] == "" {
			stripped[i] = m.Name
		}
		counts[stripped[i]]++
	}
	for i := range models {
		if counts[stripped[i]] == 1 {
			models[i].Name = stripped[i]
		}
	}
}

func acpSelect(configs []acp.SessionConfigOption, category acp.SessionConfigOptionCategory) *acp.SessionConfigOptionSelect {
	for _, config := range configs {
		if s := config.Select; s != nil && s.Category != nil && *s.Category == category {
			return s
		}
	}
	return nil
}

// acpChoices lists a selector's options; withGroups records the group each
// belongs to, which only models use.
func acpChoices(s *acp.SessionConfigOptionSelect, withGroups bool) []Choice {
	var choices []Choice
	add := func(group string, options []acp.SessionConfigSelectOption) {
		for _, option := range options {
			choices = append(choices, Choice{ID: string(option.Value), Name: strings.TrimSpace(option.Name), Group: group})
		}
	}
	if s.Options.Ungrouped != nil {
		add("", *s.Options.Ungrouped)
	}
	if s.Options.Grouped != nil {
		for _, group := range *s.Options.Grouped {
			name := ""
			if withGroups {
				name = strings.TrimSpace(group.Name)
			}
			add(name, group.Options)
		}
	}
	return choices
}

// applyACPSelection sets the requested model and effort on a new session.
// A selector the agent does not expose is left alone.
func applyACPSelection(ctx context.Context, conn *acp.ClientSideConnection, session acp.SessionId, configs []acp.SessionConfigOption, req Request) error {
	for _, pick := range []struct {
		category acp.SessionConfigOptionCategory
		value    string
	}{{acp.SessionConfigOptionCategoryModel, req.Model}, {acp.SessionConfigOptionCategoryThoughtLevel, req.Effort}} {
		config := acpSelect(configs, pick.category)
		if config == nil || pick.value == "" || string(config.CurrentValue) == pick.value {
			continue
		}
		_, err := conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{ValueId: &acp.SetSessionConfigOptionValueId{
			SessionId: session, ConfigId: config.Id, Value: acp.SessionConfigValueId(pick.value),
		}})
		if err != nil {
			return fmt.Errorf("set %s %q: %w", config.Name, pick.value, err)
		}
	}
	return nil
}
