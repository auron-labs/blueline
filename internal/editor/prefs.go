package editor

// prefs.go: the app-level editor preferences, kept apart from documents in
// prefs.json in Blueline's folder through the framework's settings store.

import (
	"blueline/internal/appdata"
	"blueline/internal/toolhost"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/auron-labs/mygo/framework/logging"
	appsettings "github.com/auron-labs/mygo/framework/settings"
	"github.com/auron-labs/mygo/framework/settings/jsonfile"
)

type prefs struct {
	NudgeSmall   float64
	NudgeBig     float64
	WheelZoom    bool // scroll zooms without holding Cmd
	InvertWheel  bool // reverse zoom direction
	SnapPixel    bool
	PixelGrid    bool
	ReduceMotion bool
	Appearance   string // one of appearanceNames

	SidebarWidth   float32 // left sidebar width; 0 is the default
	InspectorWidth float32 // inspector width; 0 is the default

	NavigatorWidth     float32         // the project sidebar's width; 0 is the default
	NavigatorCollapsed bool            // the project sidebar is hidden
	NavigatorRows      map[string]bool // project and folder rows opened or folded by the person, by folder

	DefaultAgent string                 // agent provider new Agent panels start with
	AgentChoices map[string]agentChoice // model and effort per agent provider
	PinnedModels map[string][]string    // models pinned to the top of the model menu per agent provider
	Skills       []string               // SKILL.md files the person added to the Agent composer

	DebugLogging bool // write agent protocol traffic and other detail to the log
	ImageSearch  bool // agents may search Openverse for pictures

	Shortcuts map[string]string // accelerator chosen in Settings per command id

	// file is prefs.json, "" for prefs kept only in memory, as tests and the
	// harness keep them.
	file string
	// saved is each pref's JSON as last loaded or saved. save writes only the
	// prefs that differ, so another process sharing prefs.json (the app and a
	// browser tab) keeps its changes to the others.
	saved map[string]json.RawMessage
}

// prefFields are the prefs: each one's name in prefs.json, its default and
// what makes a value valid, and the field holding it.
var prefFields = []prefField{
	bindPref(appsettings.NewKey("nudgeSmall", 1.0, positive), func(p *prefs) *float64 { return &p.NudgeSmall }),
	bindPref(appsettings.NewKey("nudgeBig", 10.0, positive), func(p *prefs) *float64 { return &p.NudgeBig }),
	bindPref(appsettings.NewKey("wheelZoom", false, nil), func(p *prefs) *bool { return &p.WheelZoom }),
	bindPref(appsettings.NewKey("invertWheel", false, nil), func(p *prefs) *bool { return &p.InvertWheel }),
	bindPref(appsettings.NewKey("snapPixel", false, nil), func(p *prefs) *bool { return &p.SnapPixel }),
	bindPref(appsettings.NewKey("pixelGrid", false, nil), func(p *prefs) *bool { return &p.PixelGrid }),
	bindPref(appsettings.NewKey("reduceMotion", false, nil), func(p *prefs) *bool { return &p.ReduceMotion }),
	bindPref(appsettings.NewKey("appearance", "system", validAppearance), func(p *prefs) *string { return &p.Appearance }),
	bindPref(appsettings.NewKey[float32]("sidebarWidth", 0, nil), func(p *prefs) *float32 { return &p.SidebarWidth }),
	bindPref(appsettings.NewKey[float32]("inspectorWidth", 0, nil), func(p *prefs) *float32 { return &p.InspectorWidth }),
	bindPref(appsettings.NewKey[float32]("navigatorWidth", 0, nil), func(p *prefs) *float32 { return &p.NavigatorWidth }),
	bindPref(appsettings.NewKey("navigatorCollapsed", false, nil), func(p *prefs) *bool { return &p.NavigatorCollapsed }),
	bindPref(appsettings.NewKey[map[string]bool]("navigatorRows", nil, nil), func(p *prefs) *map[string]bool { return &p.NavigatorRows }),
	bindPref(appsettings.NewKey("defaultAgent", "", nil), func(p *prefs) *string { return &p.DefaultAgent }),
	bindPref(appsettings.NewKey[map[string]agentChoice]("agentChoices", nil, nil), func(p *prefs) *map[string]agentChoice { return &p.AgentChoices }),
	bindPref(appsettings.NewKey[map[string][]string]("pinnedModels", nil, nil), func(p *prefs) *map[string][]string { return &p.PinnedModels }),
	bindPref(appsettings.NewKey[[]string]("skills", nil, nil), func(p *prefs) *[]string { return &p.Skills }),
	bindPref(appsettings.NewKey("debugLogging", false, nil), func(p *prefs) *bool { return &p.DebugLogging }),
	bindPref(toolhost.PrefImageSearch, func(p *prefs) *bool { return &p.ImageSearch }),
	bindPref(appsettings.NewKey[map[string]string]("shortcuts", nil, validShortcuts), func(p *prefs) *map[string]string { return &p.Shortcuts }),
}

