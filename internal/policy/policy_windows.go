//go:build windows

package policy

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"brave-setup/internal/backup"
	"brave-setup/internal/catalog"
	"brave-setup/internal/state"
)

func IsElevated() bool {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}

func ElevateSelfOnce() error {
	return ElevateWithArgs(os.Args[1:])
}

func ElevateWithArgs(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	quoted := make([]string, 0, len(args)+1)
	quoted = append(quoted, "--elevated")
	for _, a := range args {
		if strings.ContainsAny(a, " \t\"") {
			quoted = append(quoted, `"`+strings.ReplaceAll(a, `"`, `\"`)+`"`)
		} else {
			quoted = append(quoted, a)
		}
	}
	verbPtr, _ := syscall.UTF16PtrFromString("runas")
	exePtr, _ := syscall.UTF16PtrFromString(exe)
	argPtr, _ := syscall.UTF16PtrFromString(strings.Join(quoted, " "))
	cwd, _ := os.Getwd()
	cwdPtr, _ := syscall.UTF16PtrFromString(cwd)

	type shellExecuteInfo struct {
		cbSize       uint32
		fMask        uint32
		hwnd         uintptr
		lpVerb       *uint16
		lpFile       *uint16
		lpParameters *uint16
		lpDirectory  *uint16
		nShow        int32
		hInstApp     uintptr
		lpIDList     uintptr
		lpClass      *uint16
		hkeyClass    uintptr
		dwHotKey     uint32
		hIcon        uintptr
		hProcess     windows.Handle
	}
	const seeMaskNoCloseProcess = 0x00000040
	sei := shellExecuteInfo{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:        seeMaskNoCloseProcess,
		lpVerb:       verbPtr,
		lpFile:       exePtr,
		lpParameters: argPtr,
		lpDirectory:  cwdPtr,
		nShow:        1,
	}
	r1, _, callErr := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&sei)))
	if r1 == 0 {
		return fmt.Errorf("UAC elevation cancelled or failed: %v", callErr)
	}
	if sei.hProcess != 0 {
		defer windows.CloseHandle(sei.hProcess)
		_, _ = windows.WaitForSingleObject(sei.hProcess, windows.INFINITE)
		var exitCode uint32
		if err := windows.GetExitCodeProcess(sei.hProcess, &exitCode); err == nil && exitCode != 0 {
			return fmt.Errorf("elevated process exited with code %d (ensure Brave is closed)", exitCode)
		}
	}
	return nil
}

func PolicyFilesToBackup(_ catalog.PolicyPaths, _ string) []string {
	return nil
}

