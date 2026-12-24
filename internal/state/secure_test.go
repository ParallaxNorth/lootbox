package state

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEncryptDecryptAndSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "lootbox.json")
	t.Setenv("LOOTBOX_STATE", statePath)
	t.Setenv("LOOTBOX_ENV_FILE", "")
	t.Setenv("LOOTBOX_PASSPHRASE", "correct horse battery staple")
	t.Setenv("LOOTBOX_PASSPHRASE_FILE", "")

	s := Default()
	if _, err := s.AddHost("10.10.10.10", "", "initial", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCredential("alice", "supersecret", "", "", "share", false); err != nil {
		t.Fatal(err)
	}
	if err := Save(s, statePath); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("supersecret")) {
		t.Fatalf("expected plaintext state before encryption")
	}

	if err := Encrypt(s, statePath); err != nil {
		t.Fatal(err)
	}
	if !s.Encrypted() {
		t.Fatalf("state should report encrypted")
	}
	raw, err = os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"supersecret", "10.10.10.10", `"hosts"`, "alice"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("encrypted file leaks %q: %s", secret, raw)
		}
	}
	if !bytes.Contains(raw, []byte(encryptedFormat)) {
		t.Fatalf("expected encrypted envelope format marker: %s", raw)
	}
	if err := Encrypt(s, statePath); err == nil || !strings.Contains(err.Error(), "already encrypted") {
		t.Fatalf("expected already encrypted error, got %v", err)
	}

	loaded, err := Load(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Encrypted() || len(loaded.Hosts) != 1 || loaded.Credentials[0].Password != "supersecret" {
		t.Fatalf("unexpected decrypted state: %+v", loaded)
	}

	// Saving a loaded encrypted state must keep it encrypted.
	if _, err := loaded.AddHost("10.10.10.25", "", "pivot", false); err != nil {
		t.Fatal(err)
	}
	if err := Save(loaded, statePath); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(statePath)
	if bytes.Contains(raw, []byte("10.10.10.25")) || !bytes.Contains(raw, []byte(encryptedFormat)) {
		t.Fatalf("save did not preserve encryption: %s", raw)
	}

	// Wrong passphrase fails cleanly.
	t.Setenv("LOOTBOX_PASSPHRASE", "wrong passphrase")
	if _, err := Load(statePath); err == nil || !strings.Contains(err.Error(), "wrong passphrase") {
		t.Fatalf("expected wrong passphrase error, got %v", err)
	}

	// Passphrase file works and trims trailing newlines.
	passFile := filepath.Join(dir, "passphrase")
	if err := os.WriteFile(passFile, []byte("correct horse battery staple\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOOTBOX_PASSPHRASE", "")
	t.Setenv("LOOTBOX_PASSPHRASE_FILE", passFile)
	loaded2, err := Load(statePath)
	if err != nil {
		t.Fatalf("passphrase file load failed: %v", err)
	}
	if len(loaded2.Hosts) != 2 {
		t.Fatalf("unexpected hosts: %+v", loaded2.Hosts)
	}
	if err := Decrypt(loaded2, statePath); err != nil {
		t.Fatal(err)
	}
	if loaded2.Encrypted() {
		t.Fatalf("state should no longer be encrypted")
	}
	raw, _ = os.ReadFile(statePath)
	if !bytes.Contains(raw, []byte("10.10.10.25")) {
		t.Fatalf("decrypted file should contain plaintext state: %s", raw)
	}
	if err := Decrypt(loaded2, statePath); err == nil || !strings.Contains(err.Error(), "not encrypted") {
		t.Fatalf("expected not encrypted error, got %v", err)
	}
}

func TestDeactivateKeepsEntriesAndRemovesEnvFile(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "lootbox.json")
	t.Setenv("LOOTBOX_STATE", statePath)
	t.Setenv("LOOTBOX_ENV_FILE", "")

	s := Default()
	s.AddHost("10.10.10.10", "", "note", false)
	s.AddHost("", "corp.local", "", false)
	s.AddCredential("alice", "s3cret", "", "", "", false)
	s.SetLHost("10.10.14.20")
	s.SetLPort("4444")
	if err := Save(s, statePath); err != nil {
		t.Fatal(err)
	}
	envPath := EnvFilePath(statePath)
	if _, err := os.Stat(envPath); err != nil {
		t.Fatalf("env file should exist before deactivate: %v", err)
	}
	if !s.HasActiveEnv() {
		t.Fatalf("expected active env before deactivate")
	}

	if err := Deactivate(s, statePath); err != nil {
		t.Fatal(err)
	}
	if s.HasActiveEnv() || len(s.Hosts) != 2 || len(s.Credentials) != 1 {
		t.Fatalf("deactivate should clear active values and keep entries: %+v", s)
	}
	if s.LHost != "" || s.LPort != "" {
		t.Fatalf("deactivate should clear LHOST/LPORT")
	}
	if _, err := os.Stat(envPath); !os.IsNotExist(err) {
		t.Fatalf("env file should be removed, stat err=%v", err)
	}
	reloaded, err := Load(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Credentials) != 1 || reloaded.Credentials[0].Password != "s3cret" || reloaded.HasActiveEnv() {
		t.Fatalf("unexpected reloaded state: %+v", reloaded)
	}
}

