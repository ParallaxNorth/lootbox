package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ParallaxNorth/lootbox/internal/state"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func newTestModel(t *testing.T, width, height int) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	statePath := filepath.Join(dir, "lootbox.json")
	t.Setenv("LOOTBOX_STATE", statePath)
	t.Setenv("LOOTBOX_ENV_FILE", filepath.Join(dir, "env.sh"))
	m := New(state.Default(), statePath)
	m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return m, statePath
}

func runeKey(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func send(m *Model, msg tea.Msg) tea.Cmd {
	_, cmd := m.Update(msg)
	return cmd
}

func sendRune(m *Model, r rune) tea.Cmd {
	return send(m, runeKey(r))
}

func sendKey(m *Model, k tea.KeyType) tea.Cmd {
	return send(m, tea.KeyMsg{Type: k})
}

func enterList(t *testing.T, m *Model) {
	t.Helper()
	sendKey(m, tea.KeyEnter)
	if !m.focusList {
		t.Fatalf("enter should move focus into the collection list")
	}
}

func typeText(m *Model, text string) {
	for _, r := range text {
		sendRune(m, r)
	}
}

func requireWidths(t *testing.T, view string, maxWidth int) {
	t.Helper()
	for i, line := range strings.Split(view, "\n") {
		if w := ansi.StringWidth(line); w > maxWidth {
			t.Fatalf("line %d width %d exceeds %d: %q", i+1, w, maxWidth, line)
		}
	}
}

func TestViewLayoutAndPasswordMasking(t *testing.T) {
	m, _ := newTestModel(t, 100, 30)
	if _, err := m.state.AddTarget("10.10.10.10", "initial host", false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.state.AddDomain("corp.local", "main AD", false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.state.AddCredential("alice", "supersecret", "from share", false); err != nil {
		t.Fatal(err)
	}
	m.state.SetLHost("10.10.14.20")
	m.state.SetLPort("4444")

	view := m.View()
	for _, want := range []string{
		"LOOTBOX", "pentest loot store",
		"Targets", "Domains", "Credentials", "Settings",
		"LB_TARGET", "10.10.10.10", "LB_DOMAIN", "corp.local",
		"LB_USER", "alice", "LHOST", "10.10.14.20", "LPORT", "4444",
		"initial host",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "supersecret") {
		t.Fatalf("password should be masked by default")
	}
	if lines := strings.Count(view, "\n") + 1; lines != 30 {
		t.Fatalf("view has %d lines, want 30", lines)
	}
	requireWidths(t, view, 100)

	// Credentials tab shows the masked password by default.
	sendRune(m, '3')
	view = m.View()
	if !strings.Contains(view, "••••••••") || strings.Contains(view, "supersecret") {
		t.Fatalf("password should be masked in the credentials list:\n%s", view)
	}

	// Move focus into the credential list, then toggle password reveal.
	enterList(t, m)
	sendRune(m, 'p')
	view = m.View()
	if !strings.Contains(view, "supersecret") {
		t.Fatalf("password should be visible after pressing p:\n%s", view)
	}
	requireWidths(t, view, 100)
}

func TestAddTargetAndDomainViaModal(t *testing.T) {
	m, statePath := newTestModel(t, 100, 30)
	enterList(t, m)

	sendRune(m, 'a')
	if m.modal != modalForm || m.form == nil {
		t.Fatalf("expected add form to open")
	}
	if m.form.title != "Add target" || len(m.form.fields) != 2 {
		t.Fatalf("unexpected form: %+v", m.form)
	}
	// Empty submit should surface a validation error and keep the modal open.
	sendKey(m, tea.KeyEnter)
	sendKey(m, tea.KeyEnter)
	if m.modal != modalForm || m.form.err == "" || !strings.Contains(m.form.err, "cannot be empty") {
		t.Fatalf("expected validation error, got modal=%v err=%q", m.modal, m.form.err)
	}
	modalView := m.View()
	requireWidths(t, modalView, 100)
	if !strings.Contains(modalView, "cannot be empty") {
		t.Fatalf("modal view should show validation error:\n%s", modalView)
	}

	// Fill values and submit from the second field.
	m.form.fields[0].SetValue("10.10.10.10")
	m.form.fields[1].SetValue("initial host")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone {
		t.Fatalf("form should close on submit, err=%q", m.form.err)
	}
	if len(m.state.Targets) != 1 || m.state.Targets[0].Value != "10.10.10.10" || m.state.Targets[0].Note != "initial host" {
		t.Fatalf("unexpected targets: %+v", m.state.Targets)
	}
	if m.state.ActiveTarget == nil || *m.state.ActiveTarget != 1 {
		t.Fatalf("first target should be active")
	}
	if !strings.Contains(m.message, "Added target #1") {
		t.Fatalf("unexpected message %q", m.message)
	}
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("state was not saved: %v", err)
	}
	if !strings.Contains(string(raw), `"value": "10.10.10.10"`) {
		t.Fatalf("unexpected state file: %s", raw)
	}
	envPath := filepath.Join(filepath.Dir(statePath), "env.sh")
	envRaw, err := os.ReadFile(envPath)
	if err != nil || !strings.Contains(string(envRaw), "export LB_TARGET=10.10.10.10") {
		t.Fatalf("env file not updated: %v %s", err, envRaw)
	}

	// Add a domain on tab 2.
	sendRune(m, '2')
	sendRune(m, 'a')
	if m.form == nil || m.form.title != "Add domain" {
		t.Fatalf("expected domain add form")
	}
	m.form.fields[0].SetValue("corp.local")
	m.form.fields[1].SetValue("main AD")
	sendKey(m, tea.KeyCtrlS)
	if m.modal != modalNone || len(m.state.Domains) != 1 {
		t.Fatalf("domain add failed: modal=%v err=%q", m.modal, func() string {
			if m.form != nil {
				return m.form.err
			}
			return ""
		}())
	}
	if m.state.Domains[0].Value != "corp.local" || m.state.Domains[0].Note != "main AD" {
		t.Fatalf("unexpected domain: %+v", m.state.Domains)
	}
}

func TestAddCredentialAndEditNote(t *testing.T) {
	m, _ := newTestModel(t, 100, 30)
	sendRune(m, '3')
	enterList(t, m)
	sendRune(m, 'a')
	if m.form == nil || m.form.title != "Add credential" || len(m.form.fields) != 3 {
		t.Fatalf("unexpected credential form: %+v", m.form)
	}
	if m.form.fields[1].EchoMode != 1 { // textinput.EchoPassword
		t.Fatalf("password field should be masked while typing")
	}
	m.form.fields[0].SetValue("alice")
	m.form.fields[1].SetValue("s3cret!")
	m.form.fields[2].SetValue("from share")
	sendKey(m, tea.KeyCtrlS)
	if m.modal != modalNone {
		t.Fatalf("credential form should close, err=%q", m.form.err)
	}
	if len(m.state.Credentials) != 1 || m.state.Credentials[0].Username != "alice" || m.state.Credentials[0].Password != "s3cret!" {
		t.Fatalf("unexpected credentials: %+v", m.state.Credentials)
	}
	view := m.View()
	if strings.Contains(view, "s3cret!") || !strings.Contains(view, "alice") {
		t.Fatalf("credential should be masked in list:\n%s", view)
	}
	if !strings.Contains(view, "Added credential #1") {
		t.Fatalf("unexpected message %q", m.message)
	}

	// Edit the note.
	sendRune(m, 'e')
	if m.form == nil || m.form.mode != formNote || m.form.fields[0].Value() != "from share" {
		t.Fatalf("unexpected note form")
	}
	m.form.fields[0].SetValue("updated note")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone || m.state.Credentials[0].Note != "updated note" {
		t.Fatalf("note not updated: %+v", m.state.Credentials)
	}
	if m.message != "Updated note for credential #1" {
		t.Fatalf("unexpected message %q", m.message)
	}

	// Clearing the note with an empty value.
	sendRune(m, 'e')
	m.form.fields[0].SetValue("")
	sendKey(m, tea.KeyEnter)
	if m.state.Credentials[0].Note != "" {
		t.Fatalf("note should be cleared")
	}
}

func TestUseUnsetDeleteFlow(t *testing.T) {
	m, _ := newTestModel(t, 100, 30)
	m.state.AddTarget("10.10.10.10", "one", false)
	m.state.AddTarget("10.10.10.25", "two", false)
	if m.state.ActiveTarget == nil || *m.state.ActiveTarget != 1 {
		t.Fatal("expected first target active")
	}
	enterList(t, m)

	sendRune(m, 'j')
	sendKey(m, tea.KeyEnter)
	if m.state.ActiveTarget == nil || *m.state.ActiveTarget != 2 {
		t.Fatalf("expected second target active, got %v", m.state.ActiveTarget)
	}
	if !strings.Contains(m.message, "Active target is now #2") {
		t.Fatalf("unexpected message %q", m.message)
	}

	// Cancel delete with n, then with enter.
	sendRune(m, 'x')
	if m.modal != modalConfirm {
		t.Fatalf("expected confirm modal")
	}
	confirmView := m.View()
	requireWidths(t, confirmView, 100)
	if !strings.Contains(confirmView, "Delete target #2?") {
		t.Fatalf("unexpected confirm view:\n%s", confirmView)
	}
	sendRune(m, 'n')
	if m.modal != modalNone || len(m.state.Targets) != 2 {
		t.Fatalf("delete should have been cancelled")
	}
	if m.message != "Delete cancelled" {
		t.Fatalf("unexpected message %q", m.message)
	}
	sendRune(m, 'x')
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone || len(m.state.Targets) != 2 {
		t.Fatalf("enter should not delete")
	}

	// Confirm delete with y.
	sendRune(m, 'x')
	sendRune(m, 'y')
	if len(m.state.Targets) != 1 || m.state.Targets[0].Value != "10.10.10.10" {
		t.Fatalf("unexpected targets after delete: %+v", m.state.Targets)
	}
	if m.state.ActiveTarget != nil {
		t.Fatalf("deleting the active target should clear active")
	}
	if m.cursors[tabTargets] != 0 {
		t.Fatalf("cursor should clamp after delete")
	}
	if m.message != "Deleted target #2" {
		t.Fatalf("unexpected message %q", m.message)
	}

	// Select the remaining target, then unset it.
	sendKey(m, tea.KeyEnter)
	if m.state.ActiveTarget == nil || *m.state.ActiveTarget != 1 {
		t.Fatalf("expected target 1 active")
	}
	sendRune(m, 'u')
	if m.state.ActiveTarget != nil {
		t.Fatalf("expected active target cleared")
	}
	if m.message != "Cleared active target" {
		t.Fatalf("unexpected message %q", m.message)
	}
}

func TestSettingsTab(t *testing.T) {
	m, _ := newTestModel(t, 100, 30)
	sendRune(m, '4')
	if m.tab != tabSettings {
		t.Fatalf("expected settings tab")
	}
	enterList(t, m)
	view := m.View()
	for _, want := range []string{"LHOST", "LPORT", "State:", "reverse shells"} {
		if !strings.Contains(view, want) {
			t.Fatalf("settings view missing %q:\n%s", want, view)
		}
	}

	// Edit LHOST.
	sendKey(m, tea.KeyEnter)
	if m.form == nil || m.form.mode != formSetting || m.form.setting != "lhost" {
		t.Fatalf("expected lhost form")
	}
	m.form.fields[0].SetValue("10.10.14.20")
	sendKey(m, tea.KeyEnter)
	if m.state.LHost != "10.10.14.20" || m.message != "LHOST set to 10.10.14.20" {
		t.Fatalf("LHOST not set: %q %q", m.state.LHost, m.message)
	}

	// Invalid LPORT keeps the modal open with an error.
	sendRune(m, 'j')
	sendKey(m, tea.KeyEnter)
	m.form.fields[0].SetValue("99999")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalForm || !strings.Contains(m.form.err, "invalid port") {
		t.Fatalf("expected invalid port error, got modal=%v err=%q", m.modal, m.form.err)
	}
	m.form.fields[0].SetValue("4444")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone || m.state.LPort != "4444" || m.message != "LPORT set to 4444" {
		t.Fatalf("LPORT not set: modal=%v port=%q msg=%q", m.modal, m.state.LPort, m.message)
	}

	// u clears the selected setting directly.
	sendRune(m, 'u')
	if m.state.LPort != "" || m.message != "Cleared LPORT" {
		t.Fatalf("LPORT not cleared: %q %q", m.state.LPort, m.message)
	}

	// x asks for confirmation before clearing LHOST.
	sendRune(m, 'k')
	sendRune(m, 'x')
	if m.modal != modalConfirm || !strings.Contains(m.View(), "Clear LHOST?") {
		t.Fatalf("expected clear LHOST confirmation")
	}
	sendRune(m, 'y')
	if m.state.LHost != "" || m.message != "Cleared LHOST" {
		t.Fatalf("LHOST not cleared: %q %q", m.state.LHost, m.message)
	}

	// Blank value in edit form also clears.
	m.state.SetLHost("192.0.2.1")
	sendKey(m, tea.KeyEnter)
	m.form.fields[0].SetValue("")
	sendKey(m, tea.KeyEnter)
	if m.state.LHost != "" {
		t.Fatalf("blank value should clear LHOST")
	}
}

func TestScrollingAndLongContent(t *testing.T) {
	m, _ := newTestModel(t, 100, 24)
	for i := 0; i < 40; i++ {
		note := strings.Repeat("note ", 20)
		if _, err := m.state.AddTarget(strings.Repeat("10.0.0.", 1)+string(rune('A'+i%26))+string(rune('0'+i/26)), note, false); err != nil {
			// Duplicate values are fine for this test; use a unique suffix.
			if _, err := m.state.AddTarget(strings.Repeat("x", i+1), note, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	enterList(t, m)
	for i := 0; i < 35; i++ {
		sendRune(m, 'j')
	}
	if m.cursors[tabTargets] != 35 {
		t.Fatalf("cursor = %d, want 35", m.cursors[tabTargets])
	}
	view := m.View()
	if m.offsets[tabTargets] == 0 {
		t.Fatalf("expected list to scroll")
	}
	requireWidths(t, view, 100)
	if lines := strings.Count(view, "\n") + 1; lines != 24 {
		t.Fatalf("view has %d lines, want 24", lines)
	}
	selected := m.state.List(state.KindTarget)[35].Value
	if !strings.Contains(view, selected) {
		t.Fatalf("selected row %q not visible:\n%s", selected, view)
	}
	sendRune(m, 'k')
	if m.cursors[tabTargets] != 34 {
		t.Fatalf("cursor did not move up")
	}
	// Wrap-around behavior.
	m.cursors[tabTargets] = 0
	sendKey(m, tea.KeyUp)
	if m.cursors[tabTargets] != 39 {
		t.Fatalf("expected wrap to last item, got %d", m.cursors[tabTargets])
	}
}

func TestResponsiveLayouts(t *testing.T) {
	m, _ := newTestModel(t, 100, 30)
	if _, err := m.state.AddTarget("10.10.10.10", "initial host", false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.state.AddDomain("corp.local", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.state.AddCredential("alice", "supersecret", "", false); err != nil {
		t.Fatal(err)
	}

	desktop := m.View()
	for _, want := range []string{"╭", "│", "COLLECTIONS", "ACTIVE", "▸ Targets", "LB_TARGET", "10.10.10.10", "1 entry"} {
		if !strings.Contains(desktop, want) {
			t.Fatalf("desktop view missing %q:\n%s", want, desktop)
		}
	}
	if lines := strings.Count(desktop, "\n") + 1; lines != 30 {
		t.Fatalf("desktop view has %d lines, want 30", lines)
	}
	requireWidths(t, desktop, 100)

	// Narrow terminals drop the sidebar and use compact tabs.
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	narrow := m.View()
	for _, want := range []string{"pentest environment & loot store", "Targets 1", "Domains 1", "Credentials 1", "LB_TARGET 10.10.10.10"} {
		if !strings.Contains(narrow, want) {
			t.Fatalf("narrow view missing %q:\n%s", want, narrow)
		}
	}
	if strings.Contains(narrow, "COLLECTIONS") {
		t.Fatalf("narrow view should not render the sidebar:\n%s", narrow)
	}
	if lines := strings.Count(narrow, "\n") + 1; lines != 20 {
		t.Fatalf("narrow view has %d lines, want 20", lines)
	}
	requireWidths(t, narrow, 60)

	// Just below the minimum size shows a clear message.
	m.Update(tea.WindowSizeMsg{Width: 59, Height: 20})
	if view := m.View(); !strings.Contains(view, "Terminal too small") {
		t.Fatalf("expected small terminal message, got %q", view)
	}
}

func TestUsesTerminalPaletteColors(t *testing.T) {
	old := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(old)
	lipgloss.SetColorProfile(termenv.TrueColor)

	// Even on a truecolor terminal the UI must emit classic 16-color SGR
	// sequences (90-97) rather than 256-color or RGB escapes, so terminal
	// themes can remap the palette.
	checks := map[string]struct {
		style lipgloss.Style
		seq   string
	}{
		"accent":  {accentStyle, "\x1b[1;95m"},
		"cyan":    {accent2Style, "\x1b[96m"},
		"green":   {greenStyle, "\x1b[92m"},
		"red":     {redStyle, "\x1b[91m"},
		"muted":   {mutedStyle, "\x1b[90m"},
		"section": {sectionTitleStyle, "\x1b[1;96m"},
	}
	for name, tc := range checks {
		out := tc.style.Render("x")
		if !strings.Contains(out, tc.seq) {
			t.Errorf("%s style output %q does not contain ANSI palette sequence %q", name, out, tc.seq)
		}
		if strings.Contains(out, "38;5;") || strings.Contains(out, "38;2;") {
			t.Errorf("%s style output %q must not use 256-color or RGB escapes", name, out)
		}
	}

	selected := selectedStyle.Render("x")
	if !strings.Contains(selected, "\x1b[1;7m") {
		t.Errorf("selected style should use reverse video, got %q", selected)
	}
	if strings.Contains(selected, "48;") || strings.Contains(selected, "38;") {
		t.Errorf("selected style should rely on terminal defaults, got %q", selected)
	}
}

func TestSidebarActiveSectionsHaveLineBreaks(t *testing.T) {
	m, _ := newTestModel(t, 100, 30)
	m.state.AddTarget("10.10.10.10", "", false)
	m.state.AddDomain("corp.local", "", false)
	m.state.AddCredential("alice", "secret", "", false)
	m.state.SetLHost("10.10.14.20")
	m.state.SetLPort("4444")

	lines := m.sidebarContent(18, 24)
	plain := make([]string, len(lines))
	for i, line := range lines {
		plain[i] = strings.TrimSpace(ansi.Strip(line))
	}
	start := -1
	for i, line := range plain {
		if line == "ACTIVE" {
			start = i
			break
		}
	}
	if start == -1 {
		t.Fatalf("ACTIVE section heading not found in %v", plain)
	}
	collections := -1
	for i, line := range plain {
		if line == "COLLECTIONS" {
			collections = i
			break
		}
	}
	if collections == -1 || collections+1 >= len(plain) || plain[collections+1] != "" {
		t.Fatalf("expected blank line under COLLECTIONS, got %v", plain)
	}
	if start == -1 || start+1 >= len(plain) || plain[start+1] != "" {
		t.Fatalf("expected blank line under ACTIVE, got %v", plain)
	}
	section := plain[start+1:]
	want := []string{
		"", "LB_TARGET", "10.10.10.10", "",
		"LB_DOMAIN", "corp.local", "",
		"LB_USER", "alice", "",
		"LHOST/LPORT", "10.10.14.20:4444",
	}
	if len(section) != len(want) {
		t.Fatalf("ACTIVE section = %#v, want %#v", section, want)
	}
	for i := range want {
		if section[i] != want[i] {
			t.Fatalf("ACTIVE section = %#v, want %#v", section, want)
		}
	}

	// At 80x24 the sidebar should remain readable and keep the same spacing.
	compact := m.sidebarContent(18, 18)
	compactPlain := make([]string, len(compact))
	for i, line := range compact {
		compactPlain[i] = strings.TrimSpace(ansi.Strip(line))
	}
	found := false
	for i, line := range compactPlain {
		if line == "ACTIVE" {
			found = true
			if i+2 >= len(compactPlain) || compactPlain[i+1] != "" || compactPlain[i+2] != "LB_TARGET" {
				t.Fatalf("compact ACTIVE section is not spaced: %v", compactPlain)
			}
		}
	}
	if !found {
		t.Fatalf("compact sidebar missing ACTIVE heading")
	}
	if compactPlain[len(compactPlain)-1] != "+1 more" {
		t.Fatalf("compact sidebar should indicate hidden active values: %v", compactPlain)
	}
}

func TestFooterRightAlignedHelpers(t *testing.T) {
	for _, width := range []int{60, 80, 100} {
		m, _ := newTestModel(t, width, 24)
		plain := ansi.Strip(m.View())
		lines := strings.Split(plain, "\n")
		helpLine := lines[len(lines)-2]
		if !strings.HasSuffix(helpLine, "D deactivate  N nuke") {
			t.Fatalf("width %d: footer helpers not right-aligned at end: %q", width, helpLine)
		}
		if got := ansi.StringWidth(helpLine); got != width-2 {
			t.Fatalf("width %d: footer line width = %d, want %d: %q", width, got, width-2, helpLine)
		}
	}

	// Same alignment when the collection list is focused.
	m, _ := newTestModel(t, 80, 24)
	enterList(t, m)
	plain := ansi.Strip(m.View())
	lines := strings.Split(plain, "\n")
	helpLine := lines[len(lines)-2]
	if !strings.HasSuffix(helpLine, "D deactivate  N nuke") {
		t.Fatalf("list footer helpers not right-aligned: %q", helpLine)
	}
	if got := ansi.StringWidth(helpLine); got != 78 {
		t.Fatalf("list footer line width = %d, want 78: %q", got, helpLine)
	}
}

func TestNestedFocusNavigation(t *testing.T) {
	m, _ := newTestModel(t, 100, 30)
	m.state.AddTarget("10.10.10.10", "one", false)
	m.state.AddTarget("10.10.10.25", "two", false)
	m.state.AddDomain("corp.local", "main AD", false)

	if m.focusList {
		t.Fatalf("initial focus should be on the collection sidebar")
	}
	if m.tab != tabTargets {
		t.Fatalf("initial collection should be Targets")
	}

	// Up/down and j/k move between collections while the sidebar is focused.
	sendRune(m, 'j')
	if m.tab != tabDomains {
		t.Fatalf("j should move to Domains, got %v", m.tab)
	}
	if m.cursors[tabTargets] != 0 {
		t.Fatalf("moving in the sidebar must not move the list cursor")
	}
	sendRune(m, 'k')
	if m.tab != tabTargets {
		t.Fatalf("k should move back to Targets, got %v", m.tab)
	}
	sendKey(m, tea.KeyUp)
	if m.tab != tabSettings {
		t.Fatalf("up at the first collection should wrap to Settings, got %v", m.tab)
	}
	sendKey(m, tea.KeyDown)
	if m.tab != tabTargets {
		t.Fatalf("down at Settings should wrap to Targets, got %v", m.tab)
	}

	// Right/l and left/h switch focus between the sidebar and list.
	sendRune(m, 'l')
	if !m.focusList {
		t.Fatalf("l should move focus into the collection list")
	}
	sendRune(m, 'l')
	if !m.focusList {
		t.Fatalf("l in the list should keep list focus")
	}
	sendRune(m, 'h')
	if m.focusList {
		t.Fatalf("h should move focus back to the sidebar")
	}
	sendRune(m, 'h')
	if m.focusList {
		t.Fatalf("h in the sidebar should keep sidebar focus")
	}
	sendKey(m, tea.KeyRight)
	if !m.focusList {
		t.Fatalf("right should move focus into the collection list")
	}
	sendKey(m, tea.KeyRight)
	if !m.focusList {
		t.Fatalf("right in the list should keep list focus")
	}
	sendKey(m, tea.KeyLeft)
	if m.focusList {
		t.Fatalf("left should move focus back to the sidebar")
	}
	sendKey(m, tea.KeyLeft)
	if m.focusList {
		t.Fatalf("left in the sidebar should keep sidebar focus")
	}

	// List actions are only active once focus is inside the collection list.
	sendRune(m, 'a')
	if m.modal != modalNone {
		t.Fatalf("a should not open an add form while the sidebar is focused")
	}
	sendRune(m, 'j')
	if m.tab != tabDomains {
		t.Fatalf("j should still navigate the sidebar")
	}
	sendRune(m, 'k')

	// Enter drills into the list; j/k now navigate entries.
	enterList(t, m)
	if m.tab != tabTargets {
		t.Fatalf("drilling into a list should keep the selected collection")
	}
	sendRune(m, 'j')
	if m.cursors[tabTargets] != 1 {
		t.Fatalf("j should move inside the target list, cursor=%d", m.cursors[tabTargets])
	}
	sendRune(m, 'k')
	if m.cursors[tabTargets] != 0 {
		t.Fatalf("k should move back up inside the target list")
	}
	sendRune(m, 'j')
	sendKey(m, tea.KeyEnter)
	if m.state.ActiveTarget == nil || *m.state.ActiveTarget != 2 {
		t.Fatalf("enter in the list should activate target #2")
	}
	if !m.focusList {
		t.Fatalf("activating an entry should keep focus in the list")
	}

	// Escape returns one level to the collection sidebar.
	sendKey(m, tea.KeyEsc)
	if m.focusList {
		t.Fatalf("escape should move focus back to the collection sidebar")
	}
	if m.tab != tabTargets || m.cursors[tabTargets] != 1 {
		t.Fatalf("collection and list cursor should be preserved after escape")
	}
	// Escape in the sidebar stays there rather than quitting.
	sendKey(m, tea.KeyEsc)
	if m.focusList {
		t.Fatalf("escape in the sidebar should not enter the list")
	}

	// Selecting another collection and opening its list works the same way.
	sendRune(m, 'j')
	if m.tab != tabDomains {
		t.Fatalf("expected Domains")
	}
	enterList(t, m)
	if m.cursors[tabDomains] != 0 {
		t.Fatalf("unexpected domain cursor")
	}
	sendKey(m, tea.KeyEnter)
	if m.state.ActiveDomain == nil || *m.state.ActiveDomain != 1 {
		t.Fatalf("expected domain to become active")
	}
	sendKey(m, tea.KeyEsc)
	if m.focusList {
		t.Fatalf("escape should return to the sidebar")
	}
}

func TestSettingsEncryptWithPassphrase(t *testing.T) {
	m, statePath := newTestModel(t, 100, 30)
	if _, err := m.state.AddTarget("10.10.10.10", "initial", false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.state.AddCredential("alice", "topsecret", "", false); err != nil {
		t.Fatal(err)
	}
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	selectSettingsEncryptionButton(t, m)

	view := m.View()
	for _, want := range []string{"Encrypt This Lootbox", "Encryption Status", "Not encrypted"} {
		if !strings.Contains(view, want) {
			t.Fatalf("settings view missing %q:\n%s", want, view)
		}
	}
	requireWidths(t, view, 100)

	sendKey(m, tea.KeyEnter)
	if m.modal != modalEncrypt || m.encrypt == nil {
		t.Fatalf("enter on Encrypt This Lootbox should open the encrypt modal")
	}
	modal := m.View()
	for _, want := range []string{"Encrypt This Lootbox", "Enter passphrase", "Use password file"} {
		if !strings.Contains(modal, want) {
			t.Fatalf("encrypt modal missing %q:\n%s", want, modal)
		}
	}
	requireWidths(t, modal, 100)

	// Empty passphrase is rejected without closing the modal.
	sendKey(m, tea.KeyEnter)
	if m.modal != modalEncrypt || m.encrypt.err == "" || !strings.Contains(m.encrypt.err, "passphrase cannot be empty") {
		t.Fatalf("expected empty passphrase error, modal=%v err=%q", m.modal, m.encrypt.err)
	}

	m.encrypt.input.SetValue("tui-passphrase")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone {
		t.Fatalf("successful encryption should close modal, err=%q", m.encrypt.err)
	}
	if !m.state.Encrypted() {
		t.Fatalf("state should be encrypted")
	}
	if !strings.Contains(m.message, "encrypted") {
		t.Fatalf("unexpected message %q", m.message)
	}
	view = m.View()
	if !strings.Contains(view, "Encrypted (AES-256-GCM)") {
		t.Fatalf("settings should show encrypted status:\n%s", view)
	}
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"topsecret", "10.10.10.10", `"targets"`} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("encrypted state leaked %q: %s", secret, raw)
		}
	}
	t.Setenv("LOOTBOX_PASSPHRASE", "tui-passphrase")
	t.Setenv("LOOTBOX_PASSPHRASE_FILE", "")
	loaded, err := state.Load(statePath)
	if err != nil || len(loaded.Credentials) != 1 || loaded.Credentials[0].Password != "topsecret" {
		t.Fatalf("encrypted state did not load: %v %+v", err, loaded)
	}

	// Pressing the button again reports it is already encrypted.
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone || !strings.Contains(m.message, "already encrypted") {
		t.Fatalf("expected already encrypted message, modal=%v msg=%q", m.modal, m.message)
	}
}

func TestSettingsEncryptWithPasswordFile(t *testing.T) {
	m, statePath := newTestModel(t, 100, 30)
	if _, err := m.state.AddCredential("alice", "file-secret", "", false); err != nil {
		t.Fatal(err)
	}
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	passFile := filepath.Join(filepath.Dir(statePath), "passphrase.txt")
	if err := os.WriteFile(passFile, []byte("file-passphrase\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(passFile, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	selectSettingsEncryptionButton(t, m)

	sendKey(m, tea.KeyEnter)
	if m.modal != modalEncrypt {
		t.Fatalf("expected encrypt modal")
	}
	if m.encrypt.method != 0 {
		t.Fatalf("expected passphrase method by default")
	}
	m.encrypt.input.SetValue("something")
	// Toggle to password file mode: input should clear and become visible.
	sendKey(m, tea.KeyTab)
	if m.encrypt.method != 1 {
		t.Fatalf("tab should switch to password file method")
	}
	if m.encrypt.input.Value() != "" {
		t.Fatalf("switching method should clear the input, got %q", m.encrypt.input.Value())
	}
	if m.encrypt.input.EchoMode == 1 {
		t.Fatalf("password file path should not be masked")
	}
	view := m.View()
	if !strings.Contains(view, "Password file") || !strings.Contains(view, "Use password file") {
		t.Fatalf("file mode modal missing labels:\n%s", view)
	}
	requireWidths(t, view, 100)

	// Group/world-readable passphrase files are refused (Unix permission bits).
	m.encrypt.input.SetValue(passFile)
	if runtime.GOOS != "windows" {
		sendKey(m, tea.KeyEnter)
		if m.modal != modalEncrypt || m.encrypt == nil || !strings.Contains(m.encrypt.err, "chmod 600") {
			t.Fatalf("expected permission error for passphrase file, modal=%v encrypt=%+v", m.modal, m.encrypt)
		}
		if m.state.Encrypted() {
			t.Fatalf("state should not be encrypted after error")
		}
		if err := os.Chmod(passFile, 0o600); err != nil {
			t.Fatal(err)
		}
		sendKey(m, tea.KeyTab)
		if m.encrypt.method != 0 {
			t.Fatalf("tab should switch back to passphrase method")
		}
		sendKey(m, tea.KeyTab)
		if m.encrypt.method != 1 {
			t.Fatalf("tab should switch to password file method")
		}
		m.encrypt.input.SetValue(passFile)
	}
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone {
		errMsg := ""
		if m.encrypt != nil {
			errMsg = m.encrypt.err
		}
		t.Fatalf("password file encryption failed: %q", errMsg)
	}
	if !m.state.Encrypted() {
		t.Fatalf("state should be encrypted")
	}
	raw, _ := os.ReadFile(statePath)
	if strings.Contains(string(raw), "file-secret") {
		t.Fatalf("encrypted state leaked password: %s", raw)
	}
	t.Setenv("LOOTBOX_PASSPHRASE", "")
	t.Setenv("LOOTBOX_PASSPHRASE_FILE", passFile)
	loaded, err := state.Load(statePath)
	if err != nil || len(loaded.Credentials) != 1 || loaded.Credentials[0].Password != "file-secret" {
		t.Fatalf("encrypted state did not load with passphrase file: %v", err)
	}

	// Escape cancels encryption in a fresh modal.
	m2, _ := newTestModel(t, 100, 30)
	selectSettingsEncryptionButton(t, m2)
	sendKey(m2, tea.KeyEnter)
	sendKey(m2, tea.KeyEsc)
	if m2.modal != modalNone || !strings.Contains(m2.message, "cancelled") {
		t.Fatalf("escape should cancel encryption modal, modal=%v msg=%q", m2.modal, m2.message)
	}
}

func selectSettingsEncryptionButton(t *testing.T, m *Model) {
	t.Helper()
	sendRune(m, '4')
	enterList(t, m)
	for i := 0; i < settingsRowEncrypt; i++ {
		sendRune(m, 'j')
	}
	if m.cursors[tabSettings] != settingsRowEncrypt {
		t.Fatalf("expected cursor on encryption button, got %d", m.cursors[tabSettings])
	}
}

func TestSettingsCreateAndSwitchLootboxes(t *testing.T) {
	m, statePath := newTestModel(t, 100, 30)
	if _, err := m.state.AddTarget("10.10.10.1", "default target", false); err != nil {
		t.Fatal(err)
	}
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	envPath := state.EnvFilePath(statePath)

	sendRune(m, '4')
	enterList(t, m)
	view := m.View()
	for _, want := range []string{"Lootbox", "Default", "[ Create new Lootbox ]", "[ Encrypt This Lootbox ]", "Encryption Status"} {
		if !strings.Contains(view, want) {
			t.Fatalf("settings view missing %q:\n%s", want, view)
		}
	}
	requireWidths(t, view, 100)

	// Navigate to Create new Lootbox and create one.
	sendRune(m, 'j')
	sendRune(m, 'j')
	sendRune(m, 'j')
	if m.cursors[tabSettings] != settingsRowCreate {
		t.Fatalf("expected cursor on create button, got %d", m.cursors[tabSettings])
	}
	sendKey(m, tea.KeyEnter)
	if m.modal != modalCreateLootbox {
		t.Fatalf("expected create lootbox modal")
	}
	modal := m.View()
	if !strings.Contains(modal, "Create New Lootbox") {
		t.Fatalf("unexpected create modal:\n%s", modal)
	}
	requireWidths(t, modal, 100)
	typeText(m, "Client A")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone {
		t.Fatalf("create modal should close, err=%q", m.createLootbox.err)
	}
	if m.workspace.ActiveName() != "Client A" {
		t.Fatalf("new lootbox should be active, got %q", m.workspace.ActiveName())
	}
	clientPath := filepath.Join(filepath.Dir(statePath), "lootbox-client-a.json")
	if m.statePath != clientPath {
		t.Fatalf("statePath = %q, want %q", m.statePath, clientPath)
	}
	if len(m.state.Targets) != 0 {
		t.Fatalf("new lootbox should be empty")
	}
	if _, err := os.Stat(envPath); !os.IsNotExist(err) {
		t.Fatalf("empty new lootbox should remove env file, stat err=%v", err)
	}
	if !strings.Contains(m.message, "Created and activated lootbox 'Client A'") {
		t.Fatalf("unexpected message %q", m.message)
	}
	if !strings.Contains(m.View(), "Client A") {
		t.Fatalf("settings should show new active lootbox")
	}

	// Add data to Client A and sync env.
	if _, err := m.state.AddTarget("10.10.10.2", "client target", false); err != nil {
		t.Fatal(err)
	}
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	envData, err := os.ReadFile(envPath)
	if err != nil || !strings.Contains(string(envData), "export LB_TARGET=10.10.10.2") {
		t.Fatalf("env file not updated for Client A: %v %s", err, envData)
	}

	// Open the lootbox dropdown and switch back to Default.
	m.cursors[tabSettings] = settingsRowLootbox
	sendKey(m, tea.KeyEnter)
	if m.modal != modalLootboxSelect {
		t.Fatalf("expected lootbox selector modal")
	}
	selView := m.View()
	for _, want := range []string{"Switch Lootbox", "Default", "Client A", "(active)"} {
		if !strings.Contains(selView, want) {
			t.Fatalf("selector missing %q:\n%s", want, selView)
		}
	}
	requireWidths(t, selView, 100)
	if m.lootboxSelect.cursor != 1 {
		t.Fatalf("selector should start on active lootbox, cursor=%d", m.lootboxSelect.cursor)
	}
	sendRune(m, 'k')
	if m.lootboxSelect.cursor != 0 {
		t.Fatalf("k should move selector up")
	}
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone {
		t.Fatalf("selector should close after switch, err=%q", m.lootboxSelect.err)
	}
	if m.workspace.ActiveName() != "Default" {
		t.Fatalf("Default should be active, got %q", m.workspace.ActiveName())
	}
	if m.statePath != statePath || len(m.state.Targets) != 1 || m.state.Targets[0].Value != "10.10.10.1" {
		t.Fatalf("Default state not loaded: path=%q targets=%+v", m.statePath, m.state.Targets)
	}
	envData, err = os.ReadFile(envPath)
	if err != nil || !strings.Contains(string(envData), "export LB_TARGET=10.10.10.1") || strings.Contains(string(envData), "10.10.10.2") {
		t.Fatalf("env file not updated for Default: %v %s", err, envData)
	}
	if !strings.Contains(m.message, "Switched to lootbox 'Default'") {
		t.Fatalf("unexpected message %q", m.message)
	}

	// Switch back to Client A using j navigation and Enter.
	m.cursors[tabSettings] = settingsRowLootbox
	sendKey(m, tea.KeyEnter)
	sendRune(m, 'j')
	sendKey(m, tea.KeyEnter)
	if m.workspace.ActiveName() != "Client A" || m.statePath != clientPath {
		t.Fatalf("Client A should be active again")
	}
	if len(m.state.Targets) != 1 || m.state.Targets[0].Value != "10.10.10.2" {
		t.Fatalf("Client A state not loaded: %+v", m.state.Targets)
	}
	envData, _ = os.ReadFile(envPath)
	if !strings.Contains(string(envData), "export LB_TARGET=10.10.10.2") {
		t.Fatalf("env file not updated for Client A: %s", envData)
	}

	// Duplicate names are rejected in the create dialog.
	m.cursors[tabSettings] = settingsRowCreate
	sendKey(m, tea.KeyEnter)
	m.createLootbox.input.SetValue("client a")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalCreateLootbox || !strings.Contains(m.createLootbox.err, "already exists") {
		t.Fatalf("expected duplicate name error, modal=%v err=%q", m.modal, m.createLootbox.err)
	}
	sendKey(m, tea.KeyEsc)
	if m.modal != modalNone {
		t.Fatalf("escape should cancel create dialog")
	}
}

func TestSwitchToEncryptedLootboxUnlocks(t *testing.T) {
	m, statePath := newTestModel(t, 100, 30)
	if _, err := m.state.AddTarget("10.10.10.1", "", false); err != nil {
		t.Fatal(err)
	}
	if err := m.save(); err != nil {
		t.Fatal(err)
	}

	// Create "Vault" through the settings menu; it becomes active and empty.
	sendRune(m, '4')
	enterList(t, m)
	m.cursors[tabSettings] = settingsRowCreate
	sendKey(m, tea.KeyEnter)
	typeText(m, "Vault")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone || m.workspace.ActiveName() != "Vault" {
		t.Fatalf("failed to create Vault lootbox: modal=%v active=%q", m.modal, m.workspace.ActiveName())
	}
	if _, err := m.state.AddCredential("alice", "vaultsecret", "", false); err != nil {
		t.Fatal(err)
	}
	if err := m.save(); err != nil {
		t.Fatal(err)
	}

	// Encrypt Vault via the settings button.
	m.cursors[tabSettings] = settingsRowEncrypt
	sendKey(m, tea.KeyEnter)
	if m.modal != modalEncrypt {
		t.Fatalf("expected encrypt modal")
	}
	m.encrypt.input.SetValue("vaultpass")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone || !m.state.Encrypted() {
		t.Fatalf("Vault encryption failed")
	}
	vaultPath := m.statePath
	if !strings.Contains(m.View(), "Encrypted (AES-256-GCM)") {
		t.Fatalf("settings should show encrypted status")
	}

	// Switch back to Default.
	m.cursors[tabSettings] = settingsRowLootbox
	sendKey(m, tea.KeyEnter)
	sendRune(m, 'k')
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone || m.workspace.ActiveName() != "Default" || m.statePath != statePath {
		t.Fatalf("failed to switch back to Default")
	}

	// Forget the cached passphrase and switch to Vault: the unlock prompt opens.
	delete(m.knownPass, "vault")
	t.Setenv("LOOTBOX_PASSPHRASE", "")
	t.Setenv("LOOTBOX_PASSPHRASE_FILE", "")
	m.cursors[tabSettings] = settingsRowLootbox
	sendKey(m, tea.KeyEnter)
	sendRune(m, 'j')
	sendKey(m, tea.KeyEnter)
	if m.modal != modalUnlock || m.unlock == nil {
		t.Fatalf("expected unlock modal for encrypted lootbox, modal=%v", m.modal)
	}
	view := m.View()
	for _, want := range []string{"Unlock Lootbox", "Vault", "passphrase"} {
		if !strings.Contains(view, want) {
			t.Fatalf("unlock modal missing %q:\n%s", want, view)
		}
	}
	requireWidths(t, view, 100)

	m.unlock.input.SetValue("wrongpass")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalUnlock || !strings.Contains(m.unlock.err, "wrong passphrase") {
		t.Fatalf("expected wrong passphrase error, modal=%v err=%q", m.modal, m.unlock.err)
	}
	m.unlock.input.SetValue("vaultpass")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNone {
		t.Fatalf("unlock should succeed and close modal, err=%q", m.unlock.err)
	}
	if m.workspace.ActiveName() != "Vault" || m.statePath != vaultPath || !m.state.Encrypted() {
		t.Fatalf("Vault should be active and encrypted, active=%q path=%q enc=%v", m.workspace.ActiveName(), m.statePath, m.state.Encrypted())
	}
	if len(m.state.Credentials) != 1 || m.state.Credentials[0].Password != "vaultsecret" {
		t.Fatalf("Vault contents not loaded: %+v", m.state.Credentials)
	}
	envData, err := os.ReadFile(state.EnvFilePath(statePath))
	if err != nil || !strings.Contains(string(envData), "export LB_PASS=vaultsecret") {
		t.Fatalf("env file should switch to Vault active values: %v %s", err, envData)
	}
	if !strings.Contains(m.message, "Switched to lootbox 'Vault'") {
		t.Fatalf("unexpected message %q", m.message)
	}
}

func TestDeactivateAndNukeShortcuts(t *testing.T) {
	m, statePath := newTestModel(t, 100, 30)
	m.state.AddTarget("10.10.10.10", "keep", false)
	m.state.AddDomain("corp.local", "", false)
	m.state.AddCredential("alice", "topsecret", "", false)
	m.state.SetLHost("10.10.14.20")
	m.state.SetLPort("4444")
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	envPath := state.EnvFilePath(statePath)
	if _, err := os.Stat(envPath); err != nil {
		t.Fatalf("env file should exist: %v", err)
	}

	// Deactivate: cancel first, then confirm.
	sendRune(m, 'D')
	if m.modal != modalDeactivate {
		t.Fatalf("D should open the deactivate confirmation")
	}
	dialog := m.View()
	requireWidths(t, dialog, 100)
	for _, want := range []string{"Deactivate environment?", "unset LB_TARGET", "remove the generated env file", "NOT be deleted"} {
		if !strings.Contains(dialog, want) {
			t.Fatalf("deactivate dialog missing %q:\n%s", want, dialog)
		}
	}
	sendRune(m, 'n')
	if m.modal != modalNone || m.message != "Deactivation cancelled" {
		t.Fatalf("deactivate should cancel: modal=%v msg=%q", m.modal, m.message)
	}
	if m.state.ActiveTarget == nil {
		t.Fatalf("cancel should not clear active target")
	}
	if _, err := os.Stat(envPath); err != nil {
		t.Fatalf("cancel should keep env file: %v", err)
	}

	sendRune(m, 'D')
	sendRune(m, 'y')
	if m.modal != modalNone {
		t.Fatalf("deactivate dialog should close")
	}
	if m.state.ActiveTarget != nil || m.state.ActiveDomain != nil || m.state.ActiveCredential != nil || m.state.LHost != "" || m.state.LPort != "" {
		t.Fatalf("deactivate should clear active environment")
	}
	if len(m.state.Targets) != 1 || len(m.state.Domains) != 1 || len(m.state.Credentials) != 1 {
		t.Fatalf("deactivate must keep stored entries")
	}
	if _, err := os.Stat(envPath); !os.IsNotExist(err) {
		t.Fatalf("deactivate should remove env file, stat err=%v", err)
	}
	if !strings.Contains(m.message, "deactivated") {
		t.Fatalf("unexpected deactivate message %q", m.message)
	}

	// Reactivate and recreate env file before testing nuke.
	m.state.Use(state.KindTarget, 1)
	if err := m.save(); err != nil {
		t.Fatal(err)
	}

	sendRune(m, 'N')
	if m.modal != modalNuke {
		t.Fatalf("N should open the nuke confirmation")
	}
	nuke := m.View()
	requireWidths(t, nuke, 100)
	for _, want := range []string{"NUKE lootbox?", "Type NUKE to confirm", "cannot be undone"} {
		if !strings.Contains(nuke, want) {
			t.Fatalf("nuke dialog missing %q:\n%s", want, nuke)
		}
	}
	sendKey(m, tea.KeyEsc)
	if m.modal != modalNone || m.message != "Nuke cancelled" {
		t.Fatalf("escape should cancel nuke: modal=%v msg=%q", m.modal, m.message)
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("cancelled nuke should keep state: %v", err)
	}

	// Wrong confirmation text does not nuke.
	sendRune(m, 'N')
	typeText(m, "nuke")
	sendKey(m, tea.KeyEnter)
	if m.modal != modalNuke || m.nuke == nil || !strings.Contains(m.nuke.err, "NUKE") {
		t.Fatalf("nuke should require exact confirmation, modal=%v", m.modal)
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("wrong confirmation must not delete state: %v", err)
	}

	// Exact confirmation deletes everything and quits.
	m.nuke.input.SetValue("")
	typeText(m, "NUKE")
	cmd := sendKey(m, tea.KeyEnter)
	if cmd == nil {
		t.Fatalf("successful nuke should quit the TUI")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Fatalf("successful nuke should return tea.Quit")
	}
	for _, path := range []string{statePath, envPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed after nuke, stat err=%v", path, err)
		}
	}
}

func TestHelpSmallTerminalAndQuit(t *testing.T) {
	m, _ := newTestModel(t, 80, 24)
	sendRune(m, '?')
	if m.modal != modalHelp {
		t.Fatalf("expected help modal")
	}
	help := m.View()
	for _, want := range []string{"Help & keybindings", "switch view", "reveal passwords", "deactivate env", "NUKE all data", "close help"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help missing %q:\n%s", want, help)
		}
	}
	requireWidths(t, help, 80)
	sendKey(m, tea.KeyEsc)
	if m.modal != modalNone {
		t.Fatalf("help should close on esc")
	}

	m.Update(tea.WindowSizeMsg{Width: 30, Height: 8})
	if view := m.View(); !strings.Contains(view, "Terminal too small") {
		t.Fatalf("unexpected small view: %q", view)
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cmd := sendRune(m, 'q')
	if cmd == nil {
		t.Fatalf("q should quit")
	}
	// In a form, q types a character rather than quitting.
	enterList(t, m)
	sendRune(m, 'a')
	cmd = sendRune(m, 'q')
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatalf("q inside form should not quit")
		}
	}
	if m.form.fields[0].Value() != "q" {
		t.Fatalf("q should be typed into the field, got %q", m.form.fields[0].Value())
	}
	sendKey(m, tea.KeyEsc)
	if m.modal != modalNone {
		t.Fatalf("esc should close the form")
	}
}

func TestEmptyCollectionsAndSettingsClear(t *testing.T) {
	m, _ := newTestModel(t, 80, 24)
	view := m.View()
	if !strings.Contains(view, "No targets yet") {
		t.Fatalf("empty state view missing hint:\n%s", view)
	}
	// Enter and delete on empty list should be safe no-ops.
	sendKey(m, tea.KeyEnter)
	sendRune(m, 'x')
	sendRune(m, 'e')
	if m.modal != modalNone {
		t.Fatalf("empty collection should not open modals")
	}
	sendRune(m, 'u')
	if m.message != "Cleared active target" {
		t.Fatalf("unexpected message %q", m.message)
	}
}
