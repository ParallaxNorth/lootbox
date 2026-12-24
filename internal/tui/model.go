// Package tui implements the interactive terminal UI for lootbox.
package tui

import (
	"fmt"
	"strings"

	"github.com/ParallaxNorth/lootbox/internal/state"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type tabID int

const (
	tabHosts tabID = iota
	tabCredentials
	tabSettings
	tabCount
)

type modalID int

const (
	modalNone modalID = iota
	modalForm
	modalConfirm
	modalDeactivate
	modalNuke
	modalEncrypt
	modalLootboxSelect
	modalCreateLootbox
	modalUnlock
	modalCombine
	modalCopy
	modalHelp
)

type formMode int

const (
	formAdd formMode = iota
	formNote
	formSetting
)

const (
	settingsRowLHost = iota
	settingsRowLPort
	settingsRowLootbox
	settingsRowCreate
	settingsRowEncrypt
	settingsRowCount
)

type fieldSpec struct {
	label       string
	placeholder string
	value       string
	password    bool
}

type formState struct {
	title   string
	mode    formMode
	kind    state.Kind
	editID  int
	setting string
	labels  []string
	fields  []textinput.Model
	focus   int
	err     string
}

type confirmState struct {
	title   string
	body    string
	setting string
	kind    state.Kind
	id      int
}

type nukeState struct {
	input textinput.Model
	err   string
}

type encryptState struct {
	method int // 0 = enter passphrase, 1 = use passphrase file
	input  textinput.Model
	err    string
}

type lootboxSelectState struct {
	items  []state.Lootbox
	cursor int
	err    string
}

type createLootboxState struct {
	input textinput.Model
	err   string
}

type unlockState struct {
	target state.Lootbox
	input  textinput.Model
	err    string
}

type combineSelectState struct {
	source     state.Item
	candidates []state.Item
	cursor     int
	err        string
}

type copyField struct {
	label     string
	value     string
	sensitive bool
}

type copyState struct {
	fields []copyField
	cursor int
	err    string
}

var clipboardWriteAll = clipboard.WriteAll

// Model is the Bubble Tea model for the lootbox TUI.
type Model struct {
	state     *state.State
	statePath string
	workspace *state.Workspace
	knownPass map[string]string

	width  int
	height int
	tab    tabID
	// focusList is false when the sidebar collection picker has focus and
	// true when focus is inside the selected collection's entry list.
	focusList bool

	cursors [tabCount]int
	offsets [tabCount]int

	reveal  bool
	message string
	isError bool

	modal         modalID
	form          *formState
	confirm       *confirmState
	nuke          *nukeState
	encrypt       *encryptState
	lootboxSelect *lootboxSelectState
	createLootbox *createLootboxState
	unlock        *unlockState
	combine       *combineSelectState
	copy          *copyState
}

// New creates a TUI model for the given state. It opens the workspace rooted
// at statePath for settings/multi-lootbox controls.
func New(s *state.State, statePath string) *Model {
	ws, _ := state.OpenWorkspaceAt(statePath)
	return NewWithWorkspace(s, statePath, ws)
}

// NewWithWorkspace creates a TUI model using an existing workspace.
func NewWithWorkspace(s *state.State, statePath string, ws *state.Workspace) *Model {
	return &Model{
		state:     s,
		statePath: statePath,
		workspace: ws,
		knownPass: map[string]string{},
		width:     80,
		height:    24,
	}
}

// Run starts the interactive TUI.
func Run(s *state.State, statePath string) error {
	ws, err := state.OpenWorkspace()
	if err != nil {
		return err
	}
	program := tea.NewProgram(NewWithWorkspace(s, statePath, ws), tea.WithAltScreen())
	_, err = program.Run()
	return err
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	return nil
}

// Colors use the terminal's 16-color ANSI palette so custom terminal themes
// are applied automatically. Selected rows use reverse video (the terminal's
// default foreground/background) to remain readable in any theme.
var (
	accentColor = lipgloss.Color("13") // bright magenta
	accent2     = lipgloss.Color("14") // bright cyan
	greenColor  = lipgloss.Color("10") // bright green
	redColor    = lipgloss.Color("9")  // bright red
	mutedColor  = lipgloss.Color("8")  // bright black / dim gray
	borderColor = lipgloss.Color("8")
)

var (
	accentStyle       = lipgloss.NewStyle().Foreground(accentColor).Bold(true)
	accent2Style      = lipgloss.NewStyle().Foreground(accent2)
	greenStyle        = lipgloss.NewStyle().Foreground(greenColor)
	redStyle          = lipgloss.NewStyle().Foreground(redColor)
	mutedStyle        = lipgloss.NewStyle().Foreground(mutedColor)
	mutedBoldStyle    = lipgloss.NewStyle().Foreground(mutedColor).Bold(true)
	mutedItalicStyle  = lipgloss.NewStyle().Foreground(mutedColor).Italic(true)
	sectionTitleStyle = lipgloss.NewStyle().Foreground(accent2).Bold(true)
	textStyle         = lipgloss.NewStyle()
	boldTextStyle     = lipgloss.NewStyle().Bold(true)
	keyStyle          = lipgloss.NewStyle().Foreground(accent2).Bold(true)
	selectedStyle     = lipgloss.NewStyle().Reverse(true).Bold(true)
	selectedNoteStyle = lipgloss.NewStyle().Reverse(true).Italic(true)
	navSelectedStyle  = lipgloss.NewStyle().Reverse(true).Bold(true)
	tabActiveStyle    = lipgloss.NewStyle().Reverse(true).Bold(true).Padding(0, 1)
	tabInactiveStyle  = lipgloss.NewStyle().Foreground(mutedColor).Padding(0, 1)
	labelStyle        = lipgloss.NewStyle().Foreground(accentColor).Bold(true)
	hintStyle         = lipgloss.NewStyle().Foreground(mutedColor)
	errorStyle        = lipgloss.NewStyle().Foreground(redColor).Bold(true)
	dangerStyle       = lipgloss.NewStyle().Foreground(redColor).Bold(true)
	warningStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Bold(true)
	okStyle           = lipgloss.NewStyle().Foreground(greenColor)
)

const (
	minTermWidth  = 60
	minTermHeight = 20
	sidebarWidth  = 24
	panelGap      = 2
)

func (m *Model) modalContentWidth() int {
	width := m.width - 16
	if width < 38 {
		width = 38
	}
	if width > 64 {
		width = 64
	}
	return width
}

func tabKind(t tabID) (state.Kind, bool) {
	switch t {
	case tabHosts:
		return state.KindHost, true
	case tabCredentials:
		return state.KindCredential, true
	default:
		return "", false
	}
}

func tabName(t tabID) string {
	switch t {
	case tabHosts:
		return "Hosts"
	case tabCredentials:
		return "Credentials"
	default:
		return "Settings"
	}
}

func (m *Model) tabRowCount(t tabID) int {
	if kind, ok := tabKind(t); ok {
		return len(m.state.List(kind))
	}
	return settingsRowCount
}

func (m *Model) clampCursors() {
	for t := tabID(0); t < tabCount; t++ {
		count := m.tabRowCount(t)
		if count == 0 {
			m.cursors[t] = 0
			m.offsets[t] = 0
			continue
		}
		if m.cursors[t] >= count {
			m.cursors[t] = count - 1
		}
		if m.cursors[t] < 0 {
			m.cursors[t] = 0
		}
	}
}

func (m *Model) setMessage(msg string, isErr bool) {
	m.message = state.Sanitize(msg)
	m.isError = isErr
}

// describe formats an item for UI messages, masking credentials unless the
// user has explicitly revealed passwords.
func (m *Model) describe(kind state.Kind, item state.Item) string {
	if kind == state.KindCredential && !m.reveal {
		masked := item
		if masked.Password != "" {
			masked.Password = "••••••••"
		}
		if masked.Hash != "" {
			masked.Hash = "••••••••"
		}
		return state.Describe(kind, masked)
	}
	return state.Describe(kind, item)
}

func (m *Model) save() error {
	return state.Save(m.state, m.statePath)
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.clampCursors()
		if m.modal == modalForm && m.form != nil {
			for i := range m.form.fields {
				m.form.fields[i].Width = max(1, m.modalContentWidth()-2)
			}
		}
		if m.modal == modalNuke && m.nuke != nil {
			m.nuke.input.Width = max(1, m.modalContentWidth()-2)
		}
		if m.modal == modalEncrypt && m.encrypt != nil {
			m.encrypt.input.Width = max(1, m.modalContentWidth()-2)
		}
		if m.modal == modalCreateLootbox && m.createLootbox != nil {
			m.createLootbox.input.Width = max(1, m.modalContentWidth()-2)
		}
		if m.modal == modalUnlock && m.unlock != nil {
			m.unlock.input.Width = max(1, m.modalContentWidth()-2)
		}
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.modal {
		case modalHelp:
			return m.handleHelpKey(msg)
		case modalConfirm:
			return m.handleConfirmKey(msg)
		case modalDeactivate:
			return m.handleDeactivateKey(msg)
		case modalNuke:
			return m.handleNukeKey(msg)
		case modalEncrypt:
			return m.handleEncryptKey(msg)
		case modalLootboxSelect:
			return m.handleLootboxSelectKey(msg)
		case modalCreateLootbox:
			return m.handleCreateLootboxKey(msg)
		case modalUnlock:
			return m.handleUnlockKey(msg)
		case modalCombine:
			return m.handleCombineKey(msg)
		case modalCopy:
			return m.handleCopyKey(msg)
		case modalForm:
			return m.handleFormKey(msg)
		default:
			return m.handleNormalKey(msg)
		}

	default:
		if m.modal == modalForm && m.form != nil && len(m.form.fields) > 0 {
			idx := m.form.focus
			if idx >= 0 && idx < len(m.form.fields) {
				updated, cmd := m.form.fields[idx].Update(msg)
				m.form.fields[idx] = updated
				return m, cmd
			}
		}
		if m.modal == modalNuke && m.nuke != nil {
			updated, cmd := m.nuke.input.Update(msg)
			m.nuke.input = updated
			return m, cmd
		}
		if m.modal == modalEncrypt && m.encrypt != nil {
			updated, cmd := m.encrypt.input.Update(msg)
			m.encrypt.input = updated
			return m, cmd
		}
		if m.modal == modalCreateLootbox && m.createLootbox != nil {
			updated, cmd := m.createLootbox.input.Update(msg)
			m.createLootbox.input = updated
			return m, cmd
		}
		if m.modal == modalUnlock && m.unlock != nil {
			updated, cmd := m.unlock.input.Update(msg)
			m.unlock.input = updated
			return m, cmd
		}
	}
	return m, nil
}

