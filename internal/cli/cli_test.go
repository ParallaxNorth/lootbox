package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ParallaxNorth/lootbox/internal/state"
	"github.com/ParallaxNorth/lootbox/internal/version"
)

type cliEnv struct {
	t          *testing.T
	statePath  string
	envPath    string
	lastStdout string
}

func newCLIEnv(t *testing.T) *cliEnv {
	t.Helper()
	dir := t.TempDir()
	e := &cliEnv{
		t:         t,
		statePath: filepath.Join(dir, "lootbox.json"),
		envPath:   filepath.Join(dir, "env.sh"),
	}
	t.Setenv("LOOTBOX_STATE", e.statePath)
	t.Setenv("LOOTBOX_ENV_FILE", e.envPath)
	return e
}

func (e *cliEnv) run(args ...string) (string, error) {
	e.t.Helper()
	root := NewRootCmd()
	var out, errBuf bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errBuf)
	root.SetArgs(args)
	err := root.Execute()
	e.lastStdout = out.String()
	if err != nil && errBuf.Len() > 0 {
		return out.String(), err
	}
	return out.String(), err
}

func (e *cliEnv) runInput(input string, args ...string) (string, error) {
	e.t.Helper()
	root := NewRootCmd()
	var out, errBuf bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errBuf)
	root.SetIn(strings.NewReader(input))
	root.SetArgs(args)
	err := root.Execute()
	e.lastStdout = out.String()
	if err != nil && errBuf.Len() > 0 {
		return out.String(), err
	}
	return out.String(), err
}

func (e *cliEnv) mustRunInput(input string, args ...string) string {
	e.t.Helper()
	out, err := e.runInput(input, args...)
	if err != nil {
		e.t.Fatalf("lootbox %s failed: %v", strings.Join(args, " "), err)
	}
	return out
}

func (e *cliEnv) mustRun(args ...string) string {
	e.t.Helper()
	out, err := e.run(args...)
	if err != nil {
		e.t.Fatalf("lootbox %s failed: %v", strings.Join(args, " "), err)
	}
	return out
}

func (e *cliEnv) envValue(name string) string {
	e.t.Helper()
	if runtime.GOOS == "windows" {
		e.t.Skip("bash required for shell env test")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		e.t.Skip("bash not available")
	}
	cmd := exec.Command(bash, "-c", `source "$LOOTBOX_ENV_FILE"; printf "%s" "${`+name+`-}"`)
	cmd.Env = append(os.Environ(), "LOOTBOX_ENV_FILE="+e.envPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		e.t.Fatalf("bash failed: %v: %s", err, out)
	}
	return string(out)
}

