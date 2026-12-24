package runner

import (
	"fmt"
	"os"
	"path/filepath"

	"brave-setup/internal/backup"
	"brave-setup/internal/brave"
	"brave-setup/internal/catalog"
	"brave-setup/internal/policy"
	"brave-setup/internal/prefs"
	"brave-setup/internal/state"
)

type ApplyResult struct {
	PolicyChanges []string `json:"policy_changes"`
	PrefChanges   []string `json:"pref_changes"`
	Repaired      []string `json:"repaired"`
	BackupDir     string   `json:"backup_dir,omitempty"`
}

type VerifyReport struct {
	Channels []brave.ChannelInfo   `json:"channels"`
	Policies []policy.VerifyResult `json:"policies"`
	Prefs    []prefs.VerifyResult  `json:"prefs"`
	Manual   []catalog.ManualStep  `json:"manual"`
	Pass     int                   `json:"pass"`
	Fail     int                   `json:"fail"`
	ManualN  int                   `json:"manual_count"`
}

func Apply(cat *catalog.Catalog, st *state.State, channels []brave.ChannelInfo, profileName, backupDir string, opts policy.ApplyOptions) (*ApplyResult, error) {
	if err := st.ValidateDNS(); err != nil {
		return nil, err
	}
	if _, err := policy.ValidatePolicyFilePath(opts.PolicyFile); err != nil {
		return nil, err
	}

	hasPrefs := false
	for _, on := range st.Preferences {
		if on {
			hasPrefs = true
			break
		}
	}

	if !opts.DryRun && !policy.IsElevated() {
		return nil, fmt.Errorf("administrator/sudo privileges are required")
	}

	if !opts.DryRun {
		running, err := brave.IsRunning()
		if err != nil {
			return nil, fmt.Errorf("check running Brave processes: %w", err)
		}
		if running && hasPrefs {
			return nil, fmt.Errorf("Brave is currently running; please close Brave completely before modifying profile preferences")
		}
		if hasPrefs && len(channels) > 0 && !brave.ProfileExists(channels[0].UserDataDir, profileName) {
			return nil, brave.BootstrapProfile(channels[0].BinaryPath, channels[0].UserDataDir, profileName)
		}
	}

	res := &ApplyResult{}

	// Backup before first apply
	if !opts.DryRun && !backup.Exists(backupDir) {
		m := &backup.Manifest{}
		filesToBack := map[string]bool{}
		for _, f := range policy.PolicyFilesToBackup(cat.PolicyPaths, opts.PolicyFile) {
			filesToBack[f] = true
		}
		for _, ch := range channels {
			for _, prof := range brave.ListProfiles(ch.UserDataDir) {
				filesToBack[prefs.TargetFile(ch.UserDataDir, prof, "Preferences")] = true
			}
		}
		for f := range filesToBack {
			fe, err := backup.BackupFile(backupDir, f)
			if err != nil {
				return nil, fmt.Errorf("backup %s: %w", f, err)
			}
			m.Files = append(m.Files, fe)
		}
		regEntries, err := policy.BackupState(cat, opts)
		if err != nil {
			return nil, fmt.Errorf("backup registry: %w", err)
		}
		m.RegValues = regEntries
		if err := backup.SaveManifest(backupDir, m); err != nil {
			return nil, fmt.Errorf("save backup manifest: %w", err)
		}
		res.BackupDir = backupDir
	}

	polChanges, err := policy.ApplyState(cat, st, opts)
	if err != nil {
		return nil, err
	}
	res.PolicyChanges = polChanges

	// Repair stray scheme-wide braveShields exceptions across detected channels
	for _, ch := range channels {
		for _, prof := range brave.ListProfiles(ch.UserDataDir) {
			repaired, err := prefs.RepairShieldsExceptions(ch.UserDataDir, prof, opts.DryRun)
			if err == nil && repaired {
				res.Repaired = append(res.Repaired, filepath.Join(ch.UserDataDir, prof, "Preferences"))
			}
		}
	}

	if hasPrefs && len(channels) > 0 {
		ud := channels[0].UserDataDir
		if brave.ProfileExists(ud, profileName) {
			prefChanges, err := prefs.ApplyPreferences(ud, profileName, cat.Preferences, st.Preferences, opts.DryRun)
			if err != nil {
				return nil, err
			}
			res.PrefChanges = prefChanges
		} else if opts.DryRun {
			res.PrefChanges = append(res.PrefChanges, fmt.Sprintf("(dry-run) profile %s not yet created", filepath.Join(ud, profileName)))
		}
	}

	return res, nil
}

func Verify(cat *catalog.Catalog, st *state.State, channels []brave.ChannelInfo, profileName, policyFile string) *VerifyReport {
	rep := &VerifyReport{
		Channels: channels,
		Policies: policy.VerifyState(cat, st, policyFile),
		Manual:   cat.ManualSteps,
	}
	if len(channels) > 0 {
		rep.Prefs = prefs.VerifyPreferences(channels[0].UserDataDir, profileName, cat.Preferences, st.Preferences)
	}
	for _, p := range rep.Policies {
		switch p.Status {
		case "PASS":
			rep.Pass++
		case "FAIL":
			rep.Fail++
		case "MANUAL":
			rep.ManualN++
		}
	}
	for _, pr := range rep.Prefs {
		if pr.Status == "PASS" {
			rep.Pass++
		} else {
			rep.Fail++
		}
	}
	rep.ManualN += len(rep.Manual)
	return rep
}

func Undo(backupDir string) (int, int, error) {
	if !backup.Exists(backupDir) {
		return 0, 0, fmt.Errorf("no backup found at %s", backupDir)
	}
	if !policy.IsElevated() {
		return 0, 0, fmt.Errorf("administrator/sudo privileges are required to restore backups")
	}
	running, err := brave.IsRunning()
	if err != nil {
		return 0, 0, err
	}
	if running {
		return 0, 0, fmt.Errorf("Brave is currently running; please close Brave completely and re-run undo")
	}
	m, err := backup.LoadManifest(backupDir)
	if err != nil {
		return 0, 0, err
	}
	if err := policy.Restore(m.RegValues); err != nil {
		return 0, 0, err
	}
	if err := backup.RestoreFiles(backupDir, m.Files); err != nil {
		return 0, 0, err
	}
	return len(m.Files), len(m.RegValues), nil
}

func ReadInitialState(cat *catalog.Catalog, channels []brave.ChannelInfo, profileName, policyFile string) *state.State {
	st := policy.ReadCurrent(cat, policyFile)
	if len(channels) > 0 {
		st.Preferences = prefs.ReadCurrentState(channels[0].UserDataDir, profileName, cat.Preferences)
	}
	return st
}

func ExportToFile(st *state.State, path string) error {
	b, err := st.ExportJSON()
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
