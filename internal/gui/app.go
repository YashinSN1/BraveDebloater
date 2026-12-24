//go:build gui

package gui

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"brave-setup/internal/backup"
	"brave-setup/internal/brave"
	"brave-setup/internal/catalog"
	"brave-setup/internal/policy"
	"brave-setup/internal/runner"
	"brave-setup/internal/state"
)

type App struct {
	ctx         context.Context
	cat         *catalog.Catalog
	st          *state.State
	initial     *state.State
	channels    []brave.ChannelInfo
	onlyOrigin  bool
	profileName string
	backupDir   string
}

type BootstrapPayload struct {
	Catalog      *catalog.Catalog    `json:"catalog"`
	Presets      []catalog.Preset    `json:"presets"`
	Channels     []brave.ChannelInfo `json:"channels"`
	OnlyOrigin   bool                `json:"only_origin"`
	State        *state.State        `json:"state"`
	OS           string              `json:"os"`
	BraveRunning bool                `json:"brave_running"`
	HasBackup    bool                `json:"has_backup"`
}

type ActionResult struct {
	OK       bool                 `json:"ok"`
	Message  string               `json:"message"`
	Warnings []string             `json:"warnings,omitempty"`
	Changes  []state.Change       `json:"changes,omitempty"`
	State    *state.State         `json:"state,omitempty"`
	Verify   *runner.VerifyReport `json:"verify,omitempty"`
}

func Run(cat *catalog.Catalog, frontendFS embed.FS, profileName, backupDir string) error {
	channels := brave.DetectAll("")
	st := runner.ReadInitialState(cat, channels, profileName, "")
	app := &App{
		cat:         cat,
		st:          st,
		initial:     st.Clone(),
		channels:    channels,
		onlyOrigin:  brave.OnlyOriginInstalled(channels),
		profileName: profileName,
		backupDir:   backupDir,
	}
	sub, err := fs.Sub(frontendFS, "frontend/dist")
	if err != nil {
		return err
	}
	return wails.Run(&options.App{
		Title:     "brave-setup",
		Width:     1120,
		Height:    760,
		MinWidth:  900,
		MinHeight: 620,
		AssetServer: &assetserver.Options{
			Assets: sub,
		},
		OnStartup: app.startup,
		Bind: []any{
			app,
		},
	})
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) GetBootstrap() BootstrapPayload {
	running, _ := brave.IsRunning()
	bdir := a.backupDir
	if bdir == "" {
		bdir, _ = backup.DefaultDir()
	}
	return BootstrapPayload{
		Catalog:      a.cat,
		Presets:      a.cat.Presets,
		Channels:     a.channels,
		OnlyOrigin:   a.onlyOrigin,
		State:        a.st,
		OS:           runtime.GOOS,
		BraveRunning: running,
		HasBackup:    backup.Exists(bdir),
	}
}

func (a *App) CheckStatus() ActionResult {
	running, _ := brave.IsRunning()
	a.channels = brave.DetectAll("")
	bdir := a.backupDir
	if bdir == "" {
		bdir, _ = backup.DefaultDir()
	}
	msg := "Brave is closed and ready."
	if running {
		msg = "Brave is currently running. Please close Brave before applying."
	}
	return ActionResult{OK: !running, Message: msg, State: a.st}
}

func (a *App) UndoBackup() ActionResult {
	running, _ := brave.IsRunning()
	if running {
		return ActionResult{OK: false, Message: "Please close Brave completely before undoing."}
	}
	bdir := a.backupDir
	if bdir == "" {
		bdir, _ = backup.DefaultDir()
	}
	if !backup.Exists(bdir) {
		return ActionResult{OK: false, Message: "No backup found to restore."}
	}
	if !policy.IsElevated() {
		if err := elevateFromGUI([]string{"undo", "--backup-dir", bdir}); err != nil {
			return ActionResult{OK: false, Message: "Undo failed: " + err.Error()}
		}
		a.Resync()
		return ActionResult{OK: true, Message: "Backup restored! Restart Brave.", State: a.st}
	}
	nf, nr, err := runner.Undo(bdir)
	if err != nil {
		return ActionResult{OK: false, Message: err.Error()}
	}
	a.Resync()
	return ActionResult{OK: true, Message: fmt.Sprintf("Restored %d file(s) and %d registry entries.", nf, nr), State: a.st}
}

func (a *App) GetPendingChanges() []state.Change {
	return a.st.Diff(a.cat, a.initial)
}

func (a *App) TogglePolicy(id string) ActionResult {
	item := a.cat.FindPolicyByID(id)
	if item == nil {
		return ActionResult{OK: false, Message: "Unknown policy: " + id, State: a.st}
	}
	warn, err := a.st.TogglePolicy(a.cat, item)
	if err != nil {
		return ActionResult{OK: false, Message: err.Error(), State: a.st}
	}
	var warns []string
	if warn != "" {
		warns = append(warns, warn)
	}
	return ActionResult{OK: true, Warnings: warns, State: a.st, Changes: a.GetPendingChanges()}
}

func (a *App) SetSelectPolicy(id string, val any) ActionResult {
	item := a.cat.FindPolicyByID(id)
	if item == nil {
		return ActionResult{OK: false, Message: "Unknown policy: " + id, State: a.st}
	}
	a.st.SetSelectPolicy(item, val)
	return ActionResult{OK: true, State: a.st, Changes: a.GetPendingChanges()}
}

func (a *App) TogglePref(id string) ActionResult {
	a.st.Preferences[id] = !a.st.Preferences[id]
	return ActionResult{OK: true, State: a.st, Changes: a.GetPendingChanges()}
}