func TestFullCLIWorkflow(t *testing.T) {
	e := newCLIEnv(t)

	out := e.mustRun("host", "add", "10.10.10.10", "--note", "initial host")
	if !strings.Contains(out, "(active)") {
		t.Fatalf("expected active marker, got %q", out)
	}
	e.mustRun("host", "add", "10.10.10.25", "--note", "pivot target")
	listing := e.mustRun("host", "list")
	if !strings.Contains(listing, "* #1") || !strings.Contains(listing, "10.10.10.25") {
		t.Fatalf("unexpected listing: %q", listing)
	}
	if got := e.envValue("LB_IP"); got != "10.10.10.10" {
		t.Fatalf("LB_IP = %q", got)
	}
	if got := e.envValue("LB_URL"); got != "" {
		t.Fatalf("LB_URL should be clear for IP-only host, got %q", got)
	}

	e.mustRun("host", "use", "2")
	if got := e.envValue("LB_IP"); got != "10.10.10.25" {
		t.Fatalf("LB_IP after use = %q", got)
	}
	e.mustRun("host", "note", "2", "domain", "controller")
	var data struct {
		Hosts []struct {
			Note string `json:"note"`
		} `json:"hosts"`
	}
	raw, err := os.ReadFile(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.Hosts[1].Note != "domain controller" {
		t.Fatalf("note = %q", data.Hosts[1].Note)
	}
	e.mustRun("host", "note", "2")
	raw, _ = os.ReadFile(e.statePath)
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.Hosts[1].Note != "" {
		t.Fatalf("note should be cleared, got %q", data.Hosts[1].Note)
	}

	// URL-only host clears LB_IP; combined host sets both.
	e.mustRun("host", "add", "--url", "corp.local", "--active")
	if got := e.envValue("LB_URL"); got != "corp.local" {
		t.Fatalf("LB_URL = %q", got)
	}
	if got := e.envValue("LB_IP"); got != "" {
		t.Fatalf("LB_IP should be clear for URL-only host, got %q", got)
	}
	e.mustRun("host", "add", "10.10.10.30", "--url", "web.corp.local", "--active")
	if got := e.envValue("LB_IP"); got != "10.10.10.30" {
		t.Fatalf("LB_IP combined = %q", got)
	}
	if got := e.envValue("LB_URL"); got != "web.corp.local" {
		t.Fatalf("LB_URL combined = %q", got)
	}
	// Switch back to IP-only host #2: LB_URL must be cleared.
	e.mustRun("host", "use", "2")
	if got := e.envValue("LB_IP"); got != "10.10.10.25" {
		t.Fatalf("LB_IP after use = %q", got)
	}
	if got := e.envValue("LB_URL"); got != "" {
		t.Fatalf("LB_URL should be cleared when selecting IP-only host, got %q", got)
	}

	e.mustRun("cred", "add", "alice", "--password", "s3cret!", "--note", "share")
	if got := e.envValue("LB_USER"); got != "alice" {
		t.Fatalf("LB_USER = %q", got)
	}
	if got := e.envValue("LB_PASS"); got != "s3cret!" {
		t.Fatalf("LB_PASS = %q", got)
	}
	e.mustRun("cred", "add", "guest", "--password", "")
	e.mustRun("cred", "use", "2")
	if got := e.envValue("LB_USER"); got != "guest" {
		t.Fatalf("LB_USER = %q", got)
	}
	if got := e.envValue("LB_PASS"); got != "" {
		t.Fatalf("LB_PASS = %q", got)
	}
	e.mustRun("cred", "unset")
	envText, err := os.ReadFile(e.envPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(envText), "export LB_PASS") || strings.Contains(string(envText), "export LB_USER='guest'") {
		t.Fatalf("credential should be unset in env file: %s", envText)
	}

	e.mustRun("lhost", "set", "10.10.14.20")
	e.mustRun("lport", "set", "4444")
	if got := e.envValue("LHOST"); got != "10.10.14.20" {
		t.Fatalf("LHOST = %q", got)
	}
	if got := e.envValue("LPORT"); got != "4444" {
		t.Fatalf("LPORT = %q", got)
	}
	status := e.mustRun("status")
	for _, want := range []string{
		"LB_IP      #2 10.10.10.25",
		"LB_URL     (unset)",
		"LB_USER    (unset)",
		"LHOST   10.10.14.20",
		"LPORT   4444",
	} {
		if !strings.Contains(status, want) {
			t.Fatalf("status missing %q:\n%s", want, status)
		}
	}
	envOut := e.mustRun("env")
	if !strings.Contains(envOut, "export LB_IP=10.10.10.25") || !strings.Contains(envOut, "unset LB_URL") || !strings.Contains(envOut, "export LPORT=4444") {
		t.Fatalf("unexpected env output:\n%s", envOut)
	}

	e.mustRun("host", "rm", "2")
	envText, _ = os.ReadFile(e.envPath)
	if !strings.Contains(string(envText), "unset LB_IP") || !strings.Contains(string(envText), "unset LB_URL") {
		t.Fatalf("env file should unset host variables: %s", envText)
	}
	e.mustRun("lhost", "clear")
	if got := e.envValue("LHOST"); got != "" {
		t.Fatalf("LHOST should be cleared, got %q", got)
	}
	if out := e.mustRun("lhost"); out != "LHOST is unset\n" {
		t.Fatalf("lhost show = %q", out)
	}
}

func TestAliasesAndDefaultActions(t *testing.T) {
	e := newCLIEnv(t)
	e.mustRun("host", "add", "10.10.10.1")
	e.mustRun("host", "add", "--url", "example.test")
	e.mustRun("c", "add", "admin", "-p", "hunter2")
	e.mustRun("lh", "set", "192.0.2.10")
	e.mustRun("lp", "set", "443")

	if out := e.mustRun("hosts"); !strings.Contains(out, "10.10.10.1") || !strings.Contains(out, "example.test") {
		t.Fatalf("default host list = %q", out)
	}
	if out := e.mustRun("creds"); !strings.Contains(out, "admin / ••••••••") || strings.Contains(out, "hunter2") {
		t.Fatalf("cred list should mask passwords by default: %q", out)
	}
	if out := e.mustRun("creds", "list", "--reveal"); !strings.Contains(out, "admin / hunter2") {
		t.Fatalf("cred list --reveal = %q", out)
	}
	if out := e.mustRun("lh", "show"); out != "LHOST=192.0.2.10\n" {
		t.Fatalf("lhost show = %q", out)
	}
	if out := e.mustRun("lp"); out != "LPORT=443\n" {
		t.Fatalf("lport default = %q", out)
	}
	e.mustRun("host", "unset")
	if out := e.mustRun("host", "list"); out != "    #1   10.10.10.1\n    #2   example.test\n" {
		t.Fatalf("host list after unset = %q", out)
	}
	if out := e.mustRun("show"); !strings.Contains(out, "LB_IP      (unset)") || !strings.Contains(out, "LB_URL     (unset)") {
		t.Fatalf("status alias = %q", out)
	}
}

func TestCLIErrors(t *testing.T) {
	e := newCLIEnv(t)
	if _, err := e.run("lport", "set", "99999"); err == nil || !strings.Contains(err.Error(), "invalid port") {
		t.Fatalf("expected invalid port error, got %v", err)
	}
	e.mustRun("host", "add", "10.10.10.10")
	if _, err := e.run("host", "add", "10.10.10.10"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate error, got %v", err)
	}
	if _, err := e.run("host", "use", "99"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error, got %v", err)
	}
	if _, err := e.run("host", "use", "abc"); err == nil || !strings.Contains(err.Error(), "invalid id") {
		t.Fatalf("expected invalid id error, got %v", err)
	}
	if _, err := e.run("host", "add"); err == nil || !strings.Contains(err.Error(), "requires an IP") {
		t.Fatalf("expected missing host fields error, got %v", err)
	}
	if _, err := e.run("host", "add", "--ip", "not-an-ip"); err == nil || !strings.Contains(err.Error(), "invalid IP") {
		t.Fatalf("expected invalid IP error, got %v", err)
	}
	if _, err := e.run("host", "bogus"); err == nil {
		t.Fatalf("expected unknown command error")
	}
}

func TestTUIRequiresTerminal(t *testing.T) {
	e := newCLIEnv(t)
	oldIn, oldOut, oldRun := stdinIsTerminal, stdoutIsTerminal, runInteractive
	defer func() {
		stdinIsTerminal, stdoutIsTerminal, runInteractive = oldIn, oldOut, oldRun
	}()
	stdinIsTerminal = func() bool { return false }
	stdoutIsTerminal = func() bool { return false }

	for _, args := range [][]string{{"tui"}, {}} {
		_, err := e.run(args...)
		if err == nil || !strings.Contains(err.Error(), "interactive terminal") {
			t.Fatalf("args %v: expected interactive terminal error, got %v", args, err)
		}
	}

	var called bool
	stdinIsTerminal = func() bool { return true }
	stdoutIsTerminal = func() bool { return true }
	runInteractive = func(s *state.State, statePath string) error {
		called = true
		return nil
	}
	e.mustRun("tui")
	if !called {
		t.Fatalf("interactive runner was not called")
	}
}

func TestVersionAndHelp(t *testing.T) {
	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--version"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != "lootbox "+version.Version {
		t.Fatalf("version output = %q", out.String())
	}

	out.Reset()
	root = NewRootCmd()
	root.SetOut(&out)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Usage:", "status", "env", "tui", "host", "cred", "lhost", "lport", "workspace"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help missing %q:\n%s", want, out.String())
		}
	}
}

