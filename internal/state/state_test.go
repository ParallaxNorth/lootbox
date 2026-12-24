package state

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTargetsDomainsCredentialsAndNotes(t *testing.T) {
	s := Default()

	t1, err := s.AddTarget("10.10.10.10", "initial", false)
	if err != nil {
		t.Fatal(err)
	}
	t2, err := s.AddTarget("10.10.10.25", "pivot", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Targets) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(s.Targets))
	}
	if s.ActiveTarget == nil || *s.ActiveTarget != t1.ID {
		t.Fatalf("first target should be auto-activated, got %v", s.ActiveTarget)
	}
	if t2.Note != "pivot" {
		t.Fatalf("unexpected note %q", t2.Note)
	}
	if _, err := s.Use(KindTarget, t2.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Active(KindTarget); got == nil || got.ID != t2.ID {
		t.Fatalf("active target not updated: %+v", got)
	}
	if _, err := s.SetNote(KindTarget, t2.ID, "domain controller"); err != nil {
		t.Fatal(err)
	}
	if got := s.Active(KindTarget); got == nil || got.Note != "domain controller" {
		t.Fatalf("note not updated: %+v", got)
	}
	s.Unset(KindTarget)
	if s.Active(KindTarget) != nil {
		t.Fatalf("expected no active target")
	}
	if _, err := s.Use(KindTarget, t1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(KindTarget, t1.ID); err != nil {
		t.Fatal(err)
	}
	if s.ActiveTarget != nil {
		t.Fatalf("deleting active entry should clear active target")
	}

	d1, err := s.AddDomain("corp.local", "main AD", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Active(KindDomain); got == nil || got.Value != "corp.local" {
		t.Fatalf("unexpected active domain: %+v", got)
	}
	if _, err := s.AddDomain("dev.corp.local", "secondary", false); err != nil {
		t.Fatal(err)
	}
	if got := s.Active(KindDomain); got == nil || got.ID != d1.ID {
		t.Fatalf("adding second domain must not change active: %+v", got)
	}

	c1, err := s.AddCredential("alice", "Password123!", "found in share", false)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := s.AddCredential("guest", "", "anonymous", false)
	if err != nil {
		t.Fatal(err)
	}
	if s.ActiveCredential == nil || *s.ActiveCredential != c1.ID {
		t.Fatalf("first credential should be active")
	}
	if c2.Password != "" {
		t.Fatalf("expected empty password, got %q", c2.Password)
	}
	if _, err := s.Use(KindCredential, c2.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Active(KindCredential); got == nil || got.Value != "guest" {
		t.Fatalf("unexpected active credential: %+v", got)
	}
}

func TestDuplicatesAndValidation(t *testing.T) {
	s := Default()
	if _, err := s.AddTarget("10.10.10.10", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTarget("10.10.10.10", "", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate error, got %v", err)
	}
	if _, err := s.AddTarget("  ", "", false); err == nil || !strings.Contains(err.Error(), "cannot be empty") {
		t.Fatalf("expected empty error, got %v", err)
	}
	if _, err := s.AddTarget("a\nb", "", false); err == nil || !strings.Contains(err.Error(), "single line") {
		t.Fatalf("expected single-line error, got %v", err)
	}
	if _, err := s.AddCredential("alice", "pw", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCredential("alice", "pw", "", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate credential error, got %v", err)
	}
	// Different password for the same username is allowed.
	if _, err := s.AddCredential("alice", "other", "", false); err != nil {
		t.Fatalf("different password should be allowed: %v", err)
	}
	if _, err := s.AddCredential("", "pw", "", false); err == nil {
		t.Fatalf("expected empty username error")
	}
	if _, err := s.Use(KindTarget, 99); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found, got %v", err)
	}
	if _, err := s.Delete(KindTarget, 99); err == nil {
		t.Fatalf("expected delete error")
	}
	if _, err := s.SetNote(KindTarget, 99, "x"); err == nil {
		t.Fatalf("expected set note error")
	}
	for _, bad := range []string{"0", "65536", "abc", "-1", ""} {
		if _, err := s.SetLPort(bad); err == nil {
			t.Fatalf("expected port %q to be rejected", bad)
		}
	}
	if _, err := s.SetLPort(" 4444 "); err != nil {
		t.Fatal(err)
	}
	if s.LPort != "4444" {
		t.Fatalf("expected normalized port 4444, got %q", s.LPort)
	}
	if _, err := s.SetLHost(""); err == nil {
		t.Fatalf("expected empty LHOST error")
	}
	if _, err := s.SetLHost("line1\nline2"); err == nil {
		t.Fatalf("expected multiline LHOST error")
	}
}

func TestNotesAreNormalized(t *testing.T) {
	s := Default()
	item, err := s.AddTarget("example.com", "  first\r\nsecond\nthird\rfourth  ", false)
	if err != nil {
		t.Fatal(err)
	}
	if item.Note != "first second third fourth" {
		t.Fatalf("unexpected normalized note %q", item.Note)
	}
	if _, err := s.SetNote(KindTarget, item.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := s.List(KindTarget)[0].Note; got != "" {
		t.Fatalf("expected cleared note, got %q", got)
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"":               "''",
		"simple":         "simple",
		"10.10.10.10":    "10.10.10.10",
		"a/b-c_d.e:f":    "a/b-c_d.e:f",
		"user@host":      "user@host",
		"100%":           "100%",
		"a b":            "'a b'",
		"p@ss'word $1":   `'p@ss'\''word $1'`,
		"$HOME;rm -rf /": `'$HOME;rm -rf /'`,
		"line\nbreak":    "'line\nbreak'",
	}
	for input, want := range cases {
		if got := ShellQuote(input); got != want {
			t.Errorf("ShellQuote(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestEnvScriptUsesNamespacedVariables(t *testing.T) {
	s := Default()
	if _, err := s.AddTarget("10.10.10.10", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddDomain("corp.local", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCredential("alice", "p@ss'word $1", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetLHost("10.10.14.20"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetLPort("4444"); err != nil {
		t.Fatal(err)
	}
	script := s.ShellEnvScript()

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell semantics differ on windows")
	}
	cmd := exec.Command(bash, "-c",
		"USER=root\n"+script+
			"\nprintf '%s|%s|%s|%s|%s|%s|%s\\n' \"$LB_TARGET\" \"$LB_DOMAIN\" \"$LB_USER\" \"$LB_PASS\" \"$LHOST\" \"$LPORT\" \"$USER\"")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash failed: %v\n%s", err, out)
	}
	want := "10.10.10.10|corp.local|alice|p@ss'word $1|10.10.14.20|4444|root"
	if got := strings.TrimSpace(string(out)); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	s.Unset(KindCredential)
	cmd = exec.Command(bash, "-c",
		"USER=root\n"+s.ShellEnvScript()+
			"\nprintf '%s|%s|%s|%s|%s\\n' \"${LB_USER-unset}\" \"${LB_PASS-unset}\" \"$USER\" \"${USERNAME-unset}\" \"${PASSWORD-unset}\"")
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash failed: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "unset|unset|root|unset|unset" {
		t.Fatalf("got %q, want %q", got, "unset|unset|root|unset|unset")
	}
}

func TestStateFilePermissionsAndRoundtrip(t *testing.T) {
	tmp := t.TempDir()
	statePath := filepath.Join(tmp, "nested", "lootbox.json")
	envPath := filepath.Join(tmp, "nested", "env.sh")
	t.Setenv("LOOTBOX_STATE", statePath)
	t.Setenv("LOOTBOX_ENV_FILE", "")

	s := Default()
	if _, err := s.AddTarget("10.10.10.10", "test", false); err != nil {
		t.Fatal(err)
	}
	if err := Save(s, statePath); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Targets) != 1 || loaded.Targets[0].Value != "10.10.10.10" || loaded.Targets[0].Note != "test" {
		t.Fatalf("roundtrip mismatch: %+v", loaded.Targets)
	}
	if loaded.ActiveTarget == nil || *loaded.ActiveTarget != 1 {
		t.Fatalf("active target mismatch: %+v", loaded.ActiveTarget)
	}
	if EnvFilePath(statePath) != envPath {
		t.Fatalf("env path = %q, want %q", EnvFilePath(statePath), envPath)
	}
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{
			filepath.Dir(statePath): 0o700,
			statePath:               0o600,
			envPath:                 0o600,
		} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("%s mode = %o, want %o", path, got, want)
			}
		}
	}

	var data map[string]any
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data["active_target"] != float64(1) {
		t.Fatalf("active_target in file = %v", data["active_target"])
	}
	if data["version"] != float64(1) {
		t.Fatalf("version in file = %v", data["version"])
	}

	// Existing env file with same content gets its permissions enforced.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(envPath, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := WriteEnvFile(loaded, statePath); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(envPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("env mode = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestLoadNormalization(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lootbox.json")
	// A Python-generated state file (including fields in Python's order).
	content := `{
  "version": 1,
  "targets": [
    {"id": 3, "value": "10.0.0.1", "note": null}
  ],
  "active_target": "3",
  "domains": null,
  "active_domain": "",
  "credentials": [
    {"id": 2, "username": "bob", "password": 123, "note": "from share"}
  ],
  "active_credential": "bogus",
  "lhost": "10.0.0.5",
  "lport": 4444
}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Targets) != 1 || s.Targets[0].ID != 3 || s.Targets[0].Note != "" {
		t.Fatalf("unexpected targets: %+v", s.Targets)
	}
	if s.ActiveTarget == nil || *s.ActiveTarget != 3 {
		t.Fatalf("unexpected active target: %+v", s.ActiveTarget)
	}
	if len(s.Domains) != 0 || s.Domains == nil {
		t.Fatalf("domains should normalize to empty slice: %+v", s.Domains)
	}
	if s.ActiveDomain != nil {
		t.Fatalf("active domain should be nil")
	}
	if len(s.Credentials) != 1 || s.Credentials[0].Password != "123" || s.Credentials[0].Note != "from share" {
		t.Fatalf("unexpected credentials: %+v", s.Credentials)
	}
	if s.ActiveCredential != nil {
		t.Fatalf("non-numeric active credential should normalize to nil")
	}
	if s.LHost != "10.0.0.5" || s.LPort != "4444" {
		t.Fatalf("unexpected settings: %q %q", s.LHost, s.LPort)
	}
	if s.Version != Version {
		t.Fatalf("version = %d", s.Version)
	}
}

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"not object", `[]`, "not a JSON object"},
		{"null", `null`, "not a JSON object"},
		{"bad json", `{`, "could not parse state file"},
		{"trailing", `{} {}`, "could not parse state file"},
		{"entries not list", `{"targets": {}}`, "must be a list"},
		{"entry not object", `{"targets": ["x"]}`, "non-object entry"},
		{"missing id", `{"targets": [{"value": "x"}]}`, "integer id"},
		{"bad id", `{"targets": [{"id": "x", "value": "x"}]}`, "integer id"},
		{"duplicate id", `{"targets": [{"id": 1}, {"id": 1}]}`, "duplicate id"},
		{"cred id", `{"credentials": [{"id": null}]}`, "integer id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name+".json")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got error %v, want containing %q", err, tc.want)
			}
		})
	}

	// Missing file returns an empty default state.
	s, err := Load(filepath.Join(dir, "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Targets) != 0 || len(s.Domains) != 0 || len(s.Credentials) != 0 {
		t.Fatalf("expected empty default state")
	}
}

func TestPathResolution(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("LOOTBOX_STATE", filepath.Join(tmp, "custom", "state.json"))
	t.Setenv("LOOTBOX_ENV_FILE", "")
	if got := StatePath(); got != filepath.Join(tmp, "custom", "state.json") {
		t.Fatalf("StatePath = %q", got)
	}
	if got := EnvFilePath(""); got != filepath.Join(tmp, "custom", "env.sh") {
		t.Fatalf("EnvFilePath = %q", got)
	}
	t.Setenv("LOOTBOX_ENV_FILE", filepath.Join(tmp, "custom-env.sh"))
	if got := EnvFilePath(""); got != filepath.Join(tmp, "custom-env.sh") {
		t.Fatalf("EnvFilePath override = %q", got)
	}

	t.Setenv("LOOTBOX_STATE", "")
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "xdg"))
	t.Setenv("LOOTBOX_ENV_FILE", "")
	if got := StatePath(); got != filepath.Join(tmp, "xdg", "lootbox", "lootbox.json") {
		t.Fatalf("XDG StatePath = %q", got)
	}
	if got := EnvFilePath(StatePath()); got != filepath.Join(tmp, "xdg", "lootbox", "env.sh") {
		t.Fatalf("XDG EnvFilePath = %q", got)
	}
}
