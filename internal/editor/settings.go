package editor

// settings.go: the app-wide settings window. Settings are stored in
// prefs.json and apply to every project.

import (
	"blueline/internal/applog"
	"blueline/internal/extapi"
	"blueline/internal/projects"
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/auron-labs/mygo-framework/v2/logging"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type settingsWindow struct {
	win *mygo.Window
	// agent reuses the Agent panel's provider discovery and model choices.
	agent agentPanel
	cli   cliInstall
}

var settings *settingsWindow

func openSettings() {
	if settings != nil && !settings.win.IsDestroyed() {
		settings.win.Focus()
		return
	}
	s := &settingsWindow{}
	settings = s
	s.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Settings",
		Width:     560,
		Height:    560,
		MinWidth:  420,
		MinHeight: 300,
		Content:   ui.View(s.view),
	})
	s.win.OnClosed(func() { s.agent.closed, s.cli.closed = true, true })
	s.agent.refreshProviders(s.win, settingsWorkDir)
	s.cli.refresh(s.win)
}

// settingsWorkDir is where agents are started to read their models: the
// selected project, else the home folder.
func settingsWorkDir() string {
	if registered, err := projects.Load(); err == nil {
		if i := projects.LoadSelected(registered); i >= 0 && i < len(registered) {
			return registered[i].Path
		}
	}
	home, _ := os.UserHomeDir()
	return home
}

func (s *settingsWindow) view(c *ui.Context) {
	applyAppearance(c)
	colors := appPalette(c)
	p := &s.agent
	names := make([]string, len(p.providers))
	for i, provider := range p.providers {
		names[i] = provider.Name
	}
	ui.Column(c).Fill().Background(colors.bg).Padding(24).Gap(24).Children(func() {
		components.Text(c, "Settings").Bold().FontSize(28)
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			components.Text(c, "Default agent").Bold().FontSize(14)
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Select(c.Key("settings-agent"), &p.provider, names).Grow(1).MinWidth(0).Height(30).Background(colors.bg).Label("Agent").Disabled(p.discovering || len(names) == 0).OnChange(func() {
					appPrefs.DefaultAgent = p.provider
					appPrefs.save()
					p.loadOptions(s.win, settingsWorkDir)
				})
				outlinedIconButton(c, colors, lucide.RefreshCw(), "Refresh local agents").Disabled(p.discovering).OnClick(func() { p.refreshProviders(s.win, settingsWorkDir) })
			})
			if len(p.options.Models) > 0 {
				model, _ := p.selection()
				name := choiceName(p.options.Models, model)
				ui.Column(c.Key("settings-model-field")).FillWidth().Gap(4).Children(func() {
					components.Text(c, "Model").FontSize(12).TextColor(colors.muted)
					ui.Select(c.Key("settings-model"), &name, choiceNames(p.options.Models)).FillWidth().Height(30).Background(colors.bg).Label("Model").OnChange(func() {
						p.choose(p.options.Models, name, func(choice *agentChoice, id string) { choice.Model = id })
					})
				})
			}
			switch {
			case p.discovering:
				components.Text(c, "Looking for local agents…").Wrap().FontSize(12).TextColor(colors.muted)
			case p.loadingOptions:
				components.Text(c, "Loading models…").Wrap().FontSize(12).TextColor(colors.muted)
			case p.discoveryNotice != "":
				components.Text(c, p.discoveryNotice).Wrap().FontSize(12).TextColor(colors.muted)
			}
		})
		s.cliView(c, colors)
		s.extensionView(c, colors)
		s.debugView(c, colors)
	})
}

// debugView is the "Troubleshooting" section: debug logging and the log it writes to.
func (s *settingsWindow) debugView(c *ui.Context, colors chromePalette) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		components.Text(c, "Troubleshooting").Bold().FontSize(14)
		ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
			components.Checkbox(c, &appPrefs.DebugLogging, "Debug logging").OnChange(func() {
				applog.SetDebug(appPrefs.DebugLogging)
				appPrefs.save()
			})
			ui.Row(c).Grow(1)
			if path := applog.Path("blueline"); path != "" {
				components.Button(c, "Show log", components.ButtonSecondary).OnClick(func() { mygo.Shell.ShowItemInFolder(path) })
			}
		})
		components.Text(c, "Logs everything agents send and receive. The log grows quickly, so turn this off when you're done.").Wrap().FontSize(12).TextColor(colors.muted)
	})
}

// extensionView is the "Browser extension" section: the key that pairs the
// extension with the app.
func (s *settingsWindow) extensionView(c *ui.Context, colors chromePalette) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		components.Text(c, "Browser extension").Bold().FontSize(14)
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			components.Button(c, "Copy pairing key", components.ButtonSecondary).OnClick(func() {
				if key, err := extapi.Key(); err != nil {
					logging.ReportUnexpected(context.Background(), slog.Default(), "settingsWindow.extensionView", "editor", fmt.Errorf("extension: %w", err))
				} else {
					mygo.Clipboard.WriteText(key)
				}
			})
			components.Button(c, "New key", components.ButtonSecondary).OnClick(func() {
				if _, err := extapi.NewKey(); err != nil {
					logging.ReportUnexpected(context.Background(), slog.Default(), "settingsWindow.extensionView", "editor", fmt.Errorf("extension: %w", err))
				}
			})
		})
		if extensionPortTaken() {
			components.Text(c, "Another program is using port 7421, so the browser extension can't connect.").Wrap().FontSize(12).TextColor(colors.muted)
		}
	})
}

// cliView is the "Command line tool" section.
func (s *settingsWindow) cliView(c *ui.Context, colors chromePalette) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		components.Text(c, "Command line tool").Bold().FontSize(14)
		ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
			components.Text(c, s.cli.statusLine()).Wrap().Grow(1).FontSize(14)
			if s.cli.checked && (s.cli.status.State != Installed || s.cli.err != nil) {
				components.Button(c, s.cli.buttonLabel(), components.ButtonSecondary).Disabled(s.cli.busy).OnClick(func() { s.cli.install(s.win) })
			}
		})
		components.Text(c, "Installs blueline-cli to ~/.local/bin. Make sure that folder is on your shell's PATH.").Wrap().FontSize(12).TextColor(colors.muted)
	})
}