func TestPreRunRefreshesEnvFile(t *testing.T) {
	e := newCLIEnv(t)
	e.mustRun("host", "add", "10.10.10.10")
	if err := os.Remove(e.envPath); err != nil {
		t.Fatal(err)
	}
	e.mustRun("status")
	if _, err := os.Stat(e.envPath); err != nil {
		t.Fatalf("env file was not regenerated: %v", err)
	}
	content, _ := os.ReadFile(e.envPath)
	if !strings.Contains(string(content), "export LB_IP=10.10.10.10") {
		t.Fatalf("unexpected env file: %s", content)
	}
}

func TestSecretsMaskedByDefaultAndPasswordStdin(t *testing.T) {
	e := newCLIEnv(t)

	out := e.mustRun("cred", "add", "alice", "--password", "topsecret", "--note", "share")
	if strings.Contains(out, "topsecret") || !strings.Contains(out, "••••••••") {
		t.Fatalf("cred add output should mask password: %q", out)
	}
	status := e.mustRun("status")
	if strings.Contains(status, "topsecret") || !strings.Contains(status, "••••••••") {
		t.Fatalf("status should mask password:\n%s", status)
	}
	list := e.mustRun("cred", "list")
	if strings.Contains(list, "topsecret") || !strings.Contains(list, "••••••••") {
		t.Fatalf("cred list should mask password: %q", list)
	}
	if out := e.mustRun("cred", "list", "--reveal"); !strings.Contains(out, "topsecret") {
		t.Fatalf("cred list --reveal should show password: %q", out)
	}
	if out := e.mustRun("status", "--reveal"); !strings.Contains(out, "LB_PASS    topsecret") {
		t.Fatalf("status --reveal should show password:\n%s", out)
	}
	if out := e.mustRun("cred", "use", "1"); strings.Contains(out, "topsecret") {
		t.Fatalf("cred use output should mask password: %q", out)
	}

	e.mustRunInput("stdin-secret\n", "cred", "add", "bob", "--password-stdin", "--note", "stdin")
	e.mustRun("cred", "use", "2")
	if got := e.envValue("LB_PASS"); got != "stdin-secret" {
		t.Fatalf("password-stdin value = %q", got)
	}
	if _, err := e.runInput("x\n", "cred", "add", "carol", "--password-stdin", "--password", "y"); err == nil {
		t.Fatalf("expected --password-stdin with --password to fail")
	}
}

