//go:build windows

package brave

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type winChannelSpec struct {
	id       string
	name     string
	dirName  string
	isOrigin bool
}

var winChannels = []winChannelSpec{
	{"stable", "Brave Stable", "Brave-Browser", false},
	{"beta", "Brave Beta", "Brave-Browser-Beta", false},
	{"nightly", "Brave Nightly", "Brave-Browser-Nightly", false},
	{"dev", "Brave Dev", "Brave-Browser-Dev", false},
	{"origin", "Brave Origin", "Brave-Origin", true},
	{"origin-beta", "Brave Origin Beta", "Brave-Origin-Beta", true},
	{"origin-nightly", "Brave Origin Nightly", "Brave-Origin-Nightly", true},
}

func DetectAll(userDataOverride string) []ChannelInfo {
	var found []ChannelInfo
	roots := []struct {
		dir  string
		kind string
	}{
		{os.Getenv("ProgramFiles"), "system"},
		{os.Getenv("ProgramFiles(x86)"), "system"},
		{os.Getenv("LOCALAPPDATA"), "user"},
	}

	for _, spec := range winChannels {
		var bin, kind string
		for _, r := range roots {
			if r.dir == "" {
				continue
			}
			cand := filepath.Join(r.dir, "BraveSoftware", spec.dirName, "Application", "brave.exe")
			if _, err := os.Stat(cand); err == nil {
				bin = cand
				kind = r.kind
				break
			}
		}
		ud := filepath.Join(os.Getenv("LOCALAPPDATA"), "BraveSoftware", spec.dirName, "User Data")
		if userDataOverride != "" && spec.id == "stable" {
			ud = userDataOverride
		}
		if bin == "" {
			if _, err := os.Stat(ud); err != nil {
				continue
			}
			kind = "profile-only"
		}
		ver := readVersionFromLastVersion(ud)
		if ver == "" && bin != "" {
			ver = readPEProductVersion(bin)
		}
		found = append(found, ChannelInfo{
			ID:          spec.id,
			Name:        spec.name,
			BinaryPath:  bin,
			Version:     ver,
			UserDataDir: ud,
			IsOrigin:    spec.isOrigin,
			InstallKind: kind,
		})
	}
	return found
}

func Detect(userDataOverride string) (*ChannelInfo, error) {
	all := DetectAll(userDataOverride)
	if len(all) == 0 {
		return nil, fmt.Errorf("Brave browser not found in Program Files or LocalAppData")
	}
	return &all[0], nil
}

func readVersionFromLastVersion(ud string) string {
	b, err := os.ReadFile(filepath.Join(ud, "Last Version"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readPEProductVersion(exePath string) string {
	size, err := windows.GetFileVersionInfoSize(exePath, nil)
	if err != nil || size == 0 {
		return "unknown"
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(exePath, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return "unknown"
	}
	var fixed *windows.VS_FIXEDFILEINFO
	var fixedLen uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&fixed), &fixedLen); err != nil || fixed == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d.%d.%d.%d",
		(fixed.ProductVersionMS>>16)&0xffff,
		fixed.ProductVersionMS&0xffff,
		(fixed.ProductVersionLS>>16)&0xffff,
		fixed.ProductVersionLS&0xffff,
	)
}

func IsRunning() (bool, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return false, err
	}
	for {
		exe := windows.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(exe, "brave.exe") {
			return true, nil
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return false, nil
}
