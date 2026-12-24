package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"brave-setup/data"
	"brave-setup/internal/backup"
	"brave-setup/internal/catalog"
	"brave-setup/internal/prefs"
	"brave-setup/internal/state"
)

func TestCatalogAndPresets(t *testing.T) {
	cat, err := catalog.Load(data.FS, "")
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	if len(cat.Presets) != 7 {
		t.Fatalf("expected 7 presets, got %d", len(cat.Presets))
	}
	// Section 0A: DefaultBraveRemember1PStorageSetting must never appear in catalog policies or any preset
	for _, p := range cat.Policies {
		if p.Key == "DefaultBraveRemember1PStorageSetting" {
			t.Fatalf("DefaultBraveRemember1PStorageSetting must not be in catalog policies")
		}
	}
	for _, pr := range cat.Presets {
		if _, ok := pr.Features["DefaultBraveRemember1PStorageSetting"]; ok {
			t.Fatalf("preset %s must not contain DefaultBraveRemember1PStorageSetting", pr.Name)
		}
	}
	// My Setup must set Speedreader off and RestoreOnStartup=1 and Proton Pass
	ms := cat.FindPreset("My Setup")
	if ms == nil {
		t.Fatal("My Setup preset missing")
	}
	if ms.Features["BraveSpeedreaderEnabled"] != false {
		t.Fatalf("My Setup must set BraveSpeedreaderEnabled=false, got %v", ms.Features["BraveSpeedreaderEnabled"])
	}
	if !state.ValuesEqual(ms.Features["RestoreOnStartup"], 1) {
		t.Fatalf("My Setup must set RestoreOnStartup=1, got %v", ms.Features["RestoreOnStartup"])
	}
	if _, hasBlock := ms.Features["ExtensionInstallBlocklist"]; hasBlock {
		t.Fatal("My Setup must not block all extensions (conflicts with Proton Pass)")
	}
}

func TestExclusionsAndMySetupConflicts(t *testing.T) {
	cat, err := catalog.Load(data.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	st := state.New()
	if _, err := st.LoadPreset(cat, cat.FindPreset("My Setup"), false); err != nil {
		t.Fatal(err)
	}
	// Blocked in My Setup
	for _, id := range []string{"chromevariations_1", "incognitomodeavailability_2", "extensioninstallblocklist"} {
		item := cat.FindPolicyByID(id)
		if item == nil {
			t.Fatalf("missing policy item %s", id)
		}
		if _, err := st.TogglePolicy(cat, item); err == nil {
			t.Fatalf("expected %s to be blocked in My Setup", id)
		}
	}
	// Mutual exclusion: ChromeVariations 1 vs 2 outside My Setup
	st.Reset()
	v1 := cat.FindPolicyByID("chromevariations_1")
	v2 := cat.FindPolicyByID("chromevariations_2")
	if _, err := st.TogglePolicy(cat, v1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.TogglePolicy(cat, v2); err != nil {
		t.Fatal(err)
	}
	if !state.ValuesEqual(st.Policies["ChromeVariations"], 2) {
		t.Fatalf("expected ChromeVariations=2 after toggling v2, got %v", st.Policies["ChromeVariations"])
	}
	// DNS validation: secure/custom without template must fail
	st.DnsMode = "secure"
	st.DnsTemplates = ""
	if err := st.ValidateDNS(); err == nil {
		t.Fatal("expected secure DNS without template to fail")
	}
}

func TestImportExportRoundTripAndUTF16(t *testing.T) {
	cat, err := catalog.Load(data.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	st := state.New()
	if _, err := st.LoadPreset(cat, cat.FindPreset("My Setup"), false); err != nil {
		t.Fatal(err)
	}
	exported, err := st.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}

	// Encode as UTF-16LE with BOM (like SlimBrave.ps1) + inject DefaultBraveRemember1PStorageSetting
	injected := bytes.Replace(exported, []byte(`"Features": {`), []byte(`"Features": { "DefaultBraveRemember1PStorageSetting": 2,`), 1)
	u16 := utf16.Encode([]rune(string(injected)))
	buf := []byte{0xFF, 0xFE}
	for _, r := range u16 {
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], r)
		buf = append(buf, b[:]...)
	}

	st2 := state.New()
	skipped, _, err := st2.ImportJSON(cat, buf)
	if err != nil {
		t.Fatalf("ImportJSON UTF-16LE failed: %v", err)
	}
	if _, ok := st2.Policies["DefaultBraveRemember1PStorageSetting"]; ok {
		t.Fatal("DefaultBraveRemember1PStorageSetting must be rejected on import")
	}
	if len(skipped) == 0 {
		t.Fatal("expected DefaultBraveRemember1PStorageSetting to appear in skipped list")
	}
	if !state.ValuesEqual(st2.Policies["RestoreOnStartup"], 1) {
		t.Fatalf("round-trip lost RestoreOnStartup=1")
	}
}