func (m *Model) handleNormalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "q":
		return m, tea.Quit
	case "?":
		m.modal = modalHelp
		return m, nil
	case "D":
		m.openDeactivate()
		return m, nil
	case "N":
		return m, m.openNuke()
	case "tab":
		m.selectTab((m.tab + 1) % tabCount)
		return m, nil
	case "shift+tab":
		m.selectTab((m.tab - 1 + tabCount) % tabCount)
		return m, nil
	case "1":
		m.selectTab(tabHosts)
		return m, nil
	case "2":
		m.selectTab(tabCredentials)
		return m, nil
	case "3":
		m.selectTab(tabSettings)
		return m, nil
	case "right", "l":
		m.focusList = true
		return m, nil
	case "left", "h":
		m.focusList = false
		return m, nil
	}

	if !m.focusList {
		// Collection picker: move between collections. Enter drills into the
		// selected collection's list.
		switch key {
		case "up", "k":
			m.selectTab((m.tab - 1 + tabCount) % tabCount)
		case "down", "j":
			m.selectTab((m.tab + 1) % tabCount)
		case "enter":
			m.focusList = true
		case "esc":
			m.setMessage("Press enter to open "+tabName(m.tab), false)
		}
		return m, nil
	}

	switch key {
	case "esc":
		m.focusList = false
		return m, nil
	case "up", "k":
		m.moveCursor(-1)
		return m, nil
	case "down", "j":
		m.moveCursor(1)
		return m, nil
	case "a":
		return m, m.openAdd()
	case "c":
		return m, m.openCombine()
	case "y":
		return m, m.openCopy()
	case "e":
		return m, m.openEdit()
	case "enter":
		return m, m.activateSelected()
	case "x", "d":
		return m, m.requestClear()
	case "u":
		m.unsetSelected()
		return m, nil
	case "p":
		m.reveal = !m.reveal
		if m.reveal {
			m.setMessage("Passwords revealed", false)
		} else {
			m.setMessage("Passwords hidden", false)
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) selectTab(t tabID) {
	m.tab = t
	m.clampCursors()
}

func (m *Model) moveCursor(delta int) {
	count := m.tabRowCount(m.tab)
	if count == 0 {
		return
	}
	cur := (m.cursors[m.tab] + delta + count) % count
	m.cursors[m.tab] = cur
}

func (m *Model) selectedItem() (state.Item, bool) {
	kind, ok := tabKind(m.tab)
	if !ok {
		return state.Item{}, false
	}
	entries := m.state.List(kind)
	idx := m.cursors[m.tab]
	if idx < 0 || idx >= len(entries) {
		return state.Item{}, false
	}
	return entries[idx], true
}

func (m *Model) openAdd() tea.Cmd {
	kind, ok := tabKind(m.tab)
	if !ok {
		m.setMessage("Switch to a collection tab to add entries", true)
		return nil
	}
	title := "Add " + kind.Label()
	var specs []fieldSpec
	if kind == state.KindCredential {
		specs = []fieldSpec{
			{label: "Username", placeholder: "username"},
			{label: "Password", placeholder: "optional", password: true},
			{label: "Hash", placeholder: "optional (NTLM/bcrypt/etc.)"},
			{label: "Domain", placeholder: "optional (AD domain)"},
			{label: "Note", placeholder: "optional"},
		}
	} else {
		specs = []fieldSpec{
			{label: "IP address", placeholder: "optional (e.g. 10.10.10.10)"},
			{label: "URL", placeholder: "optional (e.g. https://example.com or example.com)"},
			{label: "Note", placeholder: "optional"},
		}
	}
	return m.openForm(title, formAdd, kind, 0, "", specs)
}

func (m *Model) openEdit() tea.Cmd {
	if m.tab == tabSettings {
		switch m.cursors[tabSettings] {
		case settingsRowLootbox:
			return m.openLootboxSelect()
		case settingsRowCreate:
			return m.openCreateLootbox()
		case settingsRowEncrypt:
			return m.openEncryptForm()
		}
		setting := "lhost"
		label := "LHOST"
		value := m.state.LHost
		if m.cursors[tabSettings] == settingsRowLPort {
			setting = "lport"
			label = "LPORT"
			value = state.Sanitize(m.state.LPort)
		} else {
			value = state.Sanitize(value)
		}
		return m.openForm("Edit "+label, formSetting, "", 0, setting, []fieldSpec{
			{label: label, placeholder: "blank clears", value: value},
		})
	}
	item, ok := m.selectedItem()
	if !ok {
		return nil
	}
	kind, _ := tabKind(m.tab)
	return m.openForm(fmt.Sprintf("Note for %s #%d", kind.Label(), item.ID), formNote, kind, item.ID, "", []fieldSpec{
		{label: "Note", placeholder: "optional (blank clears)", value: state.Sanitize(item.Note)},
	})
}

func (m *Model) openForm(title string, mode formMode, kind state.Kind, editID int, setting string, specs []fieldSpec) tea.Cmd {
	form := &formState{
		title:   title,
		mode:    mode,
		kind:    kind,
		editID:  editID,
		setting: setting,
		labels:  make([]string, len(specs)),
		fields:  make([]textinput.Model, len(specs)),
		focus:   0,
	}
	width := m.modalContentWidth()
	for i, spec := range specs {
		input := textinput.New()
		input.Prompt = "› "
		input.PromptStyle = accent2Style
		input.TextStyle = textStyle
		input.PlaceholderStyle = mutedStyle
		input.Placeholder = spec.placeholder
		input.CharLimit = 0
		input.Width = max(1, width-2)
		if spec.password {
			input.EchoMode = textinput.EchoPassword
			input.EchoCharacter = '•'
		}
		input.SetValue(spec.value)
		input.CursorEnd()
		form.labels[i] = spec.label
		form.fields[i] = input
	}
	m.modal = modalForm
	m.form = form
	return m.focusFormField(0)
}

func (m *Model) focusFormField(idx int) tea.Cmd {
	if m.form == nil || len(m.form.fields) == 0 {
		return nil
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(m.form.fields) {
		idx = len(m.form.fields) - 1
	}
	for i := range m.form.fields {
		m.form.fields[i].Blur()
	}
	m.form.focus = idx
	m.form.fields[idx].Width = max(1, m.modalContentWidth()-2)
	return m.form.fields[idx].Focus()
}

func (m *Model) closeModal() {
	m.modal = modalNone
	m.form = nil
	m.confirm = nil
	m.nuke = nil
	m.encrypt = nil
	m.lootboxSelect = nil
	m.createLootbox = nil
	m.unlock = nil
	m.combine = nil
	m.copy = nil
}

func (m *Model) openDeactivate() {
	m.modal = modalDeactivate
	m.confirm = &confirmState{
		title: "Deactivate environment?",
		body: "This will unset LB_IP, LB_URL, LB_USER, LB_PASS, LHOST, and LPORT " +
			"and remove the generated env file. Your stored hosts and credentials " +
			"will NOT be deleted.",
	}
}

func (m *Model) handleDeactivateKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		m.closeModal()
		if err := state.Deactivate(m.state, m.statePath); err != nil {
			m.setMessage(err.Error(), true)
		} else {
			m.setMessage("Environment deactivated (stored entries kept)", false)
		}
	case "n", "N", "esc", "enter", "q":
		m.closeModal()
		m.setMessage("Deactivation cancelled", false)
	}
	return m, nil
}

func (m *Model) openNuke() tea.Cmd {
	input := textinput.New()
	input.Prompt = "› "
	input.PromptStyle = accent2Style
	input.TextStyle = textStyle
	input.PlaceholderStyle = mutedStyle
	input.Placeholder = "NUKE"
	input.CharLimit = 0
	input.Width = max(1, m.modalContentWidth()-2)
	cmd := input.Focus()
	m.modal = modalNuke
	m.nuke = &nukeState{input: input}
	return cmd
}

func (m *Model) handleNukeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := m.nuke
	if n == nil {
		m.closeModal()
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.closeModal()
		m.setMessage("Nuke cancelled", false)
		return m, nil
	case "enter":
		if strings.TrimSpace(n.input.Value()) != "NUKE" {
			n.err = "Type NUKE exactly to confirm"
			return m, nil
		}
		nukePath := m.statePath
		if m.workspace != nil {
			nukePath = m.workspace.BasePath
		}
		if err := state.Nuke(nukePath); err != nil {
			n.err = err.Error()
			return m, nil
		}
		m.closeModal()
		return m, tea.Quit
	}
	n.err = ""
	updated, cmd := n.input.Update(msg)
	n.input = updated
	return m, cmd
}

func (m *Model) handleHelpKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "?", "q", "enter":
		m.closeModal()
	}
	return m, nil
}

