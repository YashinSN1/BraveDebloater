package prefs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"brave-setup/internal/catalog"
)

func ReadJSON(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func WriteJSONAtomic(path string, m map[string]any) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".brave-setup-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

func SetPath(root map[string]any, path []string, val any) {
	if len(path) == 0 {
		return
	}
	cur := root
	for i := 0; i < len(path)-1; i++ {
		k := path[i]
		next, ok := cur[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[k] = next
		}
		cur = next
	}
	cur[path[len(path)-1]] = val
}

func GetPath(root map[string]any, path []string) (any, bool) {
	var cur any = root
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[k]
		if !exists {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

func ValuesEqual(a, b any) bool {
	if af, ok := toFloat(a); ok {
		if bf, ok := toFloat(b); ok {
			return af == bf
		}
	}
	return reflect.DeepEqual(a, b)
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	default:
		return 0, false
	}
}

func TargetFile(userDataDir, profileName, fileType string) string {
	if fileType == "Local State" {
		return filepath.Join(userDataDir, "Local State")
	}
	return filepath.Join(userDataDir, profileName, "Preferences")
}

func ReadCurrentState(userDataDir, profileName string, items []catalog.PreferenceItem) map[string]bool {
	out := map[string]bool{}
	fp := TargetFile(userDataDir, profileName, "Preferences")
	m, err := ReadJSON(fp)
	if err != nil {
		return out
	}
	for _, item := range items {
		if cur, ok := GetPath(m, item.Path); ok && ValuesEqual(cur, item.Value) {
			out[item.ID] = true
		}
	}
	return out
}

// RepairShieldsExceptions removes stray scheme-wide ("http://*,*", "https://*,*")
// braveShields exceptions from Preferences, matching SlimBrave-Neo's repair.
func RepairShieldsExceptions(userDataDir, profileName string, dryRun bool) (bool, error) {
	fp := TargetFile(userDataDir, profileName, "Preferences")
	m, err := ReadJSON(fp)
	if err != nil {
		return false, nil
	}
	val, ok := GetPath(m, []string{"profile", "content_settings", "exceptions", "braveShields"})
	if !ok {
		return false, nil
	}
	exc, ok := val.(map[string]any)
	if !ok {
		return false, nil
	}
	changed := false
	for _, stray := range []string{"http://*,*", "https://*,*"} {
		if _, exists := exc[stray]; exists {
			delete(exc, stray)
			changed = true
		}
	}
	if changed && !dryRun {
		if err := WriteJSONAtomic(fp, m); err != nil {
			return false, err
		}
	}
	return changed, nil
}

func ApplyPreferences(userDataDir, profileName string, items []catalog.PreferenceItem, selected map[string]bool, dryRun bool) ([]string, error) {
	byFile := map[string][]catalog.PreferenceItem{}
	for _, item := range items {
		if !selected[item.ID] {
			continue
		}
		fp := TargetFile(userDataDir, profileName, item.File)
		byFile[fp] = append(byFile[fp], item)
	}

	var changes []string
	for fp, list := range byFile {
		m, err := ReadJSON(fp)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", fp, err)
		}
		modified := false
		for _, item := range list {
			cur, exists := GetPath(m, item.Path)
			if exists && ValuesEqual(cur, item.Value) {
				continue
			}
			changes = append(changes, fmt.Sprintf("%s: %v -> %v", item.ID, cur, item.Value))
			SetPath(m, item.Path, item.Value)
			modified = true
		}
		if modified && !dryRun {
			if err := WriteJSONAtomic(fp, m); err != nil {
				return nil, fmt.Errorf("write %s: %w", fp, err)
			}
		}
	}
	return changes, nil
}

type VerifyResult struct {
	ID     string `json:"id"`
	Status string `json:"status"` // "PASS" or "FAIL"
	Detail string `json:"detail"`
}

func VerifyPreferences(userDataDir, profileName string, items []catalog.PreferenceItem, selected map[string]bool) []VerifyResult {
	cache := map[string]map[string]any{}
	errs := map[string]error{}
	var results []VerifyResult

	for _, item := range items {
		if !selected[item.ID] {
			continue
		}
		fp := TargetFile(userDataDir, profileName, item.File)
		if _, loaded := cache[fp]; !loaded && errs[fp] == nil {
			m, err := ReadJSON(fp)
			if err != nil {
				errs[fp] = err
			} else {
				cache[fp] = m
			}
		}
		if err := errs[fp]; err != nil {
			results = append(results, VerifyResult{ID: item.ID, Status: "FAIL", Detail: err.Error()})
			continue
		}
		cur, exists := GetPath(cache[fp], item.Path)
		if !exists {
			results = append(results, VerifyResult{ID: item.ID, Status: "FAIL", Detail: fmt.Sprintf("missing key (expected %v)", item.Value)})
			continue
		}
		if !ValuesEqual(cur, item.Value) {
			results = append(results, VerifyResult{ID: item.ID, Status: "FAIL", Detail: fmt.Sprintf("got %v, want %v", cur, item.Value)})
			continue
		}
		results = append(results, VerifyResult{ID: item.ID, Status: "PASS", Detail: item.Description})
	}
	return results
}
