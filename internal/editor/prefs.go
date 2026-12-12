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
	Appearance   string // "system" | "light" | "dark"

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
}

var (
	prefNudgeSmall     = appsettings.NewKey("nudgeSmall", 1.0, positive)
	prefNudgeBig       = appsettings.NewKey("nudgeBig", 10.0, positive)
	prefWheelZoom      = appsettings.NewKey("wheelZoom", false, nil)
	prefInvertWheel    = appsettings.NewKey("invertWheel", false, nil)
	prefSnapPixel      = appsettings.NewKey("snapPixel", false, nil)
	prefPixelGrid      = appsettings.NewKey("pixelGrid", false, nil)
	prefReduceMotion   = appsettings.NewKey("reduceMotion", false, nil)
	prefAppearance     = appsettings.NewKey("appearance", "system", oneOf("system", "light", "dark"))
	prefSidebarWidth   = appsettings.NewKey[float32]("sidebarWidth", 0, nil)
	prefInspectorWidth = appsettings.NewKey[float32]("inspectorWidth", 0, nil)
	prefNavigatorWidth = appsettings.NewKey[float32]("navigatorWidth", 0, nil)
	prefNavCollapsed   = appsettings.NewKey("navigatorCollapsed", false, nil)
	prefNavRows        = appsettings.NewKey[map[string]bool]("navigatorRows", nil, nil)
	prefDefaultAgent   = appsettings.NewKey("defaultAgent", "", nil)
	prefAgentChoices   = appsettings.NewKey[map[string]agentChoice]("agentChoices", nil, nil)
	prefPinnedModels   = appsettings.NewKey[map[string][]string]("pinnedModels", nil, nil)
	prefSkills         = appsettings.NewKey[[]string]("skills", nil, nil)
	prefDebugLogging   = appsettings.NewKey("debugLogging", false, nil)
	prefShortcuts      = appsettings.NewKey[map[string]string]("shortcuts", nil, validShortcuts)
)

// appPrefs holds the defaults until loadPrefs reads prefs.json.
var appPrefs = prefs{NudgeSmall: 1, NudgeBig: 10, Appearance: "system", ImageSearch: true}

func positive(v float64) error {
	if v <= 0 {
		return errors.New("must be more than 0")
	}
	return nil
}

func oneOf(allowed ...string) func(string) error {
	return func(v string) error {
		if !slices.Contains(allowed, v) {
			return fmt.Errorf("must be one of %v", allowed)
		}
		return nil
	}
}

func prefsPath() (string, error) {
	dir, err := appdata.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "prefs.json"), nil
}

// prefValues opens prefs.json, creating its folder so a pref can be saved.
// The file is read and replaced on every call, so nothing is held open.
func prefValues() (*appsettings.Values, error) {
	path, err := prefsPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create Blueline's folder: %w", err)
	}
	store, err := jsonfile.New(path)
	if err != nil {
		return nil, fmt.Errorf("open prefs.json: %w", err)
	}
	values, err := appsettings.New(store, prefNudgeSmall, prefNudgeBig, prefWheelZoom, prefInvertWheel, prefSnapPixel, prefPixelGrid, prefReduceMotion, prefAppearance, prefSidebarWidth, prefInspectorWidth, prefNavigatorWidth, prefNavCollapsed, prefNavRows, prefDefaultAgent, prefAgentChoices, prefPinnedModels, prefSkills, prefDebugLogging, prefShortcuts, toolhost.PrefImageSearch)
	if err != nil {
		return nil, fmt.Errorf("define prefs: %w", err)
	}
	return values, nil
}

// savedPrefs is each pref's JSON as last loaded or saved. save writes only the
// prefs that differ, so another process sharing prefs.json (the app and a
// browser tab) keeps its changes to the others.
var savedPrefs = map[string]json.RawMessage{}