func TestNukeRemovesStoreAndEnvAndKeepsOtherFiles(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "lootbox.json")
	envPath := filepath.Join(dir, "env.sh")
	other := filepath.Join(dir, "keep.txt")
	t.Setenv("LOOTBOX_STATE", statePath)
	t.Setenv("LOOTBOX_ENV_FILE", "")

	s := Default()
	s.AddHost("10.10.10.10", "", "secret note", false)
	if err := Save(s, statePath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Nuke(statePath); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{statePath, envPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed, stat err=%v", path, err)
		}
	}
	data, err := os.ReadFile(other)
	if err != nil || string(data) != "keep me" {
		t.Fatalf("unrelated file was touched: %q %v", data, err)
	}
}

func TestUnsetScript(t *testing.T) {
	want := "# Generated by lootbox; do not edit.\n" +
		"unset LB_TARGET\n" +
		"unset LB_DOMAIN\n" +
		"unset LB_IP\n" +
		"unset LB_URL\n" +
		"unset LB_USER\n" +
		"unset LB_PASS\n" +
		"unset LHOST\n" +
		"unset LPORT\n"
	if got := UnsetScript(); got != want {
		t.Fatalf("UnsetScript() = %q, want %q", got, want)
	}
	if got := Default().ShellEnvScript(); got != want {
		t.Fatalf("empty state script = %q, want %q", got, want)
	}
}

func TestSanitizeAndControlCharacterValidation(t *testing.T) {
	raw := "red\x1b[31mtext\x1b[0m\x07bell\x00end"
	clean := Sanitize(raw)
	if clean != "redtextbellend" {
		t.Fatalf("Sanitize(%q) = %q", raw, clean)
	}
	if _, err := CleanLine("bad\x1b[31mvalue", "host"); err == nil || !strings.Contains(err.Error(), "control characters") {
		t.Fatalf("expected control character rejection, got %v", err)
	}
	if _, err := CleanLine("line1\nline2", "host"); err == nil || !strings.Contains(err.Error(), "single line") {
		t.Fatalf("expected single-line rejection, got %v", err)
	}
	if note := CleanNote("a\tb\x07c"); note != "a bc" {
		t.Fatalf("CleanNote = %q, want %q", note, "a bc")
	}

	s := Default()
	item, err := s.AddCredential("alice", "topsecret", "HASHVALUE", "CORP", "note", false)
	if err != nil {
		t.Fatal(err)
	}
	desc := DescribeMasked(KindCredential, item)
	if strings.Contains(desc, "topsecret") || strings.Contains(desc, "HASHVALUE") || !strings.Contains(desc, `CORP\alice`) {
		t.Fatalf("DescribeMasked leaked or missing data: %q", desc)
	}
	if full := Describe(KindCredential, item); !strings.Contains(full, "topsecret") || !strings.Contains(full, "HASHVALUE") || !strings.Contains(full, `CORP\alice`) {
		t.Fatalf("Describe missing credential fields: %q", full)
	}
	if desc := Describe(KindCredential, Item{ID: 1, Username: "alice\x1b[31m", Password: "p\x1b[0m"}); strings.ContainsAny(desc, "\x1b") || strings.Contains(desc, "\x1b") {
		t.Fatalf("Describe should sanitize control sequences: %q", desc)
	}
}

func TestLoadTightensPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permissions")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "lootbox.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"hosts":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("Load should tighten state permissions, got %o", info.Mode().Perm())
	}
}