func (m *Model) handleConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "y", "Y":
		conf := m.confirm
		m.closeModal()
		if conf == nil {
			return m, nil
		}
		if conf.setting != "" {
			label := strings.ToUpper(conf.setting)
			if conf.setting == "lhost" {
				m.state.ClearLHost()
			} else {
				m.state.ClearLPort()
			}
			if err := m.save(); err != nil {
				m.setMessage(err.Error(), true)
			} else {
				m.setMessage("Cleared "+label, false)
			}
			return m, nil
		}
		item, err := m.state.Delete(conf.kind, conf.id)
		if err != nil {
			m.setMessage(err.Error(), true)
			return m, nil
		}
		m.clampCursors()
		if err := m.save(); err != nil {
			m.setMessage(err.Error(), true)
		} else {
			m.setMessage(fmt.Sprintf("Deleted %s #%d", conf.kind.Label(), item.ID), false)
		}
		return m, nil
	case "n", "N", "esc", "enter", "q":
		conf := m.confirm
		m.closeModal()
		if conf != nil && conf.setting == "" {
			m.setMessage("Delete cancelled", false)
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) openEncryptForm() tea.Cmd {
	if m.state.Encrypted() {
		m.setMessage("Lootbox is already encrypted", false)
		return nil
	}
	input := textinput.New()
	input.Prompt = "› "
	input.PromptStyle = accent2Style
	input.TextStyle = textStyle
	input.PlaceholderStyle = mutedStyle
	input.EchoMode = textinput.EchoPassword
	input.EchoCharacter = '•'
	input.Placeholder = "passphrase"
	input.CharLimit = 0
	input.Width = max(1, m.modalContentWidth()-2)
	cmd := input.Focus()
	m.modal = modalEncrypt
	m.encrypt = &encryptState{method: 0, input: input}
	return cmd
}

func (m *Model) setEncryptMethod(method int) tea.Cmd {
	e := m.encrypt
	if e == nil {
		return nil
	}
	e.method = method
	e.err = ""
	e.input.SetValue("")
	if method == 0 {
		e.input.EchoMode = textinput.EchoPassword
		e.input.EchoCharacter = '•'
		e.input.Placeholder = "passphrase"
	} else {
		e.input.EchoMode = textinput.EchoNormal
		e.input.Placeholder = "path to passphrase file"
	}
	return e.input.Focus()
}

func (m *Model) handleEncryptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	e := m.encrypt
	if e == nil {
		m.closeModal()
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.closeModal()
		m.setMessage("Encryption cancelled", false)
		return m, nil
	case "tab", "shift+tab", "up", "down":
		return m, m.setEncryptMethod(1 - e.method)
	case "enter":
		m.submitEncrypt()
		return m, nil
	}
	e.err = ""
	updated, cmd := e.input.Update(msg)
	e.input = updated
	return m, cmd
}

func (m *Model) submitEncrypt() {
	e := m.encrypt
	if e == nil {
		return
	}
	var passphrase string
	var err error
	if e.method == 0 {
		passphrase = e.input.Value()
		err = state.EncryptWithPassphrase(m.state, m.statePath, passphrase)
	} else {
		path := strings.TrimSpace(e.input.Value())
		if path == "" {
			e.err = "Password file path cannot be empty"
			return
		}
		passphrase, err = state.ReadPassphraseFile(path)
		if err == nil {
			err = state.EncryptWithPassphrase(m.state, m.statePath, passphrase)
		}
	}
	if err != nil {
		e.err = err.Error()
		return
	}
	if ws, wsErr := m.ensureWorkspace(); wsErr == nil {
		m.knownPass[ws.ActiveID()] = passphrase
	}
	m.closeModal()
	m.setMessage("Lootbox encrypted (AES-256-GCM)", false)
}

func (m *Model) activeLootboxName() string {
	if m.workspace != nil {
		return state.Sanitize(m.workspace.ActiveName())
	}
	return "Default"
}

func (m *Model) ensureWorkspace() (*state.Workspace, error) {
	if m.workspace != nil {
		return m.workspace, nil
	}
	ws, err := state.OpenWorkspaceAt(m.statePath)
	if err != nil {
		return nil, err
	}
	m.workspace = ws
	return ws, nil
}

func (m *Model) resetCollectionView() {
	for i := range m.cursors {
		m.cursors[i] = 0
		m.offsets[i] = 0
	}
	m.reveal = false
}

func (m *Model) openLootboxSelect() tea.Cmd {
	ws, err := m.ensureWorkspace()
	if err != nil {
		m.setMessage(err.Error(), true)
		return nil
	}
	items := ws.Lootboxes()
	cursor := 0
	active := ws.ActiveID()
	for i, lb := range items {
		if lb.ID == active {
			cursor = i
			break
		}
	}
	m.modal = modalLootboxSelect
	m.lootboxSelect = &lootboxSelectState{items: items, cursor: cursor}
	return nil
}

func (m *Model) beginSwitchLootbox(lb state.Lootbox) (tea.Cmd, error) {
	ws, err := m.ensureWorkspace()
	if err != nil {
		return nil, err
	}
	path := ws.PathFor(lb.ID)
	encrypted, err := state.IsEncryptedFile(path)
	if err != nil {
		return nil, err
	}
	if encrypted {
		pass := m.knownPass[lb.ID]
		if pass == "" {
			envPass, ok, err := state.PassphraseFromEnv()
			if err != nil {
				return nil, err
			}
			if ok && envPass != "" {
				pass = envPass
			}
		}
		if pass == "" {
			return m.openUnlockModal(lb), nil
		}
		loaded, err := state.LoadWithPassphrase(path, pass)
		if err != nil {
			return nil, err
		}
		if err := m.activateLoadedLootbox(lb, loaded, pass); err != nil {
			return nil, err
		}
		return nil, nil
	}
	loaded, err := state.LoadWithPassphrase(path, "")
	if err != nil {
		return nil, err
	}
	if err := m.activateLoadedLootbox(lb, loaded, ""); err != nil {
		return nil, err
	}
	return nil, nil
}

func (m *Model) activateLoadedLootbox(lb state.Lootbox, loaded *state.State, passphrase string) error {
	ws, err := m.ensureWorkspace()
	if err != nil {
		return err
	}
	oldActive := ws.ActiveID()
	path := ws.PathFor(lb.ID)
	if lb.ID != oldActive {
		if _, err := ws.SetActive(lb.ID); err != nil {
			return err
		}
	}
	if err := state.SyncEnvFile(loaded, path); err != nil {
		if lb.ID != oldActive {
			_, _ = ws.SetActive(oldActive)
		}
		return err
	}
	if passphrase != "" {
		m.knownPass[lb.ID] = passphrase
	}
	m.state = loaded
	m.statePath = path
	m.resetCollectionView()
	return nil
}

func (m *Model) handleLootboxSelectKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	sel := m.lootboxSelect
	if sel == nil || len(sel.items) == 0 {
		m.closeModal()
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.closeModal()
		m.setMessage("Lootbox switch cancelled", false)
	case "up", "k":
		sel.cursor = (sel.cursor - 1 + len(sel.items)) % len(sel.items)
		sel.err = ""
	case "down", "j":
		sel.cursor = (sel.cursor + 1) % len(sel.items)
		sel.err = ""
	case "enter":
		lb := sel.items[sel.cursor]
		ws, err := m.ensureWorkspace()
		if err != nil {
			sel.err = err.Error()
			return m, nil
		}
		if lb.ID == ws.ActiveID() {
			m.closeModal()
			m.setMessage(fmt.Sprintf("Lootbox '%s' is already active", state.Sanitize(lb.Name)), false)
			return m, nil
		}
		cmd, err := m.beginSwitchLootbox(lb)
		if err != nil {
			sel.err = err.Error()
			return m, nil
		}
		if m.modal == modalUnlock {
			return m, cmd
		}
		m.closeModal()
		m.setMessage(fmt.Sprintf("Switched to lootbox '%s'", state.Sanitize(lb.Name)), false)
		return m, cmd
	}
	return m, nil
}

func (m *Model) openUnlockModal(lb state.Lootbox) tea.Cmd {
	input := textinput.New()
	input.Prompt = "› "
	input.PromptStyle = accent2Style
	input.TextStyle = textStyle
	input.PlaceholderStyle = mutedStyle
	input.EchoMode = textinput.EchoPassword
	input.EchoCharacter = '•'
	input.Placeholder = "passphrase"
	input.CharLimit = 0
	input.Width = max(1, m.modalContentWidth()-2)
	cmd := input.Focus()
	m.modal = modalUnlock
	m.lootboxSelect = nil
	m.unlock = &unlockState{target: lb, input: input}
	return cmd
}

func (m *Model) handleUnlockKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	u := m.unlock
	if u == nil {
		m.closeModal()
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.closeModal()
		m.setMessage("Lootbox switch cancelled", false)
		return m, nil
	case "enter":
		pass := u.input.Value()
		if pass == "" {
			u.err = "passphrase cannot be empty"
			return m, nil
		}
		ws, err := m.ensureWorkspace()
		if err != nil {
			u.err = err.Error()
			return m, nil
		}
		path := ws.PathFor(u.target.ID)
		loaded, err := state.LoadWithPassphrase(path, pass)
		if err != nil {
			u.err = err.Error()
			return m, nil
		}
		if err := m.activateLoadedLootbox(u.target, loaded, pass); err != nil {
			u.err = err.Error()
			return m, nil
		}
		lb := u.target
		m.closeModal()
		m.setMessage(fmt.Sprintf("Switched to lootbox '%s'", state.Sanitize(lb.Name)), false)
		return m, nil
	}
	u.err = ""
	updated, cmd := u.input.Update(msg)
	u.input = updated
	return m, cmd
}

func (m *Model) openCombine() tea.Cmd {
	if m.tab != tabHosts {
		m.setMessage("Combine is only available for hosts", true)
		return nil
	}
	item, ok := m.selectedItem()
	if !ok {
		return nil
	}
	candidates := m.state.CombineCandidates(item.ID)
	if len(candidates) == 0 {
		if item.IP != "" && item.URL != "" {
			m.setMessage(fmt.Sprintf("Host #%d already has an IP and a URL", item.ID), false)
		} else {
			m.setMessage(fmt.Sprintf("No compatible host to combine with host #%d", item.ID), true)
		}
		return nil
	}
	m.modal = modalCombine
	m.combine = &combineSelectState{source: item, candidates: candidates}
	return nil
}

