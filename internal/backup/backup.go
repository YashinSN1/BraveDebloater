package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type FileEntry struct {
	OriginalPath string `json:"original_path"`
	BackupFile   string `json:"backup_file,omitempty"`
	Existed      bool   `json:"existed"`
	Mode         uint32 `json:"mode,omitempty"`
}

type RegEntry struct {
	RootKey   string `json:"root_key"`
	SubKey    string `json:"sub_key"`
	ValueName string `json:"value_name"`
	Existed   bool   `json:"existed"`
	ValType   uint32 `json:"val_type,omitempty"`
	RawData   []byte `json:"raw_data,omitempty"`
}

type Manifest struct {
	CreatedAt string      `json:"created_at"`
	Files     []FileEntry `json:"files"`
	RegValues []RegEntry  `json:"reg_values"`
}

func DefaultDir() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "brave-setup", "backup"), nil
}

func Exists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "manifest.json"))
	return err == nil
}

func LoadManifest(dir string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("read backup manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse backup manifest: %w", err)
	}
	return &m, nil
}

func SaveManifest(dir string, m *Manifest) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	m.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o600)
}

func BackupFile(dir, origPath string) (FileEntry, error) {
	entry := FileEntry{OriginalPath: origPath}
	info, err := os.Stat(origPath)
	if os.IsNotExist(err) {
		entry.Existed = false
		return entry, nil
	}
	if err != nil {
		return entry, err
	}
	entry.Existed = true
	entry.Mode = uint32(info.Mode())

	data, err := os.ReadFile(origPath)
	if err != nil {
		return entry, err
	}
	sum := sha256.Sum256([]byte(origPath))
	relName := hex.EncodeToString(sum[:8]) + "_" + filepath.Base(origPath)
	filesDir := filepath.Join(dir, "files")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		return entry, err
	}
	if err := os.WriteFile(filepath.Join(filesDir, relName), data, 0o600); err != nil {
		return entry, err
	}
	entry.BackupFile = filepath.Join("files", relName)
	return entry, nil
}

func RestoreFiles(dir string, entries []FileEntry) error {
	for _, e := range entries {
		if !e.Existed {
			if err := os.Remove(e.OriginalPath); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove %s: %w", e.OriginalPath, err)
			}
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.BackupFile))
		if err != nil {
			return fmt.Errorf("read backup %s: %w", e.BackupFile, err)
		}
		if err := os.MkdirAll(filepath.Dir(e.OriginalPath), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(e.Mode)
		if mode == 0 {
			mode = 0o644
		}
		if err := os.WriteFile(e.OriginalPath, data, mode); err != nil {
			return fmt.Errorf("restore %s: %w", e.OriginalPath, err)
		}
	}
	return nil
}