func (a *App) SetDNS(mode, tmpl, nextDNSID string) ActionResult {
	a.st.DnsMode = mode
	a.st.DnsTemplates = tmpl
	a.st.NextDNSID = nextDNSID
	return ActionResult{OK: true, State: a.st, Changes: a.GetPendingChanges()}
}

func (a *App) LoadPreset(name string, confirmOverride bool) ActionResult {
	p := a.cat.FindPreset(name)
	if p == nil {
		return ActionResult{OK: false, Message: "Preset not found: " + name, State: a.st}
	}
	warns, err := a.st.LoadPreset(a.cat, p, confirmOverride)
	if err != nil {
		return ActionResult{OK: false, Message: err.Error(), State: a.st}
	}
	return ActionResult{OK: true, Message: "Loaded " + p.Name, Warnings: warns, State: a.st, Changes: a.GetPendingChanges()}
}

func (a *App) Resync() ActionResult {
	a.channels = brave.DetectAll("")
	a.st = runner.ReadInitialState(a.cat, a.channels, a.profileName, "")
	a.initial = a.st.Clone()
	return ActionResult{OK: true, Message: "Re-synced from machine policies and Brave Preferences.", State: a.st, Changes: nil}
}

func (a *App) ResetStaged() ActionResult {
	a.st.Reset()
	return ActionResult{OK: true, Message: "Cleared all staged settings. Click Apply to remove managed policies.", State: a.st, Changes: a.GetPendingChanges()}
}

func (a *App) ExportConfig() ActionResult {
	path, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:           "Export brave-setup settings",
		DefaultFilename: "brave-setup-settings.json",
		Filters:         []wailsRuntime.FileFilter{{DisplayName: "JSON Files", Pattern: "*.json"}},
	})
	if err != nil || path == "" {
		return ActionResult{OK: false, Message: "Export cancelled", State: a.st}
	}
	if err := runner.ExportToFile(a.st, path); err != nil {
		return ActionResult{OK: false, Message: err.Error(), State: a.st}
	}
	return ActionResult{OK: true, Message: "Exported to " + path, State: a.st}
}

func (a *App) ImportConfig() ActionResult {
	path, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title:   "Import SlimBrave-Neo / brave-setup JSON",
		Filters: []wailsRuntime.FileFilter{{DisplayName: "JSON Files", Pattern: "*.json"}},
	})
	if err != nil || path == "" {
		return ActionResult{OK: false, Message: "Import cancelled", State: a.st}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ActionResult{OK: false, Message: err.Error(), State: a.st}
	}
	skipped, warns, err := a.st.ImportJSON(a.cat, raw)
	if err != nil {
		return ActionResult{OK: false, Message: err.Error(), State: a.st}
	}
	allWarns := append(warns, skipped...)
	return ActionResult{
		OK:       true,
		Message:  fmt.Sprintf("Imported %s (%d skipped/noted).", path, len(allWarns)),
		Warnings: allWarns,
		State:    a.st,
		Changes:  a.GetPendingChanges(),
	}
}

func (a *App) Apply() ActionResult {
	if running, _ := brave.IsRunning(); running {
		return ActionResult{OK: false, Message: "Brave is currently open. Please close Brave completely, then click Apply again.", State: a.st}
	}
	if err := a.st.ValidateDNS(); err != nil {
		return ActionResult{OK: false, Message: err.Error(), State: a.st}
	}
	if !policy.IsElevated() {
		// Unprivileged GUI: elevate only the Apply step via CLI
		tmp, err := os.CreateTemp("", "brave-setup-gui-*.json")
		if err != nil {
			return ActionResult{OK: false, Message: err.Error(), State: a.st}
		}
		b, _ := a.st.ExportJSON()
		_, _ = tmp.Write(b)
		tmp.Close()

		args := []string{"apply", "--import", tmp.Name(), "--profile", a.profileName, "--backup-dir", a.backupDir}
		if err := elevateFromGUI(args); err != nil {
			return ActionResult{OK: false, Message: "Elevation failed: " + err.Error(), State: a.st}
		}
		// Read back verification after elevated apply
		rep := runner.Verify(a.cat, a.st, a.channels, a.profileName, "")
		a.initial = a.st.Clone()
		return ActionResult{OK: rep.Fail == 0, Message: "Applied with elevation.", State: a.st, Verify: rep}
	}

	bdir := a.backupDir
	if bdir == "" {
		bdir, _ = backup.DefaultDir()
	}
	res, err := runner.Apply(a.cat, a.st, a.channels, a.profileName, bdir, policy.ApplyOptions{})
	if err != nil {
		return ActionResult{OK: false, Message: err.Error(), State: a.st}
	}
	rep := runner.Verify(a.cat, a.st, a.channels, a.profileName, "")
	a.initial = a.st.Clone()
	return ActionResult{
		OK:      rep.Fail == 0,
		Message: fmt.Sprintf("Applied %d policy and %d preference change(s).", len(res.PolicyChanges), len(res.PrefChanges)),
		State:   a.st,
		Verify:  rep,
	}
}

func elevateFromGUI(args []string) error {
	if runtime.GOOS == "darwin" {
		exe, _ := os.Executable()
		cmdStr := fmt.Sprintf("%q %s", exe, strings.Join(args, " "))
		script := fmt.Sprintf(`do shell script %q with administrator privileges`, cmdStr)
		return exec.Command("osascript", "-e", script).Run()
	}
	return policy.ElevateWithArgs(args)
}