func TestDeactivateCLI(t *testing.T) {
	e := newCLIEnv(t)
	e.mustRun("host", "add", "10.10.10.10", "--note", "keep me")
	e.mustRun("host", "add", "--url", "corp.local")
	e.mustRun("cred", "add", "alice", "--password", "s3cret")
	e.mustRun("lhost", "set", "10.10.14.20")
	e.mustRun("lport", "set", "4444")

	if _, err := e.run("deactivate"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("expected non-interactive refusal without --yes, got %v", err)
	}
	if _, err := os.Stat(e.envPath); err != nil {
		t.Fatalf("env file should remain after refused deactivate")
	}

	out := e.mustRun("deactivate", "--yes", "--shell")
	for _, want := range []string{"unset LB_IP", "unset LB_URL", "unset LB_USER", "unset LB_PASS", "unset LHOST", "unset LPORT"} {
		if !strings.Contains(out, want) {
			t.Fatalf("--shell output missing %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(e.envPath); !os.IsNotExist(err) {
		t.Fatalf("env file should be removed after deactivate, stat err=%v", err)
	}
	// The state file and stored entries remain, but active values are cleared.
	raw, err := os.ReadFile(e.statePath)
	if err != nil {
		t.Fatalf("state file should remain: %v", err)
	}
	var data struct {
		Hosts            []any  `json:"hosts"`
		Credentials      []any  `json:"credentials"`
		ActiveHost       any    `json:"active_host"`
		ActiveCredential any    `json:"active_credential"`
		LHost            string `json:"lhost"`
		LPort            string `json:"lport"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Hosts) != 2 || len(data.Credentials) != 1 {
		t.Fatalf("deactivate must keep stored entries: %s", raw)
	}
	if data.ActiveHost != nil || data.ActiveCredential != nil || data.LHost != "" || data.LPort != "" {
		t.Fatalf("deactivate must clear active values: %s", raw)
	}
	status := e.mustRun("status")
	if !strings.Contains(status, "LB_IP      (unset)") || !strings.Contains(status, "LB_URL     (unset)") {
		t.Fatalf("unexpected status after deactivate:\n%s", status)
	}
	if _, err := os.Stat(e.envPath); !os.IsNotExist(err) {
		t.Fatalf("status should not recreate env file while deactivated, stat err=%v", err)
	}
}

func TestNukeCLI(t *testing.T) {
	e := newCLIEnv(t)
	e.mustRun("host", "add", "10.10.10.10")
	if _, err := e.run("nuke"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("expected non-interactive refusal without --yes, got %v", err)
	}
	if _, err := os.Stat(e.statePath); err != nil {
		t.Fatalf("state should remain after refused nuke")
	}

	out := e.mustRun("nuke", "--yes", "--shell")
	if !strings.Contains(out, "unset LB_IP") || !strings.Contains(out, "unset LB_PASS") {
		t.Fatalf("nuke --shell output missing unsets: %q", out)
	}
	for _, path := range []string{e.statePath, e.envPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed by nuke, stat err=%v", path, err)
		}
	}
}

func TestNukeEncryptedDoesNotRequirePassphrase(t *testing.T) {
	e := newCLIEnv(t)
	t.Setenv("LOOTBOX_PASSPHRASE", "secret-pass")
	t.Setenv("LOOTBOX_PASSPHRASE_FILE", "")
	e.mustRun("cred", "add", "alice", "--password", "topsecret")
	e.mustRun("encrypt")
	t.Setenv("LOOTBOX_PASSPHRASE", "")
	e.mustRun("nuke", "--yes")
	for _, path := range []string{e.statePath, e.envPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed by encrypted nuke, stat err=%v", path, err)
		}
	}
}

func TestEncryptDecryptCLI(t *testing.T) {
	e := newCLIEnv(t)
	t.Setenv("LOOTBOX_PASSPHRASE", "cli-passphrase")
	t.Setenv("LOOTBOX_PASSPHRASE_FILE", "")
	e.mustRun("cred", "add", "alice", "--password", "topsecret", "--note", "share")

	e.mustRun("encrypt")
	raw, err := os.ReadFile(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "topsecret") || strings.Contains(string(raw), "alice") {
		t.Fatalf("encrypted state leaks secrets: %s", raw)
	}
	if !strings.Contains(string(raw), "lootbox-encrypted-v1") {
		t.Fatalf("state should be encrypted envelope: %s", raw)
	}

	status := e.mustRun("status", "--reveal")
	if !strings.Contains(status, "topsecret") {
		t.Fatalf("encrypted state should still work transparently:\n%s", status)
	}
	if _, err := e.run("decrypt"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("expected decrypt refusal without --yes, got %v", err)
	}
	e.mustRun("decrypt", "--yes")
	raw, _ = os.ReadFile(e.statePath)
	if !strings.Contains(string(raw), "topsecret") {
		t.Fatalf("decrypted state should be plaintext JSON: %s", raw)
	}
}

func TestWorkspaceCLI(t *testing.T) {
	e := newCLIEnv(t)
	out := e.mustRun("workspace", "list")
	if !strings.Contains(out, "* Default") {
		t.Fatalf("first workspace list should show active Default: %q", out)
	}
	e.mustRun("host", "add", "10.10.10.1")
	if got := e.envValue("LB_IP"); got != "10.10.10.1" {
		t.Fatalf("default LB_IP = %q", got)
	}

	out = e.mustRun("workspace", "create", "Client", "A")
	if !strings.Contains(out, "Created and activated lootbox 'Client A'") {
		t.Fatalf("unexpected create output: %q", out)
	}
	clientPath := filepath.Join(filepath.Dir(e.statePath), "lootbox-client-a.json")
	if _, err := os.Stat(clientPath); err != nil {
		t.Fatalf("new lootbox state file missing: %v", err)
	}
	if _, err := os.Stat(e.envPath); !os.IsNotExist(err) {
		t.Fatalf("empty new lootbox should remove previous env file, stat err=%v", err)
	}
	out = e.mustRun("workspace")
	if !strings.Contains(out, "* Client A") || !strings.Contains(out, "  Default") {
		t.Fatalf("unexpected workspace listing: %q", out)
	}

	e.mustRun("host", "add", "10.10.10.2")
	if got := e.envValue("LB_IP"); got != "10.10.10.2" {
		t.Fatalf("client LB_IP = %q", got)
	}
	defState, err := state.Load(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(defState.Hosts) != 1 || defState.Hosts[0].IP != "10.10.10.1" {
		t.Fatalf("default lootbox was not isolated: %+v", defState.Hosts)
	}

	out = e.mustRun("workspace", "use", "default")
	if !strings.Contains(out, "Active lootbox is now 'Default'") {
		t.Fatalf("unexpected switch output: %q", out)
	}
	if got := e.envValue("LB_IP"); got != "10.10.10.1" {
		t.Fatalf("env not updated for Default: %q", got)
	}
	e.mustRun("workspace", "use", "client a")
	if got := e.envValue("LB_IP"); got != "10.10.10.2" {
		t.Fatalf("env not updated for Client A: %q", got)
	}

	if _, err := e.run("workspace", "create", "client a"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected duplicate lootbox error, got %v", err)
	}
	if _, err := e.run("workspace", "use", "missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected missing lootbox error, got %v", err)
	}

	// Nuke removes every lootbox file, registry, and env file.
	registryPath := filepath.Join(filepath.Dir(e.statePath), "lootboxes.json")
	e.mustRun("nuke", "--yes")
	for _, path := range []string{e.statePath, clientPath, e.envPath, registryPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed by workspace nuke, stat err=%v", path, err)
		}
	}
}

func TestShellInit(t *testing.T) {
	e := newCLIEnv(t)
	out := e.mustRun("shell-init", "bash")
	for _, want := range []string{
		"__lootbox_default_env_file=" + state.ShellQuote(e.envPath),
		"__lootbox_sync_env",
		"lootbox()",
		`command lootbox "$@"`,
		"PROMPT_COMMAND",
		"unset LB_TARGET LB_DOMAIN LB_IP LB_URL LB_USER LB_PASS LHOST LPORT",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("bash shell-init missing %q:\n%s", want, out)
		}
	}
	// shell-init must not create state/workspace files on a fresh install.
	if _, err := os.Stat(e.statePath); !os.IsNotExist(err) {
		t.Fatalf("shell-init should not create state file, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(e.statePath), "lootboxes.json")); !os.IsNotExist(err) {
		t.Fatalf("shell-init should not create registry file, stat err=%v", err)
	}

	if runtime.GOOS != "windows" {
		bash, err := exec.LookPath("bash")
		if err == nil {
			envLine := "export LB_IP=10.0.0.1\nunset LB_URL\nunset LB_USER\nunset LB_PASS\nunset LHOST\nunset LPORT\n"
			if err := os.WriteFile(e.envPath, []byte(envLine), 0o600); err != nil {
				t.Fatal(err)
			}
			script := out + "\n__lootbox_sync_env\nprintf '%s|%s\\n' \"$LB_IP\" \"${LB_URL-unset}\"\n"
			cmd := exec.Command(bash, "-c", script)
			combined, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("bash sync failed: %v\n%s", err, combined)
			}
			if got := strings.TrimSpace(string(combined)); got != "10.0.0.1|unset" {
				t.Fatalf("bash sync got %q", got)
			}

			// Removing the env file must safely unset stale terminal values.
			if err := os.Remove(e.envPath); err != nil {
				t.Fatal(err)
			}
			script = out + "\nLB_IP=stale\nLB_URL=stale\n__lootbox_sync_env\nprintf '%s|%s\\n' \"${LB_IP-unset}\" \"${LB_URL-unset}\"\n"
			cmd = exec.Command(bash, "-c", script)
			combined, err = cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("bash fallback sync failed: %v\n%s", err, combined)
			}
			if got := strings.TrimSpace(string(combined)); got != "unset|unset" {
				t.Fatalf("bash fallback sync got %q", got)
			}

			// The lootbox function wrapper refreshes the environment after a command.
			fakeBin := t.TempDir()
			fake := filepath.Join(fakeBin, "lootbox")
			fakeScript := "#!/bin/sh\nprintf 'export LB_IP=wrapped\\n' > \"$FAKE_ENV_FILE\"\n"
			if err := os.WriteFile(fake, []byte(fakeScript), 0o755); err != nil {
				t.Fatal(err)
			}
			script = out + "\nlootbox anything\nprintf '%s' \"$LB_IP\"\n"
			cmd = exec.Command(bash, "-c", script)
			cmd.Env = append(os.Environ(),
				"PATH="+fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"FAKE_ENV_FILE="+e.envPath,
				"LOOTBOX_ENV_FILE="+e.envPath,
			)
			combined, err = cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("bash wrapper failed: %v\n%s", err, combined)
			}
			if got := strings.TrimSpace(string(combined)); got != "wrapped" {
				t.Fatalf("wrapper did not refresh LB_IP, got %q", got)
			}
		}
	}

	zshOut := e.mustRun("shell-init", "zsh")
	for _, want := range []string{
		"__lootbox_default_env_file=" + state.ShellQuote(e.envPath),
		"__lootbox_sync_env",
		"lootbox()",
		"add-zsh-hook precmd __lootbox_sync_env",
		"precmd_functions+=(__lootbox_sync_env)",
	} {
		if !strings.Contains(zshOut, want) {
			t.Fatalf("zsh shell-init missing %q:\n%s", want, zshOut)
		}
	}
	if zsh, err := exec.LookPath("zsh"); err == nil {
		scriptPath := filepath.Join(t.TempDir(), "init.zsh")
		if err := os.WriteFile(scriptPath, []byte(zshOut), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(zsh, "-n", scriptPath).CombinedOutput(); err != nil {
			t.Fatalf("zsh shell-init syntax error: %v\n%s", err, out)
		}
	}

	if _, err := e.run("shell-init", "fish"); err == nil || !strings.Contains(err.Error(), "unsupported shell") {
		t.Fatalf("expected unsupported shell error, got %v", err)
	}
}

func TestHostCombineCLI(t *testing.T) {
	e := newCLIEnv(t)
	e.mustRun("host", "add", "10.10.10.10", "--note", "server")
	e.mustRun("host", "add", "--url", "https://web.test", "--note", "app")
	out := e.mustRun("host", "combine", "1", "2")
	if !strings.Contains(out, "Combined hosts into #1: 10.10.10.10 / https://web.test - server; app") {
		t.Fatalf("unexpected combine output: %q", out)
	}
	if got := e.envValue("LB_IP"); got != "10.10.10.10" {
		t.Fatalf("LB_IP = %q", got)
	}
	if got := e.envValue("LB_URL"); got != "https://web.test" {
		t.Fatalf("LB_URL = %q", got)
	}
	out = e.mustRun("host", "list")
	if strings.Count(out, "#") != 1 {
		t.Fatalf("expected one host after combine: %q", out)
	}
	if _, err := e.run("host", "combine", "1", "99"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected combine not found error, got %v", err)
	}
}

func TestCredentialHashAndDomainCLI(t *testing.T) {
	e := newCLIEnv(t)
	out := e.mustRun("cred", "add", "alice", "--password", "pw", "--hash", "NTLM123", "--domain", "CORP", "--note", "dom")
	if strings.Contains(out, "pw") || strings.Contains(out, "NTLM123") || !strings.Contains(out, `CORP\alice`) || !strings.Contains(out, "••••••••") {
		t.Fatalf("cred add output should mask secrets and show domain: %q", out)
	}
	status := e.mustRun("status")
	if strings.Contains(status, "NTLM123") || !strings.Contains(status, `CORP\alice`) {
		t.Fatalf("status should show domain and mask hash: %q", status)
	}
	list := e.mustRun("cred", "list")
	if strings.Contains(list, "NTLM123") || strings.Contains(list, "pw") || !strings.Contains(list, "hash ••••••••") {
		t.Fatalf("cred list should mask hash: %q", list)
	}
	revealed := e.mustRun("cred", "list", "--reveal")
	if !strings.Contains(revealed, "NTLM123") || !strings.Contains(revealed, "alice / pw") {
		t.Fatalf("cred list --reveal missing hash/password: %q", revealed)
	}
}