// prefField is one row of prefFields.
type prefField interface {
	definition() appsettings.Definition
	load(ctx context.Context, values, defaults *appsettings.Values, p *prefs) error
	save(ctx context.Context, values *appsettings.Values, p *prefs) error
}

type boundPref[T any] struct {
	key   appsettings.Key[T]
	field func(*prefs) *T
}

func bindPref[T any](key appsettings.Key[T], field func(*prefs) *T) prefField {
	return boundPref[T]{key, field}
}

func (b boundPref[T]) definition() appsettings.Definition { return b.key }

// load reads the pref into its field. An invalid stored value leaves the
// field at its default, and the file as it is until the pref is changed.
func (b boundPref[T]) load(ctx context.Context, values, defaults *appsettings.Values, p *prefs) error {
	v, loadErr := appsettings.Get(ctx, values, b.key)
	if loadErr != nil {
		loadErr = fmt.Errorf("load pref: %w", loadErr)
		var err error
		if v, err = appsettings.Get(ctx, defaults, b.key); err != nil {
			return fmt.Errorf("default pref: %w", err)
		}
	}
	*b.field(p) = v
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode pref %q: %w", b.key.Name(), err)
	}
	p.saved[b.key.Name()] = raw
	return loadErr
}

func (b boundPref[T]) save(ctx context.Context, values *appsettings.Values, p *prefs) error {
	v := *b.field(p)
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode pref %q: %w", b.key.Name(), err)
	}
	if bytes.Equal(p.saved[b.key.Name()], raw) {
		return nil
	}
	if err := appsettings.Set(ctx, values, b.key, v); err != nil {
		return fmt.Errorf("save pref: %w", err)
	}
	p.saved[b.key.Name()] = raw
	return nil
}

func positive(v float64) error {
	if v <= 0 {
		return errors.New("must be more than 0")
	}
	return nil
}

func validAppearance(v string) error {
	values := make([]string, len(appearanceNames))
	for i, a := range appearanceNames {
		values[i] = a.value
	}
	if !slices.Contains(values, v) {
		return fmt.Errorf("must be one of %v", values)
	}
	return nil
}

func prefsPath() (string, error) {
	dir, err := appdata.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "prefs.json"), nil
}

// loadPrefs reads the prefs in file, "" for the defaults kept in memory. A
// pref that is missing or invalid keeps its default; an invalid one is
// reported.
func loadPrefs(file string) *prefs {
	p := &prefs{file: file, saved: map[string]json.RawMessage{}}
	defaults, err := defineFields(noStore{})
	if err != nil {
		panic(err) // prefFields defines each pref once
	}
	values, err := p.values()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "loadPrefs", "editor", err)
		values = defaults
	}
	ctx := context.Background()
	errs := make([]error, 0, len(prefFields))
	for _, f := range prefFields {
		errs = append(errs, f.load(ctx, values, defaults, p))
	}
	if err := errors.Join(errs...); err != nil {
		logging.ReportUnexpected(ctx, slog.Default(), "loadPrefs", "editor", fmt.Errorf("read prefs.json: %w", err))
	}
	return p
}

// save writes the changed prefs. A failure is not shown to the person but is
// reported.
func (p *prefs) save() {
	values, err := p.values()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "prefs.save", "editor", err)
		return
	}
	ctx := context.Background()
	errs := make([]error, 0, len(prefFields))
	for _, f := range prefFields {
		errs = append(errs, f.save(ctx, values, p))
	}
	if err := errors.Join(errs...); err != nil {
		logging.ReportUnexpected(ctx, slog.Default(), "prefs.save", "editor", fmt.Errorf("save prefs.json: %w", err))
	}
}

// values opens prefs.json, creating its folder so a pref can be saved. The
// file is read and replaced on every call, so nothing is held open.
func (p *prefs) values() (*appsettings.Values, error) {
	if p.file == "" {
		return defineFields(noStore{})
	}
	if err := os.MkdirAll(filepath.Dir(p.file), 0o700); err != nil {
		return nil, fmt.Errorf("create Blueline's folder: %w", err)
	}
	store, err := jsonfile.New(p.file)
	if err != nil {
		return nil, fmt.Errorf("open prefs.json: %w", err)
	}
	return defineFields(store)
}

func defineFields(store appsettings.Store) (*appsettings.Values, error) {
	definitions := make([]appsettings.Definition, len(prefFields))
	for i, f := range prefFields {
		definitions[i] = f.definition()
	}
	values, err := appsettings.New(store, definitions...)
	if err != nil {
		return nil, fmt.Errorf("define prefs: %w", err)
	}
	return values, nil
}

// noStore reads nothing and keeps nothing, for prefs kept in their fields
// alone.
type noStore struct{}

func (noStore) Read(context.Context, string) (json.RawMessage, bool, error) { return nil, false, nil }
func (noStore) Write(context.Context, string, json.RawMessage) error        { return nil }
func (noStore) Delete(context.Context, string) error                        { return nil }
