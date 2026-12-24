package state

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWorkspaceFirstStartupCreatesDefault(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "lootbox.json")
	t.Setenv("LOOTBOX_STATE", base)
	t.Setenv("LOOTBOX_ENV_FILE", "")

	ws, err := OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if ws.ActiveID() != "default" || ws.ActiveName() != "Default" {
		t.Fatalf("unexpected active lootbox: %+v", ws.Active())
	}
	if len(ws.Lootboxes()) != 1 || ws.Lootboxes()[0].Name != "Default" {
		t.Fatalf("unexpected lootboxes: %+v", ws.Lootboxes())
	}
	if ws.ActivePath() != base {
		t.Fatalf("default active path = %q, want %q", ws.ActivePath(), base)
	}
	for _, path := range []string{base, ws.RegistryPath} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("expected %s to exist: %v", path, err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %o, want 600", path, info.Mode().Perm())
		}
	}
	if _, err := Load(base); err != nil {
		t.Fatalf("default state file should be valid: %v", err)
	}

	// Reopening keeps the same default and does not duplicate it.
	ws2, err := OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if len(ws2.Lootboxes()) != 1 || ws2.ActiveID() != "default" {
		t.Fatalf("reopen changed workspace: %+v", ws2.Lootboxes())
	}
}

func TestWorkspacePreservesLegacyStateFile(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "lootbox.json")
	t.Setenv("LOOTBOX_STATE", base)
	t.Setenv("LOOTBOX_ENV_FILE", "")
	s := Default()
	s.AddTarget("10.10.10.10", "legacy", false)
	if err := Save(s, base); err != nil {
		t.Fatal(err)
	}
	ws, err := OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if ws.ActivePath() != base {
		t.Fatalf("legacy state should remain Default path")
	}
	loaded, err := Load(ws.ActivePath())
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Targets) != 1 || loaded.Targets[0].Value != "10.10.10.10" {
		t.Fatalf("legacy data was not preserved: %+v", loaded.Targets)
	}
}

func TestWorkspaceCreateResolveSwitch(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "lootbox.json")
	t.Setenv("LOOTBOX_STATE", base)
	t.Setenv("LOOTBOX_ENV_FILE", "")
	ws, err := OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}

	lb, err := ws.Create("Client A")
	if err != nil {
		t.Fatal(err)
	}
	if lb.Name != "Client A" || lb.ID != "client-a" {
		t.Fatalf("unexpected lootbox: %+v", lb)
	}
	if ws.ActiveID() != lb.ID || ws.ActiveName() != "Client A" {
		t.Fatalf("new lootbox should become active")
	}
	path := ws.PathFor(lb.ID)
	if path != filepath.Join(dir, "lootbox-client-a.json") {
		t.Fatalf("unexpected path %q", path)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("new lootbox state should be loadable: %v", err)
	}
	if _, err := ws.Create("client a"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate name error, got %v", err)
	}
	if _, err := ws.Create("   "); err == nil || !strings.Contains(err.Error(), "cannot be empty") {
		t.Fatalf("expected empty name error, got %v", err)
	}
	if _, err := ws.Resolve("client a"); err != nil {
		t.Fatalf("resolve should be case-insensitive: %v", err)
	}
	if _, err := ws.Resolve("client-a"); err != nil {
		t.Fatalf("resolve by id failed: %v", err)
	}
	if _, err := ws.Resolve("missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error, got %v", err)
	}

	// Names that share a slug must get distinct ids and preserve names.
	lb2, err := ws.Create("Client/A")
	if err != nil {
		t.Fatal(err)
	}
	if lb2.ID == lb.ID || lb2.Name != "Client/A" {
		t.Fatalf("expected unique id for colliding slug, got %+v", lb2)
	}

	if _, err := ws.SetActive("default"); err != nil {
		t.Fatal(err)
	}
	// Persisted across reopen.
	ws2, err := OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if ws2.ActiveID() != "default" {
		t.Fatalf("active lootbox did not persist: %q", ws2.ActiveID())
	}
	if len(ws2.Lootboxes()) != 3 {
		t.Fatalf("expected 3 lootboxes, got %+v", ws2.Lootboxes())
	}
	if _, err := ws2.SetActive("nope"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found for bad id, got %v", err)
	}
}

func TestSyncEnvFileAndNukeAllWorkspaceFiles(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "lootbox.json")
	t.Setenv("LOOTBOX_STATE", base)
	t.Setenv("LOOTBOX_ENV_FILE", "")
	ws, err := OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	envPath := ws.EnvPath
	if envPath != filepath.Join(dir, "env.sh") {
		t.Fatalf("env path = %q", envPath)
	}

	// Active values in an alternate lootbox write the shared env file.
	lb, err := ws.Create("Ops")
	if err != nil {
		t.Fatal(err)
	}
	path := ws.PathFor(lb.ID)
	ops := Default()
	ops.AddTarget("192.0.2.50", "", false)
	if err := Save(ops, path); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.SetActive("default"); err != nil {
		t.Fatal(err)
	}
	// Syncing an empty default state removes the env file left by Ops.
	if err := SyncEnvFile(Default(), base); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(envPath); !os.IsNotExist(err) {
		t.Fatalf("env file should be removed for inactive state, stat err=%v", err)
	}
	if err := SyncEnvFile(ops, path); err != nil {
		t.Fatal(err)
	}
	envData, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(envData), "export LB_TARGET=192.0.2.50") {
		t.Fatalf("unexpected env file: %s", envData)
	}

	unrelated := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Nuke(base); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{base, path, envPath, ws.RegistryPath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed by Nuke, stat err=%v", p, err)
		}
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unrelated file should remain: %v", err)
	}
}