func (m *Model) openCopy() tea.Cmd {
	if m.tab == tabSettings {
		m.setMessage("No collection entry selected to copy", false)
		return nil
	}
	kind, ok := tabKind(m.tab)
	if !ok {
		return nil
	}
	item, ok := m.selectedItem()
	if !ok {
		return nil
	}
	var fields []copyField
	if kind == state.KindHost {
		if item.IP != "" {
			fields = append(fields, copyField{label: "IP", value: item.IP})
		}
		if item.URL != "" {
			fields = append(fields, copyField{label: "URL", value: item.URL})
		}
		if item.Note != "" {
			fields = append(fields, copyField{label: "Note", value: item.Note})
		}
	} else {
		if item.Username != "" {
			fields = append(fields, copyField{label: "Username", value: item.Username})
		}
		if item.Domain != "" {
			fields = append(fields, copyField{label: "Domain", value: item.Domain})
		}
		if item.Password != "" {
			fields = append(fields, copyField{label: "Password", value: item.Password, sensitive: true})
		}
		if item.Hash != "" {
			fields = append(fields, copyField{label: "Hash", value: item.Hash, sensitive: true})
		}
		if item.Note != "" {
			fields = append(fields, copyField{label: "Note", value: item.Note})
		}
	}
	if len(fields) == 0 {
		m.setMessage("No filled fields to copy", false)
		return nil
	}
	m.modal = modalCopy
	m.copy = &copyState{fields: fields}
	return nil
}

func (m *Model) handleCopyKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	c := m.copy
	if c == nil || len(c.fields) == 0 {
		m.closeModal()
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.closeModal()
		m.setMessage("Copy cancelled", false)
	case "up", "k":
		c.cursor = (c.cursor - 1 + len(c.fields)) % len(c.fields)
		c.err = ""
	case "down", "j":
		c.cursor = (c.cursor + 1) % len(c.fields)
		c.err = ""
	case "enter":
		field := c.fields[c.cursor]
		if err := clipboardWriteAll(field.value); err != nil {
			c.err = fmt.Sprintf("clipboard error: %v", err)
			return m, nil
		}
		m.closeModal()
		m.setMessage(fmt.Sprintf("Copied %s to clipboard", field.label), false)
	}
	return m, nil
}

func (m *Model) copyView() string {
	c := m.copy
	if c == nil {
		return ""
	}
	width := m.modalContentWidth()
	lines := []string{
		accentStyle.Render("Copy Field"),
		"",
		mutedStyle.Render("Select a filled field to copy to the clipboard:"),
		"",
	}
	for i, field := range c.fields {
		display := field.value
		if field.sensitive && !m.reveal {
			display = "••••••••"
		}
		display = state.Sanitize(display)
		prefix := "  "
		if i == c.cursor {
			prefix = "▸ "
		}
		plain := fmt.Sprintf("%s%-10s %s", prefix, field.label, display)
		if i == c.cursor {
			lines = append(lines, selectedStyle.Width(width).Render(padPlain(plain, width)))
		} else {
			left := mutedStyle.Render(prefix) + accentStyle.Render(fmt.Sprintf("%-10s", field.label)) + " " + boldTextStyle.Render(display)
			lines = append(lines, truncate(left, width))
		}
	}
	if c.err != "" {
		lines = append(lines, "", errorStyle.Render(truncate("✗ "+c.err, width)))
	}
	lines = append(lines, "", hintStyle.Render(truncate("↑↓/jk select  ·  enter copy  ·  esc cancel", width)))
	return modalBox(lines, width)
}

func (m *Model) handleCombineKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	sel := m.combine
	if sel == nil || len(sel.candidates) == 0 {
		m.closeModal()
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.closeModal()
		m.setMessage("Combine cancelled", false)
	case "up", "k":
		sel.cursor = (sel.cursor - 1 + len(sel.candidates)) % len(sel.candidates)
		sel.err = ""
	case "down", "j":
		sel.cursor = (sel.cursor + 1) % len(sel.candidates)
		sel.err = ""
	case "enter":
		candidate := sel.candidates[sel.cursor]
		combined, err := m.state.CombineHosts(sel.source.ID, candidate.ID)
		if err != nil {
			sel.err = err.Error()
			return m, nil
		}
		if err := m.save(); err != nil {
			sel.err = err.Error()
			return m, nil
		}
		entries := m.state.List(state.KindHost)
		for i, entry := range entries {
			if entry.ID == combined.ID {
				m.cursors[tabHosts] = i
				break
			}
		}
		m.clampCursors()
		m.closeModal()
		m.setMessage(fmt.Sprintf("Combined hosts into #%d: %s", combined.ID, m.describe(state.KindHost, combined)), false)
	}
	return m, nil
}

func (m *Model) combineView() string {
	sel := m.combine
	if sel == nil {
		return ""
	}
	width := m.modalContentWidth()
	lines := []string{accentStyle.Render("Combine Hosts"), ""}
	sourceText := fmt.Sprintf("#%d %s", sel.source.ID, state.Describe(state.KindHost, sel.source))
	for _, line := range strings.Split(lipgloss.NewStyle().Width(width).Render("Select a host to combine with "+sourceText+":"), "\n") {
		lines = append(lines, textStyle.Render(line))
	}
	lines = append(lines, "")
	for i, cand := range sel.candidates {
		prefix := "  "
		if i == sel.cursor {
			prefix = "▸ "
		}
		plain := fmt.Sprintf("%s#%-3d %s", prefix, cand.ID, state.Describe(state.KindHost, cand))
		if i == sel.cursor {
			lines = append(lines, selectedStyle.Width(width).Render(padPlain(plain, width)))
		} else {
			lines = append(lines, truncate(mutedStyle.Render(prefix)+boldTextStyle.Render(fmt.Sprintf("#%-3d", cand.ID))+" "+textStyle.Render(state.Describe(state.KindHost, cand)), width))
		}
	}
	if sel.err != "" {
		lines = append(lines, "", errorStyle.Render(truncate("✗ "+sel.err, width)))
	}
	lines = append(lines, "", hintStyle.Render(truncate("↑↓/jk move  ·  enter combine  ·  esc cancel", width)))
	return modalBox(lines, width)
}

func (m *Model) openCreateLootbox() tea.Cmd {
	input := textinput.New()
	input.Prompt = "› "
	input.PromptStyle = accent2Style
	input.TextStyle = textStyle
	input.PlaceholderStyle = mutedStyle
	input.Placeholder = "lootbox name"
	input.CharLimit = 0
	input.Width = max(1, m.modalContentWidth()-2)
	cmd := input.Focus()
	m.modal = modalCreateLootbox
	m.createLootbox = &createLootboxState{input: input}
	return cmd
}

func (m *Model) handleCreateLootboxKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	c := m.createLootbox
	if c == nil {
		m.closeModal()
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.closeModal()
		m.setMessage("Lootbox creation cancelled", false)
		return m, nil
	case "enter":
		m.submitCreateLootbox()
		return m, nil
	}
	c.err = ""
	updated, cmd := c.input.Update(msg)
	c.input = updated
	return m, cmd
}

func (m *Model) submitCreateLootbox() {
	c := m.createLootbox
	if c == nil {
		return
	}
	ws, err := m.ensureWorkspace()
	if err != nil {
		c.err = err.Error()
		return
	}
	lb, err := ws.Create(c.input.Value())
	if err != nil {
		c.err = err.Error()
		return
	}
	path := ws.PathFor(lb.ID)
	loaded, err := state.LoadWithPassphrase(path, "")
	if err != nil {
		c.err = err.Error()
		return
	}
	if err := state.SyncEnvFile(loaded, path); err != nil {
		c.err = err.Error()
		return
	}
	m.state = loaded
	m.statePath = path
	m.resetCollectionView()
	m.closeModal()
	m.setMessage(fmt.Sprintf("Created and activated lootbox '%s'", state.Sanitize(lb.Name)), false)
}

func (m *Model) encryptView() string {
	e := m.encrypt
	if e == nil {
		return ""
	}
	width := m.modalContentWidth()
	lines := []string{
		accentStyle.Render("Encrypt This Lootbox"),
		"",
		mutedStyle.Render("Choose how to provide the encryption passphrase:"),
		"",
	}
	option := func(method int, label string) string {
		if e.method == method {
			return accentStyle.Render("● " + label)
		}
		return mutedStyle.Render("○ " + label)
	}
	lines = append(lines,
		truncate(option(0, "Enter passphrase"), width),
		truncate(option(1, "Use password file"), width),
		"",
	)
	label := "Passphrase"
	if e.method == 1 {
		label = "Password file"
	}
	lines = append(lines,
		accentStyle.Render("▸ "+label),
		truncate("  "+e.input.View(), width),
	)
	if e.err != "" {
		lines = append(lines, errorStyle.Render(truncate("✗ "+e.err, width)))
	}
	lines = append(lines, "", hintStyle.Render(truncate("tab/↑↓ method · enter encrypt · esc cancel", width)))
	return modalBox(lines, width)
}

func (m *Model) handleFormKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.form == nil {
		m.closeModal()
		return m, nil
	}
	switch key {
	case "esc":
		m.closeModal()
		return m, nil
	case "tab", "down", "ctrl+n":
		return m, m.focusFormField((m.form.focus + 1) % len(m.form.fields))
	case "shift+tab", "up", "ctrl+p":
		return m, m.focusFormField((m.form.focus - 1 + len(m.form.fields)) % len(m.form.fields))
	case "enter":
		if m.form.focus < len(m.form.fields)-1 {
			return m, m.focusFormField(m.form.focus + 1)
		}
		return m, m.submitForm()
	case "ctrl+s":
		return m, m.submitForm()
	}
	idx := m.form.focus
	if idx >= 0 && idx < len(m.form.fields) {
		updated, cmd := m.form.fields[idx].Update(msg)
		m.form.fields[idx] = updated
		return m, cmd
	}
	return m, nil
}

