//go:build linux

package policy

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"brave-setup/internal/backup"
	"brave-setup/internal/catalog"
	"brave-setup/internal/state"
)

func IsElevated() bool {
	return os.Geteuid() == 0
}

func ElevateSelfOnce() error {
	return ElevateWithArgs(os.Args[1:])
}

func ElevateWithArgs(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// Inside an AppImage, os.Executable() points into the user's FUSE mount
	// (/tmp/.mount_...), which root cannot access via pkexec/sudo. Invoke the
	// outer AppImage file instead when APPIMAGE is set.
	if appImage := os.Getenv("APPIMAGE"); appImage != "" {
		exe = appImage
	}

	// Place --elevated after any leading subcommand (e.g. "apply", "undo")
	// because Go's flag.FlagSet stops parsing at the first non-flag arg.
	var full []string
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		full = append(full, exe, args[0], "--elevated")
		full = append(full, args[1:]...)
	} else {
		full = append(full, exe, "--elevated")
		full = append(full, args...)
	}

	hasGUIEnv := os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	if _, err := exec.LookPath("pkexec"); err == nil && hasGUIEnv {
		cmd := exec.Command("pkexec", full...)
		return cmd.Run()
	}
	cmd := exec.Command("sudo", full...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func PolicyFilesToBackup(paths catalog.PolicyPaths, policyFile string) []string {
	if policyFile != "" {
		return []string{policyFile}
	}
	return []string{paths.LinuxManagedFile}
}

func BackupState(_ *catalog.Catalog, _ ApplyOptions) ([]backup.RegEntry, error) {
	return nil, nil
}

func Restore(_ []backup.RegEntry) error {
	return nil
}

func targetPath(cat *catalog.Catalog, policyFile string) string {
	if policyFile != "" {
		return policyFile
	}
	return cat.PolicyPaths.LinuxManagedFile
}

func ReadCurrent(cat *catalog.Catalog, policyFile string) *state.State {
	st := state.New()
	tp := targetPath(cat, policyFile)
	data, err := os.ReadFile(tp)
	if err != nil {
		return st
	}
	m := map[string]any{}
	if err := json.Unmarshal(data, &m); err != nil {
		return st
	}
	managed := cat.ManagedPolicyKeys()
	for k, v := range m {
		if !managed[k] {
			continue
		}
		if _, rej := cat.RejectedKeys[k]; rej {
			continue
		}
		if _, ret := cat.RetiredPolicies[k]; ret {
			continue
		}
		st.Policies[k] = v
	}
	PopulateDNSFromPolicies(st)
	return st
}

func ApplyState(cat *catalog.Catalog, st *state.State, opts ApplyOptions) ([]string, error) {
	tp := targetPath(cat, opts.PolicyFile)
	m := map[string]any{}
	if data, err := os.ReadFile(tp); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	want := st.EffectivePolicies()
	managed := cat.ManagedPolicyKeys()

	var changes []string
	for k := range managed {
		if _, keep := want[k]; !keep {
			if _, exists := m[k]; exists {
				changes = append(changes, fmt.Sprintf("DELETE %s: %s", tp, k))
				delete(m, k)
			}
		}
	}
	for k, v := range want {
		if _, rej := cat.RejectedKeys[k]; rej {
			continue
		}
		if cur, ok := m[k]; ok && state.ValuesEqual(cur, v) {
			continue
		}
		changes = append(changes, fmt.Sprintf("SET %s: %s = %v", tp, k, v))
		m[k] = v
	}

	if len(changes) > 0 && !opts.DryRun {
		if len(m) == 0 {
			if err := os.Remove(tp); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			return changes, nil
		}
		if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
			return nil, err
		}
		out, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(tp, append(out, '\n'), 0o644); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

func VerifyState(cat *catalog.Catalog, st *state.State, policyFile string) []VerifyResult {
	var results []VerifyResult
	tp := targetPath(cat, policyFile)
	m := map[string]any{}
	data, readErr := os.ReadFile(tp)
	if readErr == nil {
		readErr = json.Unmarshal(data, &m)
	}

	for rejKey := range cat.RejectedKeys {
		res := VerifyResult{ID: "absent_" + rejKey, Name: rejKey}
		if _, exists := m[rejKey]; exists {
			res.Status = "FAIL"
			res.Detail = "rejected policy present in managed JSON"
		} else {
			res.Status = "PASS"
			res.Detail = "confirmed absent (Section 0A)"
		}
		results = append(results, res)
	}

	for k, want := range st.EffectivePolicies() {
		res := VerifyResult{ID: k, Name: k}
		if readErr != nil {
			res.Status = "FAIL"
			res.Detail = fmt.Sprintf("cannot read %s: %v", tp, readErr)
			results = append(results, res)
			continue
		}
		got, ok := m[k]
		if !ok {
			res.Status = "FAIL"
			res.Detail = "missing from managed policy JSON"
		} else if !state.ValuesEqual(got, want) {
			res.Status = "FAIL"
			res.Detail = fmt.Sprintf("got %v, want %v", got, want)
		} else {
			res.Status = "PASS"
			res.Detail = fmt.Sprintf("%v", got)
		}
		results = append(results, res)
	}
	return results
}