// loadPrefs reads prefs.json. A pref that is missing or invalid keeps its
// default; an invalid one is reported.
func loadPrefs() {
	values, err := prefValues()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "loadPrefs", "editor", err)
		return
	}
	ctx := context.Background()
	p := &appPrefs
	err = errors.Join(
		loadPref(ctx, values, prefNudgeSmall, &p.NudgeSmall),
		loadPref(ctx, values, prefNudgeBig, &p.NudgeBig),
		loadPref(ctx, values, prefWheelZoom, &p.WheelZoom),
		loadPref(ctx, values, prefInvertWheel, &p.InvertWheel),
		loadPref(ctx, values, prefSnapPixel, &p.SnapPixel),
		loadPref(ctx, values, prefPixelGrid, &p.PixelGrid),
		loadPref(ctx, values, prefReduceMotion, &p.ReduceMotion),
		loadPref(ctx, values, prefAppearance, &p.Appearance),
		loadPref(ctx, values, prefSidebarWidth, &p.SidebarWidth),
		loadPref(ctx, values, prefInspectorWidth, &p.InspectorWidth),
		loadPref(ctx, values, prefNavigatorWidth, &p.NavigatorWidth),
		loadPref(ctx, values, prefNavCollapsed, &p.NavigatorCollapsed),
		loadPref(ctx, values, prefNavRows, &p.NavigatorRows),
		loadPref(ctx, values, prefDefaultAgent, &p.DefaultAgent),
		loadPref(ctx, values, prefAgentChoices, &p.AgentChoices),
		loadPref(ctx, values, prefPinnedModels, &p.PinnedModels),
		loadPref(ctx, values, prefSkills, &p.Skills),
		loadPref(ctx, values, prefDebugLogging, &p.DebugLogging),
		loadPref(ctx, values, toolhost.PrefImageSearch, &p.ImageSearch),
		loadPref(ctx, values, prefShortcuts, &p.Shortcuts),
	)
	if err != nil {
		logging.ReportUnexpected(ctx, slog.Default(), "loadPrefs", "editor", fmt.Errorf("read prefs.json: %w", err))
	}
}

// save writes the changed prefs. A failure is not shown to the person but is
// reported.
func (p *prefs) save() {
	values, err := prefValues()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "prefs.save", "editor", err)
		return
	}
	ctx := context.Background()
	err = errors.Join(
		savePref(ctx, values, prefNudgeSmall, p.NudgeSmall),
		savePref(ctx, values, prefNudgeBig, p.NudgeBig),
		savePref(ctx, values, prefWheelZoom, p.WheelZoom),
		savePref(ctx, values, prefInvertWheel, p.InvertWheel),
		savePref(ctx, values, prefSnapPixel, p.SnapPixel),
		savePref(ctx, values, prefPixelGrid, p.PixelGrid),
		savePref(ctx, values, prefReduceMotion, p.ReduceMotion),
		savePref(ctx, values, prefAppearance, p.Appearance),
		savePref(ctx, values, prefSidebarWidth, p.SidebarWidth),
		savePref(ctx, values, prefInspectorWidth, p.InspectorWidth),
		savePref(ctx, values, prefNavigatorWidth, p.NavigatorWidth),
		savePref(ctx, values, prefNavCollapsed, p.NavigatorCollapsed),
		savePref(ctx, values, prefNavRows, p.NavigatorRows),
		savePref(ctx, values, prefDefaultAgent, p.DefaultAgent),
		savePref(ctx, values, prefAgentChoices, p.AgentChoices),
		savePref(ctx, values, prefPinnedModels, p.PinnedModels),
		savePref(ctx, values, prefSkills, p.Skills),
		savePref(ctx, values, prefDebugLogging, p.DebugLogging),
		savePref(ctx, values, toolhost.PrefImageSearch, p.ImageSearch),
		savePref(ctx, values, prefShortcuts, p.Shortcuts),
	)
	if err != nil {
		logging.ReportUnexpected(ctx, slog.Default(), "prefs.save", "editor", fmt.Errorf("save prefs.json: %w", err))
	}
}

func loadPref[T any](ctx context.Context, values *appsettings.Values, key appsettings.Key[T], dst *T) error {
	v, err := appsettings.Get(ctx, values, key)
	if err != nil {
		return fmt.Errorf("load pref: %w", err)
	}
	*dst = v
	savedPrefs[key.Name()], _ = json.Marshal(v)
	return nil
}

func savePref[T any](ctx context.Context, values *appsettings.Values, key appsettings.Key[T], v T) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode pref %q: %w", key.Name(), err)
	}
	if bytes.Equal(savedPrefs[key.Name()], raw) {
		return nil
	}
	if err := appsettings.Set(ctx, values, key, v); err != nil {
		return fmt.Errorf("save pref: %w", err)
	}
	savedPrefs[key.Name()] = raw
	return nil
}