func (m *Model) submitForm() tea.Cmd {
	form := m.form
	if form == nil {
		return nil
	}
	values := make([]string, len(form.fields))
	for i := range form.fields {
		values[i] = form.fields[i].Value()
	}

	switch form.mode {
	case formAdd:
		var (
			item state.Item
			err  error
		)
		if form.kind == state.KindCredential {
			item, err = m.state.AddCredential(values[0], values[1], values[2], values[3], values[4], false)
		} else {
			item, err = m.state.AddHost(values[0], values[1], values[2], false)
		}
		if err != nil {
			form.err = err.Error()
			return nil
		}
		if err := m.save(); err != nil {
			form.err = err.Error()
			return nil
		}
		entries := m.state.List(form.kind)
		for i, entry := range entries {
			if entry.ID == item.ID {
				m.cursors[m.tab] = i
				break
			}
		}
		m.closeModal()
		m.setMessage(fmt.Sprintf("Added %s #%d: %s", form.kind.Label(), item.ID, m.describe(form.kind, item)), false)

	case formNote:
		item, err := m.state.SetNote(form.kind, form.editID, values[0])
		if err != nil {
			form.err = err.Error()
			return nil
		}
		if err := m.save(); err != nil {
			form.err = err.Error()
			return nil
		}
		m.closeModal()
		m.setMessage(fmt.Sprintf("Updated note for %s #%d", form.kind.Label(), item.ID), false)

	case formSetting:
		label := strings.ToUpper(form.setting)
		value := strings.TrimSpace(values[0])
		if value == "" {
			if form.setting == "lhost" {
				m.state.ClearLHost()
			} else {
				m.state.ClearLPort()
			}
			if err := m.save(); err != nil {
				form.err = err.Error()
				return nil
			}
			m.closeModal()
			m.setMessage("Cleared "+label, false)
			return nil
		}
		var (
			set string
			err error
		)
		if form.setting == "lhost" {
			set, err = m.state.SetLHost(value)
		} else {
			set, err = m.state.SetLPort(value)
		}
		if err != nil {
			form.err = err.Error()
			return nil
		}
		if err := m.save(); err != nil {
			form.err = err.Error()
			return nil
		}
		m.closeModal()
		m.setMessage(fmt.Sprintf("%s set to %s", label, set), false)
	}
	return nil
}

func (m *Model) activateSelected() tea.Cmd {
	if m.tab == tabSettings {
		return m.openEdit()
	}
	item, ok := m.selectedItem()
	if !ok {
		return nil
	}
	kind, _ := tabKind(m.tab)
	used, err := m.state.Use(kind, item.ID)
	if err != nil {
		m.setMessage(err.Error(), true)
		return nil
	}
	if err := m.save(); err != nil {
		m.setMessage(err.Error(), true)
		return nil
	}
	m.setMessage(fmt.Sprintf("Active %s is now #%d: %s", kind.Label(), used.ID, m.describe(kind, used)), false)
	return nil
}

func (m *Model) requestClear() tea.Cmd {
	if m.tab == tabSettings {
		if m.cursors[tabSettings] >= settingsRowLootbox {
			return nil
		}
		setting := "lhost"
		label := "LHOST"
		if m.cursors[tabSettings] == settingsRowLPort {
			setting = "lport"
			label = "LPORT"
		}
		m.modal = modalConfirm
		m.confirm = &confirmState{
			title:   "Clear " + label + "?",
			body:    "This will unset " + label + ".",
			setting: setting,
		}
		return nil
	}
	item, ok := m.selectedItem()
	if !ok {
		return nil
	}
	kind, _ := tabKind(m.tab)
	m.modal = modalConfirm
	m.confirm = &confirmState{
		title: fmt.Sprintf("Delete %s #%d?", kind.Label(), item.ID),
		body:  m.describe(kind, item),
		kind:  kind,
		id:    item.ID,
	}
	return nil
}

func (m *Model) unsetSelected() {
	if m.tab == tabSettings {
		if m.cursors[tabSettings] >= settingsRowLootbox {
			return
		}
		label := "LHOST"
		if m.cursors[tabSettings] == settingsRowLPort {
			label = "LPORT"
			m.state.ClearLPort()
		} else {
			m.state.ClearLHost()
		}
		if err := m.save(); err != nil {
			m.setMessage(err.Error(), true)
		} else {
			m.setMessage("Cleared "+label, false)
		}
		return
	}
	kind, _ := tabKind(m.tab)
	m.state.Unset(kind)
	if err := m.save(); err != nil {
		m.setMessage(err.Error(), true)
	} else {
		m.setMessage("Cleared active "+kind.Label(), false)
	}
}

func truncate(s string, width int) string {
	if width < 1 {
		return ""
	}
	return ansi.Truncate(s, width, "…")
}

func padPlain(s string, width int) string {
	if width < 1 {
		return ""
	}
	s = ansi.Truncate(s, width, "…")
	if w := ansi.StringWidth(s); w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

func joinLeftRight(left, right string, width int) string {
	if width < 1 {
		return ""
	}
	if right == "" {
		return truncate(left, width)
	}
	rw := ansi.StringWidth(right)
	if rw >= width {
		right = truncate(right, width-1)
		rw = ansi.StringWidth(right)
	}
	maxLeft := width - rw - 1
	if maxLeft < 0 {
		maxLeft = 0
	}
	left = truncate(left, maxLeft)
	gap := width - ansi.StringWidth(left) - rw
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func combineColumns(left, right string, gap int) string {
	lLines := strings.Split(left, "\n")
	rLines := strings.Split(right, "\n")
	n := max(len(lLines), len(rLines))
	spaces := strings.Repeat(" ", gap)
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		var a, b string
		if i < len(lLines) {
			a = lLines[i]
		}
		if i < len(rLines) {
			b = rLines[i]
		}
		out = append(out, a+spaces+b)
	}
	return strings.Join(out, "\n")
}

func renderPanel(width, height, paddingH, paddingV int, border lipgloss.TerminalColor, lines []string) string {
	innerW := width - 2 - 2*paddingH
	innerH := height - 2 - 2*paddingV
	if innerW < 1 {
		innerW = 1
	}
	if innerH < 1 {
		innerH = 1
	}
	prepared := make([]string, innerH)
	for i := 0; i < innerH; i++ {
		if i < len(lines) {
			prepared[i] = truncate(lines[i], innerW)
		}
	}
	style := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		Padding(paddingV, paddingH).
		Width(width - 2).
		Height(height - 2)
	return style.Render(strings.Join(prepared, "\n"))
}

func modalBox(lines []string, width int) string {
	for i := range lines {
		lines[i] = truncate(lines[i], width)
	}
	style := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accentColor).
		Padding(1, 2)
	return style.Render(strings.Join(lines, "\n"))
}

type activePair struct {
	label string
	value string
	unset bool
}

func (m *Model) activePairs() []activePair {
	ip := activePair{label: "LB_IP", unset: true}
	url := activePair{label: "LB_URL", unset: true}
	if active := m.state.Active(state.KindHost); active != nil {
		if active.IP != "" {
			ip.value = state.Sanitize(active.IP)
			ip.unset = false
		}
		if active.URL != "" {
			url.value = state.Sanitize(active.URL)
			url.unset = false
		}
	}
	user := activePair{label: "LB_USER", unset: true}
	if active := m.state.Active(state.KindCredential); active != nil {
		user.value = state.Sanitize(active.Username)
		user.unset = false
	}
	listener := activePair{label: "LHOST/LPORT", unset: true}
	lhost, lport := state.Sanitize(m.state.LHost), state.Sanitize(m.state.LPort)
	switch {
	case lhost != "" && lport != "":
		listener.value = lhost + ":" + lport
		listener.unset = false
	case lhost != "":
		listener.value = lhost
		listener.unset = false
	case lport != "":
		listener.value = "port " + lport
		listener.unset = false
	}
	return []activePair{ip, url, user, listener}
}

func (m *Model) sidebarContent(w, h int) []string {
	nav := make([]string, 0, 4)
	for t := tabID(0); t < tabCount; t++ {
		label := tabName(t)
		right := ""
		if t != tabSettings {
			right = fmt.Sprintf("%d", m.tabRowCount(t))
		}
		if t == m.tab {
			prefix := "▸ "
			plain := prefix + label
			if right != "" {
				pad := w - ansi.StringWidth(plain) - ansi.StringWidth(right)
				if pad < 1 {
					pad = 1
				}
				plain += strings.Repeat(" ", pad) + right
			}
			if !m.focusList {
				nav = append(nav, navSelectedStyle.Width(w).Render(padPlain(plain, w)))
			} else {
				left := accentStyle.Render(prefix + label)
				rstyled := ""
				if right != "" {
					rstyled = accent2Style.Render(right)
				}
				nav = append(nav, joinLeftRight(left, rstyled, w))
			}
		} else {
			left := mutedStyle.Render("  ") + textStyle.Render(label)
			rstyled := ""
			if right != "" {
				rstyled = mutedStyle.Render(right)
			}
			nav = append(nav, joinLeftRight(left, rstyled, w))
		}
	}

	pairs := m.activePairs()
	pairLines := func(pair activePair) []string {
		lines := []string{mutedStyle.Render(pair.label)}
		if pair.unset {
			lines = append(lines, mutedItalicStyle.Render("(unset)"))
		} else {
			lines = append(lines, boldTextStyle.Render(truncate(pair.value, w)))
		}
		return lines
	}
	build := func(showSubtitle, chromeBlanks bool) []string {
		var lines []string
		lines = append(lines, accentStyle.Render("◆ LOOTBOX"))
		if showSubtitle {
			lines = append(lines, mutedStyle.Render("pentest loot store"))
		}
		if chromeBlanks {
			lines = append(lines, "")
		}
		lines = append(lines, sectionTitleStyle.Render("COLLECTIONS"), "")
		lines = append(lines, nav...)
		if chromeBlanks {
			lines = append(lines, "")
		}
		lines = append(lines, sectionTitleStyle.Render("ACTIVE"), "")
		for i, pair := range pairs {
			if i > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, pairLines(pair)...)
		}
		return lines
	}

	full := build(true, true)
	if h >= len(full) {
		return full
	}
	compact := build(false, false)
	if h >= len(compact) {
		return compact
	}

	lines := []string{accentStyle.Render("◆ LOOTBOX"), sectionTitleStyle.Render("COLLECTIONS"), ""}
	lines = append(lines, nav...)
	if len(lines) >= h {
		if len(lines) > h {
			lines = lines[:h]
		}
		return lines
	}
	lines = append(lines, sectionTitleStyle.Render("ACTIVE"), "")
	shown := 0
	for i, pair := range pairs {
		if i > 0 {
			if len(lines)+3 > h {
				break
			}
			lines = append(lines, "")
		}
		if len(lines)+2 > h {
			break
		}
		lines = append(lines, pairLines(pair)...)
		shown++
	}
	if hidden := len(pairs) - shown; hidden > 0 && len(lines) < h {
		lines = append(lines, mutedItalicStyle.Render(fmt.Sprintf("+%d more", hidden)))
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return lines
}