func ReadCurrent(cat *catalog.Catalog, _ string) *state.State {
	st := state.New()
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, cat.PolicyPaths.WindowsRegistryKey, registry.QUERY_VALUE)
	if err != nil {
		return st
	}
	defer k.Close()

	managed := cat.ManagedPolicyKeys()
	typesByKey := map[string]string{
		"DnsOverHttpsMode":      "string",
		"DnsOverHttpsTemplates": "string",
	}
	for _, p := range cat.Policies {
		typesByKey[p.Key] = p.ValueType
	}

	for key := range managed {
		if _, isRetired := cat.RetiredPolicies[key]; isRetired {
			continue
		}
		vt := typesByKey[key]
		switch vt {
		case "bool":
			if v, _, err := k.GetIntegerValue(key); err == nil {
				st.Policies[key] = v != 0
			}
		case "int":
			if v, _, err := k.GetIntegerValue(key); err == nil {
				st.Policies[key] = int(v)
			}
		case "string":
			if v, _, err := k.GetStringValue(key); err == nil {
				st.Policies[key] = v
			}
		case "string_list":
			if sl := readStringList(cat.PolicyPaths.WindowsRegistryKey + `\` + key); len(sl) > 0 {
				st.Policies[key] = sl
			}
		}
	}
	PopulateDNSFromPolicies(st)
	return st
}

func BackupState(cat *catalog.Catalog, _ ApplyOptions) ([]backup.RegEntry, error) {
	var entries []backup.RegEntry
	baseKey := cat.PolicyPaths.WindowsRegistryKey
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, baseKey, registry.QUERY_VALUE)
	keyExists := err == nil
	if keyExists {
		defer k.Close()
	}

	seen := map[string]bool{}
	for key := range cat.ManagedPolicyKeys() {
		if seen[key] {
			continue
		}
		seen[key] = true

		isList := false
		for _, p := range cat.Policies {
			if p.Key == key && p.ValueType == "string_list" {
				isList = true
				break
			}
		}
		if isList {
			subPath := baseKey + `\` + key
			sk, err := registry.OpenKey(registry.LOCAL_MACHINE, subPath, registry.QUERY_VALUE)
			if err != nil {
				entries = append(entries, backup.RegEntry{RootKey: "HKLM", SubKey: subPath, ValueName: "*", Existed: false})
				continue
			}
			names, _ := sk.ReadValueNames(-1)
			for _, n := range names {
				buf := make([]byte, 4096)
				nBytes, valType, err := sk.GetValue(n, buf)
				if err == nil {
					entries = append(entries, backup.RegEntry{
						RootKey: "HKLM", SubKey: subPath, ValueName: n,
						Existed: true, ValType: valType, RawData: append([]byte(nil), buf[:nBytes]...),
					})
				}
			}
			if len(names) == 0 {
				entries = append(entries, backup.RegEntry{RootKey: "HKLM", SubKey: subPath, ValueName: "*", Existed: true})
			}
			sk.Close()
			continue
		}

		e := backup.RegEntry{RootKey: "HKLM", SubKey: baseKey, ValueName: key}
		if keyExists {
			buf := make([]byte, 4096)
			nBytes, valType, err := k.GetValue(key, buf)
			if err == nil {
				e.Existed = true
				e.ValType = valType
				e.RawData = append([]byte(nil), buf[:nBytes]...)
			}
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func Restore(entries []backup.RegEntry) error {
	for _, e := range entries {
		if e.ValueName == "*" {
			if !e.Existed {
				_ = registry.DeleteKey(registry.LOCAL_MACHINE, e.SubKey)
			}
			continue
		}
		if !e.Existed {
			k, err := registry.OpenKey(registry.LOCAL_MACHINE, e.SubKey, registry.SET_VALUE)
			if err == nil {
				_ = k.DeleteValue(e.ValueName)
				k.Close()
			}
			continue
		}
		k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, e.SubKey, registry.SET_VALUE)
		if err != nil {
			return fmt.Errorf("open %s: %w", e.SubKey, err)
		}
		if err := setRawRegValue(k, e.ValueName, e.ValType, e.RawData); err != nil {
			k.Close()
			return fmt.Errorf("restore %s\\%s: %w", e.SubKey, e.ValueName, err)
		}
		k.Close()
	}
	return nil
}

func setRawRegValue(k registry.Key, name string, valType uint32, raw []byte) error {
	switch valType {
	case registry.DWORD:
		if len(raw) >= 4 {
			v := uint32(raw[0]) | uint32(raw[1])<<8 | uint32(raw[2])<<16 | uint32(raw[3])<<24
			return k.SetDWordValue(name, v)
		}
	case registry.SZ:
		u16 := make([]uint16, len(raw)/2)
		for i := range u16 {
			u16[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
		}
		return k.SetStringValue(name, windows.UTF16ToString(u16))
	}
	return k.SetBinaryValue(name, raw)
}

func ApplyState(cat *catalog.Catalog, st *state.State, opts ApplyOptions) ([]string, error) {
	baseKey := cat.PolicyPaths.WindowsRegistryKey
	want := st.EffectivePolicies()
	managed := cat.ManagedPolicyKeys()

	typesByKey := map[string]string{
		"DnsOverHttpsMode":      "string",
		"DnsOverHttpsTemplates": "string",
	}
	for _, p := range cat.Policies {
		typesByKey[p.Key] = p.ValueType
	}

	var k registry.Key
	if !opts.DryRun {
		var err error
		k, _, err = registry.CreateKey(registry.LOCAL_MACHINE, baseKey, registry.SET_VALUE|registry.QUERY_VALUE)
		if err != nil {
			return nil, fmt.Errorf("open HKLM\\%s: %w", baseKey, err)
		}
		defer k.Close()
	} else {
		var err error
		k, err = registry.OpenKey(registry.LOCAL_MACHINE, baseKey, registry.QUERY_VALUE)
		if err == nil {
			defer k.Close()
		}
	}

	var changes []string

	// 1. Delete any managed or retired key not in want
	for key := range managed {
		if _, keep := want[key]; keep {
			continue
		}
		vt := typesByKey[key]
		if vt == "string_list" {
			subPath := baseKey + `\` + key
			if existing := readStringList(subPath); len(existing) > 0 {
				changes = append(changes, fmt.Sprintf("DELETE HKLM\\%s", subPath))
				if !opts.DryRun {
					_ = registry.DeleteKey(registry.LOCAL_MACHINE, subPath)
				}
			}
			continue
		}
		if k != 0 {
			if _, _, err := k.GetValue(key, nil); err == nil {
				changes = append(changes, fmt.Sprintf("DELETE HKLM\\%s\\%s", baseKey, key))
				if !opts.DryRun {
					_ = k.DeleteValue(key)
				}
			}
		}
	}

	// 2. Write active policies
	for key, val := range want {
		if _, rej := cat.RejectedKeys[key]; rej {
			continue
		}
		vt := typesByKey[key]
		switch vt {
		case "bool", "int":
			dw, ok := toUint32(val)
			if !ok {
				continue
			}
			if k != 0 {
				if cur, _, err := k.GetIntegerValue(key); err == nil && uint32(cur) == dw {
					continue
				}
			}
			changes = append(changes, fmt.Sprintf("SET HKLM\\%s\\%s = %d", baseKey, key, dw))
			if !opts.DryRun {
				if err := k.SetDWordValue(key, dw); err != nil {
					return nil, fmt.Errorf("set %s: %w", key, err)
				}
			}
		case "string":
			s := fmt.Sprint(val)
			if k != 0 {
				if cur, _, err := k.GetStringValue(key); err == nil && cur == s {
					continue
				}
			}
			changes = append(changes, fmt.Sprintf("SET HKLM\\%s\\%s = %q", baseKey, key, s))
			if !opts.DryRun {
				if err := k.SetStringValue(key, s); err != nil {
					return nil, fmt.Errorf("set %s: %w", key, err)
				}
			}
		case "string_list":
			sl := toStringList(val)
			subPath := baseKey + `\` + key
			existing := readStringList(subPath)
			if equalUnordered(existing, sl) {
				continue
			}
			changes = append(changes, fmt.Sprintf("SET HKLM\\%s = %v", subPath, sl))
			if !opts.DryRun {
				_ = registry.DeleteKey(registry.LOCAL_MACHINE, subPath)
				sk, _, err := registry.CreateKey(registry.LOCAL_MACHINE, subPath, registry.SET_VALUE)
				if err != nil {
					return nil, fmt.Errorf("create %s: %w", subPath, err)
				}
				for idx, item := range sl {
					if err := sk.SetStringValue(strconv.Itoa(idx+1), item); err != nil {
						sk.Close()
						return nil, err
					}
				}
				sk.Close()
			}
		}
	}

	// 3. Clean user-scope (HKCU) copies of managed keys
	if !opts.DryRun {
		if hkcu, err := registry.OpenKey(registry.CURRENT_USER, baseKey, registry.SET_VALUE|registry.QUERY_VALUE); err == nil {
			for key := range managed {
				_ = hkcu.DeleteValue(key)
			}
			hkcu.Close()
		}
	}

	return changes, nil
}

func VerifyState(cat *catalog.Catalog, st *state.State, _ string) []VerifyResult {
	var results []VerifyResult
	baseKey := cat.PolicyPaths.WindowsRegistryKey
	want := st.EffectivePolicies()

	k, keyErr := registry.OpenKey(registry.LOCAL_MACHINE, baseKey, registry.QUERY_VALUE)
	if keyErr == nil {
		defer k.Close()
	}

	// Explicitly verify rejected keys (DefaultBraveRemember1PStorageSetting) are absent
	for rejKey := range cat.RejectedKeys {
		res := VerifyResult{ID: "absent_" + rejKey, Name: rejKey}
		if k != 0 {
			if _, _, err := k.GetValue(rejKey, nil); err == nil {
				res.Status = "FAIL"
				res.Detail = "rejected policy still present in registry"
				results = append(results, res)
				continue
			}
		}
		res.Status = "PASS"
		res.Detail = "confirmed absent (Section 0A)"
		results = append(results, res)
	}

	for key, val := range want {
		res := VerifyResult{ID: key, Name: key}
		var vt, warn string
		for _, p := range cat.Policies {
			if p.Key == key {
				vt = p.ValueType
				warn = p.Warning
				break
			}
		}
		if vt == "" {
			vt = "string"
		}
		res.Warning = warn

		if vt == "string_list" {
			wantList := toStringList(val)
			got := readStringList(baseKey + `\` + key)
			if equalUnordered(got, wantList) {
				res.Status = "PASS"
				res.Detail = fmt.Sprintf("%v", got)
			} else {
				res.Status = "FAIL"
				res.Detail = fmt.Sprintf("got %v, want %v", got, wantList)
			}
			results = append(results, res)
			continue
		}
		if keyErr != nil {
			res.Status = "FAIL"
			res.Detail = fmt.Sprintf("cannot open HKLM\\%s: %v", baseKey, keyErr)
			results = append(results, res)
			continue
		}
		switch vt {
		case "bool", "int":
			dw, _ := toUint32(val)
			got, _, err := k.GetIntegerValue(key)
			if err != nil {
				res.Status = "FAIL"
				res.Detail = fmt.Sprintf("missing (%v)", err)
			} else if uint32(got) != dw {
				res.Status = "FAIL"
				res.Detail = fmt.Sprintf("got %d, want %d", got, dw)
			} else {
				res.Status = "PASS"
				res.Detail = fmt.Sprintf("%d", got)
			}
		case "string":
			wantStr := fmt.Sprint(val)
			got, _, err := k.GetStringValue(key)
			if err != nil {
				res.Status = "FAIL"
				res.Detail = fmt.Sprintf("missing (%v)", err)
			} else if got != wantStr {
				res.Status = "FAIL"
				res.Detail = fmt.Sprintf("got %q, want %q", got, wantStr)
			} else {
				res.Status = "PASS"
				res.Detail = fmt.Sprintf("%q", got)
			}
		}
		results = append(results, res)
	}
	return results
}

func readStringList(subPath string) []string {
	sk, err := registry.OpenKey(registry.LOCAL_MACHINE, subPath, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer sk.Close()
	names, err := sk.ReadValueNames(-1)
	if err != nil {
		return nil
	}
	var out []string
	for _, n := range names {
		if v, _, err := sk.GetStringValue(n); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func toUint32(v any) (uint32, bool) {
	switch n := v.(type) {
	case bool:
		if n {
			return 1, true
		}
		return 0, true
	case int:
		return uint32(n), true
	case float64:
		return uint32(n), true
	case uint32:
		return n, true
	default:
		return 0, false
	}
}

func toStringList(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			out = append(out, fmt.Sprint(item))
		}
		return out
	default:
		return nil
	}
}

func equalUnordered(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]int{}
	for _, x := range a {
		m[x]++
	}
	for _, y := range b {
		if m[y] == 0 {
			return false
		}
		m[y]--
	}
	return true
}
