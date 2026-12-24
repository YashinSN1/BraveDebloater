//go:build darwin

package brave

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type macChannelSpec struct {
	id       string
	name     string
	appName  string
	udName   string
	isOrigin bool
}

var macChannels = []macChannelSpec{
	{"stable", "Brave Stable", "Brave Browser.app", "Brave-Browser", false},
	{"beta", "Brave Beta", "Brave Browser Beta.app", "Brave-Browser-Beta", false},
	{"nightly", "Brave Nightly", "Brave Browser Nightly.app", "Brave-Browser-Nightly", false},
	{"dev", "Brave Dev", "Brave Browser Dev.app", "Brave-Browser-Dev", false},
}

func DetectAll(userDataOverride string) []ChannelInfo {
	var found []ChannelInfo
	home, _ := os.UserHomeDir()
	for _, spec := range macChannels {
		appPath := filepath.Join("/Applications", spec.appName)
		bin := filepath.Join(appPath, "Contents", "MacOS", strings.TrimSuffix(spec.appName, ".app"))
		if _, err := os.Stat(bin); err != nil {
			continue
		}
		ud := filepath.Join(home, "Library", "Application Support", "BraveSoftware", spec.udName)
		if userDataOverride != "" && spec.id == "stable" {
			ud = userDataOverride
		}
		ver := "unknown"
		if out, err := exec.Command("defaults", "read", filepath.Join(appPath, "Contents", "Info.plist"), "CFBundleShortVersionString").Output(); err == nil {
			ver = strings.TrimSpace(string(out))
		}
		found = append(found, ChannelInfo{
			ID:          spec.id,
			Name:        spec.name,
			BinaryPath:  bin,
			Version:     ver,
			UserDataDir: ud,
			IsOrigin:    spec.isOrigin,
			InstallKind: "app",
		})
	}
	return found
}

func Detect(userDataOverride string) (*ChannelInfo, error) {
	all := DetectAll(userDataOverride)
	if len(all) == 0 {
		return nil, fmt.Errorf("Brave browser not found in /Applications")
	}
	return &all[0], nil
}

func IsRunning() (bool, error) {
	for _, name := range []string{"Brave Browser", "Brave Browser Beta", "Brave Browser Nightly", "Brave Browser Dev"} {
		if err := exec.Command("pgrep", "-x", name).Run(); err == nil {
			return true, nil
		}
	}
	return false, nil
}
