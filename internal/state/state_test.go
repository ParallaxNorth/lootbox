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

func TestHostsCredentialsAndNotes(t *testing.T) {
	s := Default()

	h1, err := s.AddHost("10.10.10.10", "", "initial", false)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := s.AddHost("", "https://example.test", "web", false)
	if err != nil {
		t.Fatal(err)
	}
	h3, err := s.AddHost("10.10.10.20", "corp.local", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Hosts) != 3 {
		t.Fatalf("expected 3 hosts, got %d", len(s.Hosts))
	}
	if h1.IP != "10.10.10.10" || h1.URL != "" || h2.URL != "https://example.test" || h3.IP != "10.10.10.20" || h3.URL != "corp.local" {
		t.Fatalf("unexpected hosts: %+v %+v %+v", h1, h2, h3)
	}
	if s.ActiveHost == nil || *s.ActiveHost != h1.ID {
		t.Fatalf("first host should be auto-activated, got %v", s.ActiveHost)
	}
	if _, err := s.Use(KindHost, h2.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Active(KindHost); got == nil || got.ID != h2.ID || got.URL != "https://example.test" {
		t.Fatalf("active host not updated: %+v", got)
	}
	if _, err := s.SetNote(KindHost, h2.ID, "web app"); err != nil {
		t.Fatal(err)
	}
	if got := s.Active(KindHost); got == nil || got.Note != "web app" {
		t.Fatalf("note not updated: %+v", got)
	}
	s.Unset(KindHost)
	if s.Active(KindHost) != nil {
		t.Fatalf("expected no active host")
	}
	if _, err := s.Use(KindHost, h1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(KindHost, h1.ID); err != nil {
		t.Fatal(err)
	}
	if s.ActiveHost != nil {
		t.Fatalf("deleting active host should clear active host")
	}

	c1, err := s.AddCredential("alice", "Password123!", "NTLM-HASH", "CORP", "found in share", false)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := s.AddCredential("guest", "", "", "", "anonymous", false)
	if err != nil {
		t.Fatal(err)
	}
	if s.ActiveCredential == nil || *s.ActiveCredential != c1.ID {
		t.Fatalf("first credential should be active")
	}
	if c2.Password != "" {
		t.Fatalf("expected empty password, got %q", c2.Password)
	}
	if c1.Hash != "NTLM-HASH" || c1.Domain != "CORP" {
		t.Fatalf("credential hash/domain not preserved: %+v", c1)
	}
	if s.Credentials[0].Hash != "NTLM-HASH" || s.Credentials[0].Domain != "CORP" {
		t.Fatalf("stored credential missing hash/domain: %+v", s.Credentials[0])
	}
	if _, err := s.Use(KindCredential, c2.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Active(KindCredential); got == nil || got.Username != "guest" {
		t.Fatalf("unexpected active credential: %+v", got)
	}
}

func TestHostValidationDuplicatesAndCombine(t *testing.T) {
	s := Default()
	if _, err := s.AddHost("10.10.10.10", "", "ip only", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddHost("", "https://one.test", "url only", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddHost("10.10.10.10", "", "", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate IP error, got %v", err)
	}
	if _, err := s.AddHost("", "https://one.test", "", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate URL error, got %v", err)
	}
	if _, err := s.AddHost("", "", "", false); err == nil || !strings.Contains(err.Error(), "requires an IP") {
		t.Fatalf("expected empty host error, got %v", err)
	}
	if _, err := s.AddHost("not-an-ip", "", "", false); err == nil || !strings.Contains(err.Error(), "invalid IP") {
		t.Fatalf("expected invalid IP error, got %v", err)
	}
	if _, err := s.AddHost("2001:db8::1", "", "", false); err != nil {
		t.Fatalf("IPv6 should be accepted: %v", err)
	}
	if _, err := s.AddHost("", "https://example.test", "  ", false); err != nil {
		t.Fatal(err)
	}

	// Candidates for host #1 (IP-only) should be the URL-only hosts.
	cands := s.CombineCandidates(1)
	if len(cands) != 2 {
		t.Fatalf("expected 2 URL-only combine candidates, got %+v", cands)
	}
	for _, cand := range cands {
		if cand.IP != "" || cand.URL == "" {
			t.Fatalf("unexpected candidate %+v", cand)
		}
	}

	// Activate URL host #2, then combine #1 with #2. The merged host keeps #1's
	// ID, gets both fields, merges notes, and stays active.
	if _, err := s.Use(KindHost, 2); err != nil {
		t.Fatal(err)
	}
	merged, err := s.CombineHosts(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if merged.ID != 1 || merged.IP != "10.10.10.10" || merged.URL != "https://one.test" || merged.Note != "ip only; url only" {
		t.Fatalf("unexpected combined host: %+v", merged)
	}
	if len(s.Hosts) != 3 { // combined one + ipv6 host + example.test host
		t.Fatalf("URL host should be removed, hosts=%+v", s.Hosts)
	}
	if s.ActiveHost == nil || *s.ActiveHost != 1 {
		t.Fatalf("active host should follow merged host #1, got %v", s.ActiveHost)
	}
	if _, err := s.CombineHosts(1, 3); err == nil || !strings.Contains(err.Error(), "one IP-only") {
		t.Fatalf("expected incompatible combine error, got %v", err)
	}
	if _, err := s.CombineHosts(999, 1); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found combine error, got %v", err)
	}
	if got := s.CombineCandidates(1); len(got) != 0 {
		t.Fatalf("combined host should have no combine candidates, got %+v", got)
	}
}

func TestCredentialsValidationAndNotes(t *testing.T) {
	s := Default()
	if _, err := s.AddCredential("alice", "pw", "hash1", "CORP", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCredential("alice", "pw", "hash1", "CORP", "", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate credential error, got %v", err)
	}
	if _, err := s.AddCredential("alice", "other", "hash1", "CORP", "", false); err != nil {
		t.Fatalf("different password should be allowed: %v", err)
	}
	if _, err := s.AddCredential("alice", "pw", "hash2", "CORP", "", false); err != nil {
		t.Fatalf("different hash should be allowed: %v", err)
	}
	if _, err := s.AddCredential("alice", "pw", "hash1", "OTHER", "", false); err != nil {
		t.Fatalf("different domain should be allowed: %v", err)
	}
	if _, err := s.AddCredential("bad", "pw", "bad\x1bhash", "", "", false); err == nil || !strings.Contains(err.Error(), "control characters") {
		t.Fatalf("expected hash control character error, got %v", err)
	}
	if _, err := s.AddCredential("bad", "pw", "", "bad\ndomain", "", false); err == nil || !strings.Contains(err.Error(), "single line") {
		t.Fatalf("expected domain validation error, got %v", err)
	}
	if _, err := s.AddCredential("", "pw", "", "", "", false); err == nil {
		t.Fatalf("expected empty username error")
	}
	if _, err := s.Use(KindHost, 99); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found, got %v", err)
	}
	if _, err := s.Delete(KindHost, 99); err == nil {
		t.Fatalf("expected delete error")
	}
	if _, err := s.SetNote(KindHost, 99, "x"); err == nil {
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
	item, err := s.AddHost("", "example.com", "  first\r\nsecond\nthird\rfourth  ", false)
	if err != nil {
		t.Fatal(err)
	}
	if item.Note != "first second third fourth" {
		t.Fatalf("unexpected normalized note %q", item.Note)
	}
	if _, err := s.SetNote(KindHost, item.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := s.List(KindHost)[0].Note; got != "" {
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

func TestEnvScriptHostVariablesClearMissingValues(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell semantics differ on windows")
	}
	s := Default()
	ipHost, _ := s.AddHost("10.10.10.10", "", "", false)
	urlHost, _ := s.AddHost("", "corp.local", "", false)
	bothHost, _ := s.AddHost("10.10.10.20", "web.corp.local", "", false)
	s.AddCredential("alice", "p@ss'word $1", "", "", "", false)
	s.SetLHost("10.10.14.20")
	s.SetLPort("4444")

	run := func(script string) string {
		t.Helper()
		cmd := exec.Command(bash, "-c", script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash failed: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}

	// IP-only host exports LB_IP and clears any previous LB_URL and legacy vars.
	s.Use(KindHost, ipHost.ID)
	script := s.ShellEnvScript()
	got := run("LB_URL=stale LB_TARGET=old LB_DOMAIN=old\n" + script +
		"\nprintf '%s|%s|%s|%s|%s|%s|%s\\n' \"${LB_IP-unset}\" \"${LB_URL-unset}\" \"${LB_TARGET-unset}\" \"${LB_DOMAIN-unset}\" \"$LB_USER\" \"$LB_PASS\" \"$LHOST:$LPORT\"")
	want := "10.10.10.10|unset|unset|unset|alice|p@ss'word $1|10.10.14.20:4444"
	if got != want {
		t.Fatalf("IP-only env script got %q, want %q", got, want)
	}

	// URL-only host exports LB_URL and clears LB_IP.
	s.Use(KindHost, urlHost.ID)
	script = s.ShellEnvScript()
	got = run("LB_IP=stale\n" + script +
		"\nprintf '%s|%s\\n' \"${LB_IP-unset}\" \"$LB_URL\"")
	if got != "unset|corp.local" {
		t.Fatalf("URL-only env script got %q", got)
	}

	// Combined host exports both.
	s.Use(KindHost, bothHost.ID)
	script = s.ShellEnvScript()
	got = run(script + "\nprintf '%s|%s\\n' \"$LB_IP\" \"$LB_URL\"")
	if got != "10.10.10.20|web.corp.local" {
		t.Fatalf("combined env script got %q", got)
	}

	// No active host clears both IP and URL.
	s.Unset(KindHost)
	got = run("LB_IP=stale LB_URL=stale\n" + s.ShellEnvScript() +
		"\nprintf '%s|%s\\n' \"${LB_IP-unset}\" \"${LB_URL-unset}\"")
	if got != "unset|unset" {
		t.Fatalf("unset host env script got %q", got)
	}

	// Clearing the active credential unsets LB_USER/LB_PASS without touching
	// standard POSIX variables.
	s.Unset(KindCredential)
	got = run("USER=root\n" + s.ShellEnvScript() +
		"\nprintf '%s|%s|%s|%s|%s\\n' \"${LB_USER-unset}\" \"${LB_PASS-unset}\" \"$USER\" \"${USERNAME-unset}\" \"${PASSWORD-unset}\"")
	if got != "unset|unset|root|unset|unset" {
		t.Fatalf("credential unset script got %q", got)
	}
}

func TestStateFilePermissionsAndRoundtrip(t *testing.T) {
	tmp := t.TempDir()
	statePath := filepath.Join(tmp, "nested", "lootbox.json")
	envPath := filepath.Join(tmp, "nested", "env.sh")
	t.Setenv("LOOTBOX_STATE", statePath)
	t.Setenv("LOOTBOX_ENV_FILE", "")

	s := Default()
	if _, err := s.AddHost("10.10.10.10", "example.com", "test", false); err != nil {
		t.Fatal(err)
	}
	if err := Save(s, statePath); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Hosts) != 1 || loaded.Hosts[0].IP != "10.10.10.10" || loaded.Hosts[0].URL != "example.com" || loaded.Hosts[0].Note != "test" {
		t.Fatalf("roundtrip mismatch: %+v", loaded.Hosts)
	}
	if loaded.ActiveHost == nil || *loaded.ActiveHost != 1 {
		t.Fatalf("active host mismatch: %+v", loaded.ActiveHost)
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
	if data["active_host"] != float64(1) {
		t.Fatalf("active_host in file = %v", data["active_host"])
	}
	if data["version"] != float64(Version) {
		t.Fatalf("version in file = %v", data["version"])
	}
	if _, ok := data["targets"]; ok {
		t.Fatalf("new schema should not write legacy targets")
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

func TestLoadNormalizationNewSchema(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lootbox.json")
	content := `{
  "version": 3,
  "hosts": [
    {"id": 3, "ip": "10.0.0.1", "url": "", "note": null},
    {"id": 4, "ip": "", "url": "web.local", "note": "web"}
  ],
  "active_host": "3",
  "credentials": [
    {"id": 2, "username": "bob", "password": 123, "hash": "deadbeef", "domain": "CORP", "note": "from share"}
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
	if len(s.Hosts) != 2 || s.Hosts[0].ID != 3 || s.Hosts[0].IP != "10.0.0.1" || s.Hosts[0].Note != "" || s.Hosts[1].URL != "web.local" {
		t.Fatalf("unexpected hosts: %+v", s.Hosts)
	}
	if s.ActiveHost == nil || *s.ActiveHost != 3 {
		t.Fatalf("unexpected active host: %+v", s.ActiveHost)
	}
	if len(s.Credentials) != 1 || s.Credentials[0].Password != "123" || s.Credentials[0].Hash != "deadbeef" || s.Credentials[0].Domain != "CORP" || s.Credentials[0].Note != "from share" {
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

func TestLegacyStateMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lootbox.json")
	content := `{
  "version": 1,
  "targets": [
    {"id": 3, "value": "10.0.0.1", "note": null},
    {"id": 4, "value": "https://web.test", "note": "web"}
  ],
  "active_target": "3",
  "domains": [
    {"id": 2, "value": "corp.local", "note": "main AD"}
  ],
  "active_domain": 2,
  "credentials": [
    {"id": 2, "username": "bob", "password": 123, "note": "from share"}
  ],
  "active_credential": "2",
  "lhost": "10.0.0.5",
  "lport": "4444"
}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Hosts) != 2 {
		t.Fatalf("expected migrated+combined hosts, got %+v", s.Hosts)
	}
	if s.Hosts[0].ID != 1 || s.Hosts[0].IP != "10.0.0.1" || s.Hosts[0].URL != "corp.local" || s.Hosts[0].Note != "main AD" {
		t.Fatalf("active legacy target/domain should combine into host #1: %+v", s.Hosts[0])
	}
	if s.Hosts[1].URL != "https://web.test" || s.Hosts[1].Note != "web" {
		t.Fatalf("legacy URL target should migrate to URL host: %+v", s.Hosts[1])
	}
	if s.ActiveHost == nil || *s.ActiveHost != 1 {
		t.Fatalf("active_host = %v", s.ActiveHost)
	}
	if len(s.Credentials) != 1 || s.Credentials[0].Password != "123" || s.Credentials[0].Hash != "" || s.Credentials[0].Domain != "" {
		t.Fatalf("credentials not migrated: %+v", s.Credentials)
	}
	if s.ActiveCredential == nil || *s.ActiveCredential != 2 {
		t.Fatalf("active credential not migrated: %+v", s.ActiveCredential)
	}
	if s.LHost != "10.0.0.5" || s.LPort != "4444" || s.Version != Version {
		t.Fatalf("unexpected migrated metadata: %+v", s)
	}
	script := s.ShellEnvScript()
	for _, want := range []string{"export LB_IP=10.0.0.1", "export LB_URL=corp.local", "unset LB_TARGET", "unset LB_DOMAIN"} {
		if !strings.Contains(script, want) {
			t.Fatalf("migrated env script missing %q:\n%s", want, script)
		}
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
		{"entries not list", `{"hosts": {}}`, "must be a list"},
		{"entry not object", `{"hosts": ["x"]}`, "non-object entry"},
		{"missing id", `{"hosts": [{"ip": "10.0.0.1"}]}`, "integer id"},
		{"bad id", `{"hosts": [{"id": "x", "ip": "10.0.0.1"}]}`, "integer id"},
		{"duplicate id", `{"hosts": [{"id": 1, "ip": "10.0.0.1"}, {"id": 1, "url": "x"}]}`, "duplicate id"},
		{"empty host", `{"hosts": [{"id": 1}]}`, "without an IP or URL"},
		{"invalid ip", `{"hosts": [{"id": 1, "ip": "nope"}]}`, "invalid IP"},
		{"legacy targets not list", `{"targets": {}}`, "must be a list"},
		{"legacy missing id", `{"targets": [{"value": "x"}]}`, "integer id"},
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
	if len(s.Hosts) != 0 || len(s.Credentials) != 0 {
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