func TestDryRunIdempotencyRepairResetAndUndo(t *testing.T) {
	cat, err := catalog.Load(data.FS, "")
	if err != nil {
		t.Fatal(err)
	}
	st := state.New()
	if _, err := st.LoadPreset(cat, cat.FindPreset("My Setup"), false); err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	ud := filepath.Join(tmp, "UserData")
	prof := filepath.Join(ud, "Default")
	if err := os.MkdirAll(prof, 0o755); err != nil {
		t.Fatal(err)
	}

	origPrefs := []byte(`{"custom":"keep","profile":{"content_settings":{"exceptions":{"braveShields":{"http://*,*":{"setting":2},"https://*,*":{"setting":2}}}}}}`)
	prefPath := filepath.Join(prof, "Preferences")
	if err := os.WriteFile(prefPath, origPrefs, 0o600); err != nil {
		t.Fatal(err)
	}

	// Dry-run leaves file untouched
	dc, err := prefs.ApplyPreferences(ud, "Default", cat.Preferences, st.Preferences, true)
	if err != nil || len(dc) == 0 {
		t.Fatalf("dry-run failed: %v (changes=%d)", err, len(dc))
	}
	afterDry, _ := os.ReadFile(prefPath)
	if !bytes.Equal(origPrefs, afterDry) {
		t.Fatal("dry-run modified Preferences")
	}

	// Backup
	bdir := filepath.Join(tmp, "backup")
	fe, err := backup.BackupFile(bdir, prefPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := backup.SaveManifest(bdir, &backup.Manifest{Files: []backup.FileEntry{fe}}); err != nil {
		t.Fatal(err)
	}

	// Repair stray braveShields exceptions
	rep, err := prefs.RepairShieldsExceptions(ud, "Default", false)
	if err != nil || !rep {
		t.Fatalf("expected RepairShieldsExceptions to clean stray entries, rep=%v err=%v", rep, err)
	}

	// Apply + idempotency
	c1, err := prefs.ApplyPreferences(ud, "Default", cat.Preferences, st.Preferences, false)
	if err != nil || len(c1) == 0 {
		t.Fatalf("first apply failed: %v", err)
	}
	c2, err := prefs.ApplyPreferences(ud, "Default", cat.Preferences, st.Preferences, false)
	if err != nil || len(c2) != 0 {
		t.Fatalf("second apply not idempotent: %d changes, err=%v", len(c2), err)
	}

	// Reset staged state
	st.Reset()
	if len(st.Policies) != 0 || len(st.Preferences) != 0 {
		t.Fatal("Reset did not clear state")
	}

	// Undo restores exact original bytes
	m, err := backup.LoadManifest(bdir)
	if err != nil {
		t.Fatal(err)
	}
	if err := backup.RestoreFiles(bdir, m.Files); err != nil {
		t.Fatal(err)
	}
	restored, _ := os.ReadFile(prefPath)
	if !bytes.Equal(origPrefs, restored) {
		t.Fatalf("undo did not restore exact bytes")
	}
}