func (m *Model) mainHeader(w int) string {
	left := accentStyle.Render(tabName(m.tab))
	right := ""
	if kind, ok := tabKind(m.tab); ok {
		count := len(m.state.List(kind))
		noun := "entries"
		if count == 1 {
			noun = "entry"
		}
		right = mutedStyle.Render(fmt.Sprintf("%d %s", count, noun))
	} else {
		right = mutedStyle.Render("lhost / lport / lootboxes")
	}
	return joinLeftRight(left, right, w)
}

func (m *Model) mainContent(w, h int) []string {
	lines := []string{m.mainHeader(w)}
	if h > 1 {
		lines = append(lines, "")
	}
	avail := h - len(lines)
	if avail < 0 {
		avail = 0
	}
	if kind, ok := tabKind(m.tab); ok {
		lines = append(lines, m.collectionLines(kind, w, avail)...)
	} else {
		lines = append(lines, m.settingsLines(w, avail)...)
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return lines
}

func (m *Model) collectionLines(kind state.Kind, w, avail int) []string {
	entries := m.state.List(kind)
	if len(entries) == 0 {
		return []string{
			"",
			"  " + mutedStyle.Render(fmt.Sprintf("No %ss yet.", kind.Label())),
			"",
			"  " + hintStyle.Render("Press ") + keyStyle.Render("a") + hintStyle.Render(" to add your first "+kind.Label()+"."),
		}
	}

	heights := make([]int, len(entries))
	for i, entry := range entries {
		heights[i] = 2
		if entry.Note != "" || (kind == state.KindCredential && entry.Hash != "") {
			heights[i] = 3
		}
	}
	totalRange := func(from, to int) int {
		total := 0
		for i := from; i <= to; i++ {
			total += heights[i]
		}
		return total
	}

	cur := m.cursors[m.tab]
	if cur >= len(entries) {
		cur = len(entries) - 1
		m.cursors[m.tab] = cur
	}
	offset := m.offsets[m.tab]
	if offset < 0 {
		offset = 0
	}
	if offset >= len(entries) {
		offset = len(entries) - 1
	}
	if offset > cur {
		offset = cur
	}
	for offset < cur && totalRange(offset, cur) > avail {
		offset++
	}
	for offset > 0 && totalRange(offset-1, cur) <= avail {
		offset--
	}
	m.offsets[m.tab] = offset

	activeID := m.state.ActiveID(kind)
	lines := make([]string, 0, avail)
	for i := offset; i < len(entries); i++ {
		entry := entries[i]
		active := activeID != nil && *activeID == entry.ID
		block := m.entryBlock(kind, entry, active, m.focusList && i == cur, w)
		need := len(block) + 1
		if len(lines)+need > avail && len(lines) > 0 {
			break
		}
		lines = append(lines, block...)
		if len(lines) < avail {
			lines = append(lines, "")
		}
	}
	if len(lines) > avail {
		lines = lines[:avail]
	}
	return lines
}

func hostDisplayText(ip, url string) string {
	parts := make([]string, 0, 2)
	if ip != "" {
		parts = append(parts, ip)
	}
	if url != "" {
		parts = append(parts, url)
	}
	return strings.Join(parts, " / ")
}

func (m *Model) entryBlock(kind state.Kind, item state.Item, active, selected bool, width int) []string {
	item.IP = state.Sanitize(item.IP)
	item.URL = state.Sanitize(item.URL)
	item.Username = state.Sanitize(item.Username)
	item.Password = state.Sanitize(item.Password)
	item.Hash = state.Sanitize(item.Hash)
	item.Domain = state.Sanitize(item.Domain)
	item.Note = state.Sanitize(item.Note)
	passwordDisplay := ""
	rightPlain := ""
	rightStyled := ""
	if kind == state.KindCredential {
		pw := item.Password
		if pw == "" {
			passwordDisplay = "(empty)"
		} else if m.reveal {
			passwordDisplay = pw
		} else {
			passwordDisplay = "••••••••"
		}
		passwordDisplay = truncate(passwordDisplay, max(4, width/3))
		rightPlain = "password " + passwordDisplay
		var valueStyled string
		switch {
		case item.Password == "":
			valueStyled = mutedStyle.Render(passwordDisplay)
		case m.reveal:
			valueStyled = accent2Style.Render(passwordDisplay)
		default:
			valueStyled = mutedStyle.Render(passwordDisplay)
		}
		rightStyled = mutedStyle.Render("password ") + valueStyled
	} else if active {
		rightPlain = "ACTIVE"
		rightStyled = greenStyle.Bold(true).Render("ACTIVE")
	}

	marker := "○"
	if active {
		marker = "●"
	}
	prefix := "  "
	if selected {
		prefix = "▌ "
	}
	idCell := fmt.Sprintf("#%-3d", item.ID)
	const fixedWidth = 9 // prefix(2) + marker(1) + space(1) + id(4) + space(1)
	rightW := ansi.StringWidth(rightPlain)
	valueMax := width - fixedWidth
	if rightW > 0 {
		valueMax -= rightW + 2
	}
	if valueMax < 4 {
		valueMax = 4
	}
	rawValue := item.Username
	if kind == state.KindHost {
		rawValue = hostDisplayText(item.IP, item.URL)
	} else if item.Domain != "" {
		rawValue = item.Domain + `\` + item.Username
	}
	value := truncate(rawValue, valueMax)
	leftPlain := prefix + marker + " " + idCell + " " + value

	if selected {
		line1 := leftPlain
		if rightPlain != "" {
			line1 += strings.Repeat(" ", max(1, width-ansi.StringWidth(line1)-rightW)) + rightPlain
		}
		block := []string{selectedStyle.Width(width).Render(padPlain(line1, width))}
		if kind == state.KindCredential && item.Hash != "" {
			hashDisplay := item.Hash
			if !m.reveal {
				hashDisplay = "••••••••"
			}
			second := "hash " + hashDisplay
			if item.Note != "" {
				second += "  — " + item.Note
			}
			indent := strings.Repeat(" ", fixedWidth)
			secondLine := indent + truncate(second, max(1, width-fixedWidth))
			block = append(block, selectedNoteStyle.Width(width).Render(padPlain(secondLine, width)))
		} else if item.Note != "" {
			indent := strings.Repeat(" ", fixedWidth)
			noteLine := indent + truncate(item.Note, max(1, width-fixedWidth))
			block = append(block, selectedNoteStyle.Width(width).Render(padPlain(noteLine, width)))
		}
		return block
	}

	markerStyled := mutedStyle.Render(marker)
	if active {
		markerStyled = greenStyle.Render(marker)
	}
	leftStyled := mutedStyle.Render(prefix) + markerStyled + mutedStyle.Render(" ") +
		mutedStyle.Render(idCell) + mutedStyle.Render(" ") + boldTextStyle.Render(value)
	block := []string{joinLeftRight(leftStyled, rightStyled, width)}
	indent := strings.Repeat(" ", fixedWidth)
	if kind == state.KindCredential && item.Hash != "" {
		hashDisplay := item.Hash
		hashStyle := mutedStyle
		if m.reveal {
			hashStyle = accent2Style
		} else {
			hashDisplay = "••••••••"
		}
		second := mutedStyle.Render("hash ") + hashStyle.Render(truncate(hashDisplay, max(4, width/3)))
		if item.Note != "" {
			second += mutedItalicStyle.Render("  — " + truncate(item.Note, max(1, width-fixedWidth-len(hashDisplay)-8)))
		}
		block = append(block, truncate(indent+second, width))
	} else if item.Note != "" {
		note := mutedItalicStyle.Render(truncate(item.Note, max(1, width-fixedWidth)))
		block = append(block, truncate(indent+note, width))
	}
	return block
}

func (m *Model) settingsLines(w, avail int) []string {
	var lines []string
	labels := []string{"LHOST", "LPORT"}
	values := []string{state.Sanitize(m.state.LHost), state.Sanitize(m.state.LPort)}
	for i, label := range labels {
		value := values[i]
		selected := m.focusList && m.cursors[tabSettings] == i
		display := value
		if display == "" {
			display = "(unset)"
		}
		if selected {
			plain := fmt.Sprintf("▸ %-7s %s", label, display)
			lines = append(lines, selectedStyle.Width(w).Render(padPlain(plain, w)))
		} else {
			left := mutedStyle.Render("  ") + accentStyle.Render(fmt.Sprintf("%-7s", label)) + " "
			var valueStyled string
			if value == "" {
				valueStyled = mutedItalicStyle.Render(display)
			} else {
				valueStyled = boldTextStyle.Render(display)
			}
			lines = append(lines, truncate(left+valueStyled, w))
		}
		lines = append(lines, "")
	}

	// Active lootbox dropdown row.
	lootboxName := m.activeLootboxName()
	lootboxSelected := m.focusList && m.cursors[tabSettings] == settingsRowLootbox
	lootboxPlain := fmt.Sprintf("%-9s %s  ▾", "Lootbox", lootboxName)
	if lootboxSelected {
		lines = append(lines, selectedStyle.Width(w).Render(padPlain("▸ "+lootboxPlain, w)))
	} else {
		left := mutedStyle.Render("  ") + accentStyle.Render(fmt.Sprintf("%-9s", "Lootbox")) + " "
		lines = append(lines, truncate(left+boldTextStyle.Render(lootboxName)+mutedStyle.Render("  ▾"), w))
	}
	lines = append(lines, "")

	// Create new lootbox button.
	createSelected := m.focusList && m.cursors[tabSettings] == settingsRowCreate
	createLabel := "[ Create new Lootbox ]"
	if createSelected {
		lines = append(lines, selectedStyle.Width(w).Render(padPlain("▸ "+createLabel, w)))
	} else {
		lines = append(lines, truncate(accentStyle.Render("  "+createLabel), w))
	}
	lines = append(lines, "")

	// Encrypt button + status indicator.
	encrypted := m.state.Encrypted()
	buttonLabel := "[ Encrypt This Lootbox ]"
	buttonSelected := m.focusList && m.cursors[tabSettings] == settingsRowEncrypt
	if buttonSelected {
		plain := "▸ " + buttonLabel
		lines = append(lines, selectedStyle.Width(w).Render(padPlain(plain, w)))
	} else if encrypted {
		lines = append(lines, truncate(mutedStyle.Render("  "+buttonLabel), w))
	} else {
		lines = append(lines, truncate(accentStyle.Render("  "+buttonLabel), w))
	}
	statusLabel := mutedStyle.Render("  Encryption Status: ")
	var statusValue string
	if encrypted {
		statusValue = okStyle.Render("Encrypted (AES-256-GCM)")
	} else {
		statusValue = warningStyle.Render("Not encrypted")
	}
	lines = append(lines, truncate(statusLabel+statusValue, w))
	lines = append(lines, "")

	lines = append(lines, truncate(mutedStyle.Render("State: ")+textStyle.Render(state.Sanitize(m.statePath)), w))
	lines = append(lines, truncate(mutedStyle.Render("Env:   ")+textStyle.Render(state.Sanitize(state.EnvFilePath(m.statePath))), w))
	lines = append(lines, "")
	lines = append(lines, truncate(mutedStyle.Render("Blank value clears."), w))
	lines = append(lines, truncate(mutedStyle.Render("Used for reverse shells and listeners."), w))
	if len(lines) > avail {
		lines = lines[:avail]
	}
	return lines
}

func (m *Model) narrowTabs(w int) string {
	var parts []string
	for t := tabID(0); t < tabCount; t++ {
		label := tabName(t)
		if t != tabSettings {
			label += fmt.Sprintf(" %d", m.tabRowCount(t))
		}
		if t == m.tab {
			parts = append(parts, tabActiveStyle.Render(label))
		} else {
			parts = append(parts, tabInactiveStyle.Render(label))
		}
	}
	return truncate(strings.Join(parts, " "), w)
}

func (m *Model) packedActiveLines(w int) []string {
	const sep = "   "
	sepStyled := mutedStyle.Render(sep)
	var lines []string
	var current strings.Builder
	currentPlain := 0

	for _, pair := range m.activePairs() {
		value := pair.value
		if pair.unset {
			value = "(unset)"
		}
		label := pair.label
		valueStyledFor := func(v string) string {
			if pair.unset {
				return mutedItalicStyle.Render(v)
			}
			return boldTextStyle.Render(v)
		}
		partPlain := label + " " + value
		if currentPlain > 0 && currentPlain+len(sep)+ansi.StringWidth(partPlain) > w {
			lines = append(lines, current.String())
			current.Reset()
			currentPlain = 0
		}
		allowed := w - currentPlain
		if currentPlain > 0 {
			allowed -= len(sep)
		}
		maxVal := allowed - ansi.StringWidth(label) - 1
		if maxVal < 1 {
			maxVal = 1
		}
		if ansi.StringWidth(value) > maxVal {
			value = truncate(value, maxVal)
		}
		segPlain := label + " " + value
		if ansi.StringWidth(segPlain) > allowed && currentPlain == 0 {
			segPlain = truncate(segPlain, w)
			label = ""
			value = segPlain
		}
		segStyled := accent2Style.Render(label) + " " + valueStyledFor(value)
		if label == "" {
			segStyled = mutedStyle.Render(value)
		}
		if currentPlain > 0 {
			current.WriteString(sepStyled)
			currentPlain += len(sep)
		}
		current.WriteString(segStyled)
		currentPlain += ansi.StringWidth(segPlain)
	}
	if currentPlain > 0 {
		lines = append(lines, current.String())
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func (m *Model) narrowContent(w, h int) []string {
	lines := []string{
		truncate(accentStyle.Render("◆ LOOTBOX")+"  "+mutedStyle.Render("pentest environment & loot store"), w),
		m.narrowTabs(w),
		"",
	}
	lines = append(lines, m.packedActiveLines(w)...)
	lines = append(lines, "", m.mainHeader(w))
	if len(lines) < h {
		lines = append(lines, "")
	}
	avail := h - len(lines)
	if avail < 0 {
		avail = 0
	}
	if kind, ok := tabKind(m.tab); ok {
		lines = append(lines, m.collectionLines(kind, w, avail)...)
	} else {
		lines = append(lines, m.settingsLines(w, avail)...)
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return lines
}

func (m *Model) desktopView(contentW, bodyH int) string {
	sbW := sidebarWidth
	mainW := contentW - sbW - panelGap
	sbInW := sbW - 6
	sbInH := bodyH - 2
	sbLines := m.sidebarContent(sbInW, sbInH)
	sbBorder := borderColor
	mainBorder := borderColor
	if m.focusList {
		mainBorder = accentColor
	} else {
		sbBorder = accentColor
	}
	sidebar := renderPanel(sbW, bodyH, 2, 0, sbBorder, sbLines)

	mInW := mainW - 6
	mInH := bodyH - 4
	mainLines := m.mainContent(mInW, mInH)
	mainPanel := renderPanel(mainW, bodyH, 2, 1, mainBorder, mainLines)
	return combineColumns(sidebar, mainPanel, panelGap)
}

func (m *Model) narrowView(contentW, bodyH int) string {
	inW := contentW - 6
	inH := bodyH - 4
	lines := m.narrowContent(inW, inH)
	border := borderColor
	if m.focusList {
		border = accentColor
	}
	return renderPanel(contentW, bodyH, 2, 1, border, lines)
}

type footerHint struct {
	key  string
	desc string
}

func (m *Model) footerHints() []footerHint {
	if !m.focusList {
		return []footerHint{
			{"↑↓", "select"}, {"→/enter", "open"}, {"?", "help"}, {"tab", "next"}, {"q", "quit"},
		}
	}
	if m.tab == tabSettings {
		switch m.cursors[tabSettings] {
		case settingsRowLootbox:
			return []footerHint{
				{"↑↓", "move"}, {"enter", "switch"}, {"←/esc", "back"}, {"?", "help"}, {"q", "quit"},
			}
		case settingsRowCreate:
			return []footerHint{
				{"↑↓", "move"}, {"enter", "create"}, {"←/esc", "back"}, {"?", "help"}, {"q", "quit"},
			}
		case settingsRowEncrypt:
			return []footerHint{
				{"↑↓", "move"}, {"enter", "encrypt"}, {"←/esc", "back"}, {"?", "help"}, {"q", "quit"},
			}
		default:
			return []footerHint{
				{"↑↓", "move"}, {"enter", "edit"}, {"←/esc", "back"}, {"?", "help"}, {"x", "clear"}, {"u", "unset"}, {"q", "quit"},
			}
		}
	}
	if m.tab == tabCredentials {
		reveal := "reveal"
		if m.reveal {
			reveal = "hide"
		}
		return []footerHint{
			{"↑↓", "move"}, {"enter", "use"}, {"←/esc", "back"}, {"?", "help"},
			{"y", "copy"}, {"p", reveal}, {"a", "add"}, {"e", "note"}, {"x", "delete"}, {"q", "quit"},
		}
	}
	return []footerHint{
		{"↑↓", "move"}, {"enter", "use"}, {"←/esc", "back"}, {"?", "help"},
		{"y", "copy"}, {"a", "add"}, {"c", "combine"}, {"e", "note"}, {"x", "delete"}, {"u", "unset"}, {"q", "quit"},
	}
}

func (m *Model) footerLines(w int) []string {
	var status string
	if m.message != "" {
		if m.isError {
			status = redStyle.Render("● ") + errorStyle.Render(m.message)
		} else {
			status = greenStyle.Render("● ") + okStyle.Render(m.message)
		}
	} else {
		status = mutedStyle.Render("State: ") + textStyle.Render(state.Sanitize(m.statePath))
	}
	status = truncate(status, w)

	right := keyStyle.Render("D") + " " + mutedStyle.Render("deactivate") + "  " +
		keyStyle.Render("N") + " " + mutedStyle.Render("nuke")
	rightW := ansi.StringWidth(right)
	leftMax := w - rightW - 2
	if leftMax < 0 {
		leftMax = 0
	}
	var parts []string
	used := 0
	for _, h := range m.footerHints() {
		hw := ansi.StringWidth(h.key) + 1 + ansi.StringWidth(h.desc)
		add := hw
		if len(parts) > 0 {
			add += 2
		}
		if used+add > leftMax {
			continue
		}
		parts = append(parts, keyStyle.Render(h.key)+" "+mutedStyle.Render(h.desc))
		used += add
	}
	left := strings.Join(parts, "  ")
	lw := ansi.StringWidth(left)
	gap := w - lw - rightW
	if gap < 1 {
		gap = 1
	}
	helpLine := left + strings.Repeat(" ", gap) + right
	return []string{status, truncate(helpLine, w)}
}

func (m *Model) formHint(form *formState) string {
	if len(form.fields) > 1 {
		return "tab / ↑↓ next field  ·  enter next/save  ·  esc cancel"
	}
	return "enter save  ·  esc cancel"
}

func (m *Model) formView() string {
	form := m.form
	if form == nil {
		return ""
	}
	width := m.modalContentWidth()
	var lines []string
	lines = append(lines, accentStyle.Render(form.title), "")
	spaced := len(form.fields) <= 3
	for i := range form.fields {
		if i > 0 && spaced {
			lines = append(lines, "")
		}
		if i == form.focus {
			lines = append(lines, accentStyle.Render("▸ "+form.labels[i]))
		} else {
			lines = append(lines, mutedStyle.Render("  "+form.labels[i]))
		}
		lines = append(lines, truncate("  "+form.fields[i].View(), width))
	}
	if form.err != "" {
		lines = append(lines, "", errorStyle.Render(truncate("✗ "+form.err, width)))
	}
	lines = append(lines, "", hintStyle.Render(truncate(m.formHint(form), width)))
	return modalBox(lines, width)
}

func (m *Model) confirmView() string {
	conf := m.confirm
	if conf == nil {
		return ""
	}
	width := m.modalContentWidth()
	lines := []string{accentStyle.Render(conf.title), ""}
	if conf.body != "" {
		wrapped := lipgloss.NewStyle().Width(width).Render(conf.body)
		for _, line := range strings.Split(wrapped, "\n") {
			lines = append(lines, textStyle.Render(line))
		}
		lines = append(lines, "")
	}
	lines = append(lines, hintStyle.Render(truncate("y confirm  ·  n / esc cancel", width)))
	return modalBox(lines, width)
}

func (m *Model) nukeView() string {
	n := m.nuke
	if n == nil {
		return ""
	}
	width := m.modalContentWidth()
	lines := []string{dangerStyle.Render("NUKE lootbox?"), ""}
	body := "This permanently unsets all active environment variables, shreds the state store and generated env file, and deletes ALL targets, domains, credentials, and settings. This cannot be undone."
	wrapped := lipgloss.NewStyle().Width(width).Render(body)
	for _, line := range strings.Split(wrapped, "\n") {
		lines = append(lines, textStyle.Render(line))
	}
	lines = append(lines,
		"",
		dangerStyle.Render("Type NUKE to confirm"),
		truncate("  "+n.input.View(), width),
	)
	if n.err != "" {
		lines = append(lines, errorStyle.Render(truncate("✗ "+n.err, width)))
	}
	lines = append(lines, "", hintStyle.Render(truncate("enter confirm  ·  esc cancel", width)))
	return modalBox(lines, width)
}

func (m *Model) lootboxSelectView() string {
	sel := m.lootboxSelect
	if sel == nil {
		return ""
	}
	width := m.modalContentWidth()
	lines := []string{accentStyle.Render("Switch Lootbox"), ""}
	activeID := ""
	if m.workspace != nil {
		activeID = m.workspace.ActiveID()
	}
	if len(sel.items) == 0 {
		lines = append(lines, mutedStyle.Render("(no lootboxes)"))
	} else {
		const maxVisible = 10
		start := 0
		if len(sel.items) > maxVisible {
			start = sel.cursor - maxVisible/2
			if start < 0 {
				start = 0
			}
			if start+maxVisible > len(sel.items) {
				start = len(sel.items) - maxVisible
			}
		}
		end := min(len(sel.items), start+maxVisible)
		for i := start; i < end; i++ {
			lb := sel.items[i]
			marker := "○"
			if lb.ID == activeID {
				marker = "●"
			}
			prefix := "  "
			if i == sel.cursor {
				prefix = "▸ "
			}
			suffix := ""
			if lb.ID == activeID {
				suffix = "  (active)"
			}
			plain := prefix + marker + " " + state.Sanitize(lb.Name) + suffix
			if i == sel.cursor {
				lines = append(lines, selectedStyle.Width(width).Render(padPlain(plain, width)))
			} else {
				styled := mutedStyle.Render(prefix)
				if lb.ID == activeID {
					styled += greenStyle.Render(marker)
				} else {
					styled += mutedStyle.Render(marker)
				}
				styled += " " + boldTextStyle.Render(state.Sanitize(lb.Name)) + mutedStyle.Render(suffix)
				lines = append(lines, truncate(styled, width))
			}
		}
	}
	if sel.err != "" {
		lines = append(lines, "", errorStyle.Render(truncate("✗ "+sel.err, width)))
	}
	lines = append(lines, "", hintStyle.Render(truncate("↑↓/jk move  ·  enter select  ·  esc cancel", width)))
	return modalBox(lines, width)
}

func (m *Model) createLootboxView() string {
	c := m.createLootbox
	if c == nil {
		return ""
	}
	width := m.modalContentWidth()
	lines := []string{accentStyle.Render("Create New Lootbox"), ""}
	body := "Enter a name for the new lootbox. It will be created with empty collections and activated for this and future sessions."
	for _, line := range strings.Split(lipgloss.NewStyle().Width(width).Render(body), "\n") {
		lines = append(lines, textStyle.Render(line))
	}
	lines = append(lines,
		"",
		accentStyle.Render("▸ Lootbox name"),
		truncate("  "+c.input.View(), width),
	)
	if c.err != "" {
		lines = append(lines, errorStyle.Render(truncate("✗ "+c.err, width)))
	}
	lines = append(lines, "", hintStyle.Render(truncate("enter create  ·  esc cancel", width)))
	return modalBox(lines, width)
}

func (m *Model) unlockView() string {
	u := m.unlock
	if u == nil {
		return ""
	}
	width := m.modalContentWidth()
	lines := []string{accentStyle.Render("Unlock Lootbox"), ""}
	body := fmt.Sprintf("Lootbox %q is encrypted. Enter its passphrase to switch.", state.Sanitize(u.target.Name))
	for _, line := range strings.Split(lipgloss.NewStyle().Width(width).Render(body), "\n") {
		lines = append(lines, textStyle.Render(line))
	}
	lines = append(lines,
		"",
		accentStyle.Render("▸ Passphrase"),
		truncate("  "+u.input.View(), width),
	)
	if u.err != "" {
		lines = append(lines, errorStyle.Render(truncate("✗ "+u.err, width)))
	}
	lines = append(lines, "", hintStyle.Render(truncate("enter unlock  ·  esc cancel", width)))
	return modalBox(lines, width)
}

func helpCell(row [2]string, width int) string {
	key := fmt.Sprintf("%-9s", row[0])
	plain := key + " " + row[1]
	if ansi.StringWidth(plain) > width {
		return truncate(hintStyle.Render(plain), width)
	}
	styled := accent2Style.Bold(true).Render(key) + " " + textStyle.Render(row[1])
	padding := width - ansi.StringWidth(plain)
	if padding > 0 {
		styled += strings.Repeat(" ", padding)
	}
	return styled
}

func (m *Model) helpView() string {
	width := m.modalContentWidth()
	rows := [][2]string{
		{"↑/↓, j/k", "move / select"},
		{"tab, 1-4", "switch view"},
		{"→/←, l/h", "sidebar / list"},
		{"enter", "open / use / edit"},
		{"esc", "back to collections"},
		{"x, d", "delete"},
		{"a", "add entry"},
		{"c", "combine host"},
		{"y", "copy field"},
		{"e", "edit note"},
		{"u", "unset / clear"},
		{"p", "reveal passwords"},
		{"D", "deactivate env"},
		{"N", "NUKE all data"},
		{"?", "close help"},
		{"q", "quit"},
	}
	colWidth := (width - 4) / 2
	if colWidth < 10 {
		colWidth = 10
	}
	lines := []string{accentStyle.Render("Help & keybindings"), ""}
	for i := 0; i < len(rows); i += 2 {
		left := helpCell(rows[i], colWidth)
		right := ""
		if i+1 < len(rows) {
			right = helpCell(rows[i+1], colWidth)
		}
		lines = append(lines, truncate(left+"    "+right, width))
	}
	lines = append(lines, "", hintStyle.Render("esc / ? close"))
	return modalBox(lines, width)
}

// View implements tea.Model.
func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	if m.width < minTermWidth || m.height < minTermHeight {
		return fmt.Sprintf("Terminal too small (need at least %dx%d). Press q to quit.", minTermWidth, minTermHeight)
	}
	if m.modal != modalNone {
		var box string
		switch m.modal {
		case modalForm:
			box = m.formView()
		case modalConfirm, modalDeactivate:
			box = m.confirmView()
		case modalNuke:
			box = m.nukeView()
		case modalEncrypt:
			box = m.encryptView()
		case modalLootboxSelect:
			box = m.lootboxSelectView()
		case modalCreateLootbox:
			box = m.createLootboxView()
		case modalUnlock:
			box = m.unlockView()
		case modalCombine:
			box = m.combineView()
		case modalCopy:
			box = m.copyView()
		case modalHelp:
			box = m.helpView()
		}
		if box != "" {
			return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
		}
	}

	contentW := m.width - 4
	bodyH := m.height - 4
	var body string
	if contentW >= 76 {
		body = m.desktopView(contentW, bodyH)
	} else {
		body = m.narrowView(contentW, bodyH)
	}

	bodyLines := strings.Split(body, "\n")
	lines := make([]string, 0, m.height)
	lines = append(lines, "")
	for _, line := range bodyLines {
		lines = append(lines, "  "+line)
	}
	for _, line := range m.footerLines(contentW) {
		lines = append(lines, "  "+line)
	}
	lines = append(lines, "")
	return strings.Join(lines, "\n")
}
