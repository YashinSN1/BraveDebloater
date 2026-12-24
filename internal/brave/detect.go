package brave

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type ChannelInfo struct {
	ID          string `json:"id"`          // "stable", "beta", "nightly", "dev", "origin"
	Name        string `json:"name"`        // e.g. "Brave Stable", "Brave Origin"
	BinaryPath  string `json:"binary_path"`
	Version     string `json:"version"`
	UserDataDir string `json:"user_data_dir"`
	IsOrigin    bool   `json:"is_origin"`
	InstallKind string `json:"install_kind"` // "system", "user", "flatpak", "snap", "app"
}

type Info = ChannelInfo

func OnlyOriginInstalled(channels []ChannelInfo) bool {
	if len(channels) == 0 {
		return false
	}
	for _, c := range channels {
		if !c.IsOrigin {
			return false
		}
	}
	return true
}

func ProfileExists(userDataDir, profileName string) bool {
	if userDataDir == "" {
		return false
	}
	prefPath := filepath.Join(userDataDir, profileName, "Preferences")
	_, err := os.Stat(prefPath)
	return err == nil
}

func ListProfiles(userDataDir string) []string {
	if userDataDir == "" {
		return nil
	}
	var out []string
	if ProfileExists(userDataDir, "Default") {
		out = append(out, "Default")
	}
	entries, err := os.ReadDir(userDataDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if len(name) > 8 && name[:8] == "Profile " && ProfileExists(userDataDir, name) {
			out = append(out, name)
		}
	}
	return out
}

func BootstrapProfile(binaryPath, userDataDir, profileName string) error {
	cmd := exec.Command(binaryPath, "--no-first-run", "--no-default-browser-check")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch Brave to create initial profile: %w", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ProfileExists(userDataDir, profileName) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !ProfileExists(userDataDir, profileName) {
		return fmt.Errorf("launched Brave, but %s was not created within 20s; please close Brave and re-run", filepath.Join(userDataDir, profileName, "Preferences"))
	}
	return fmt.Errorf("initial Brave profile has been created at %s; please close Brave and re-run brave-setup", filepath.Join(userDataDir, profileName))
}
