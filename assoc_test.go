package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssociationEntries(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "Wenshu.exe")
	entries, err := associationEntries(exePath, ScopeMachine, filepath.Join(dir, "pdf-file.ico"))
	if err != nil {
		t.Fatal(err)
	}
	find := func(key, name string) *assocEntry {
		for i := range entries {
			if entries[i].Key == key && entries[i].Name == name {
				return &entries[i]
			}
		}
		return nil
	}
	caps := `HKLM\Software\Wenshu\Capabilities`
	if e := find(caps, "ApplicationName"); e == nil || e.Value != "文疏" {
		t.Fatalf("ApplicationName entry = %+v", e)
	}
	if e := find(caps, "ApplicationDescription"); e == nil || e.Value == "" {
		t.Fatalf("ApplicationDescription entry = %+v", e)
	}
	if e := find(caps, "ApplicationIcon"); e == nil || e.Value != exePath+",0" {
		t.Fatalf("ApplicationIcon entry = %+v", e)
	}
	if e := find(caps+`\FileAssociations`, ".pdf"); e == nil || e.Value != "Wenshu.pdf" {
		t.Fatalf("FileAssociations entry = %+v", e)
	}
	for _, entry := range entries {
		if entry.Key == caps+`\ApplicationName` || entry.Key == caps+`\ApplicationIcon` || entry.Key == caps+`\FileAssociations\.pdf` {
			t.Fatalf("capability values must not be keys: %+v", entry)
		}
	}
	// No icon file: falls back to the exe icon.
	if e := find(`HKLM\Software\Classes\Wenshu.pdf\DefaultIcon`, ""); e == nil || e.Value != exePath+",0" {
		t.Fatalf("fallback icon = %+v", e)
	}
	// With the shipped icon present, documents use the dedicated icon.
	ico := filepath.Join(dir, "pdf-file.ico")
	if err := os.WriteFile(ico, []byte("ico"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, _ = associationEntries(exePath, ScopeUser, ico)
	for _, entry := range entries {
		if entry.Key == `HKCU\Software\Classes\Wenshu.pdf\DefaultIcon` && entry.Value != ico+",0" {
			t.Fatalf("pdf icon = %q", entry.Value)
		}
		if entry.Key == `HKCU\Software\Classes\Applications\Wenshu.exe\DefaultIcon` && entry.Value != exePath+",0" {
			t.Fatalf("app icon = %q", entry.Value)
		}
	}
}

func TestLegacyAssociationKeys(t *testing.T) {
	keys, err := legacyAssociationKeys(ScopeMachine)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`HKLM\Software\Wenshu\Capabilities\ApplicationName`,
		`HKLM\Software\Wenshu\Capabilities\ApplicationDescription`,
		`HKLM\Software\Wenshu\Capabilities\ApplicationIcon`,
		`HKLM\Software\Wenshu\Capabilities\FileAssociations\.pdf`,
		`HKLM\Software\Classes\Applications\Wenshu.exe\SupportedTypes\.pdf`,
		`HKLM\Software\Classes\PaperReader.pdf`,
		`HKLM\Software\Classes\PaperReader.pdf\DefaultIcon`,
		`HKLM\Software\Classes\PaperReader.pdf\shell\open\command`,
		`HKLM\Software\Classes\Applications\PaperReader.exe`,
		`HKLM\Software\Classes\Applications\PaperReader.exe\FriendlyAppName`,
		`HKLM\Software\Classes\Applications\PaperReader.exe\DefaultIcon`,
		`HKLM\Software\Classes\Applications\PaperReader.exe\shell\open\command`,
		`HKLM\Software\Classes\Applications\PaperReader.exe\SupportedTypes`,
		`HKLM\Software\PaperReader`,
	}
	if len(keys) != len(want) {
		t.Fatalf("keys = %v", keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Errorf("key[%d] = %q, want %q", i, keys[i], want[i])
		}
	}
}

func TestAssociationPowerShellScript(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "Wenshu.exe")
	script := associationPowerShellScript(exePath, ScopeMachine, "register")
	for _, want := range []string{
		"Set-ItemProperty",
		`-Value '"` + exePath + `" "%1"'`,
		"oldCommon",
		"SpecialFolder]::StartMenu",
		"'文疏.lnk'",
		"-Name '纸间'",
		"'纸间.lnk'",
		"-Name 'ApplicationName' -Value '文疏'",
		"if (-not (Test-Path -Path $key)) { New-Item -Path $key -Force | Out-Null }",
		"SHChangeNotify",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
	if strings.Contains(script, `& $reg add 'HKLM\Software\Classes\Wenshu.pdf\shell\open\command'`) {
		t.Error("string values must not be written through reg.exe /d")
	}
	keys, _ := legacyAssociationKeys(ScopeMachine)
	for _, key := range keys {
		providerPath := "HKLM:\\" + strings.TrimPrefix(key, `HKLM\`)
		want := "Remove-Item -Path '" + providerPath + "' -Recurse -Force -ErrorAction SilentlyContinue"
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q", want)
		}
	}
	removeScript := associationPowerShellScript(exePath, ScopeMachine, "remove")
	for _, want := range []string{
		`Remove-Item -Path 'HKLM:\Software\Classes\Wenshu.pdf'`,
		"Remove-ItemProperty",
		"CommonStartMenu",
		"'文疏.lnk'",
	} {
		if !strings.Contains(removeScript, want) {
			t.Errorf("remove script missing %q", want)
		}
	}
	// Single quotes in paths are doubled for PowerShell.
	quoted := associationPowerShellScript(`C:\O'Brien\Wenshu.exe`, ScopeUser, "register")
	if !strings.Contains(quoted, `C:\O''Brien\Wenshu.exe`) {
		t.Error("single quote was not escaped")
	}
}
