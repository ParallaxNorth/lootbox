// Package state manages the lootbox JSON store and generated shell env file.
package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Version is the current state file schema version.
const Version = 1

// Kind identifies a collection of loot entries.
type Kind string

const (
	KindTarget     Kind = "target"
	KindDomain     Kind = "domain"
	KindCredential Kind = "cred"
)

// Target is a host, URL, or IP being tested.
type Target struct {
	ID    int    `json:"id"`
	Value string `json:"value"`
	Note  string `json:"note"`
}

// Domain is a domain name or AD domain associated with the engagement.
type Domain struct {
	ID    int    `json:"id"`
	Value string `json:"value"`
	Note  string `json:"note"`
}

// Credential is a username/password pair.
type Credential struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Password string `json:"password"`
	Note     string `json:"note"`
}

// Item is a generic view of a loot entry used by the CLI and TUI.
type Item struct {
	ID       int
	Value    string
	Password string
	Note     string
}

// State is the complete lootbox store.
type State struct {
	Version          int          `json:"version"`
	Targets          []Target     `json:"targets"`
	ActiveTarget     *int         `json:"active_target"`
	Domains          []Domain     `json:"domains"`
	ActiveDomain     *int         `json:"active_domain"`
	Credentials      []Credential `json:"credentials"`
	ActiveCredential *int         `json:"active_credential"`
	LHost            string       `json:"lhost"`
	LPort            string       `json:"lport"`

	encryption *encryptionInfo
}

// Default returns an empty state with the current schema version.
func Default() *State {
	return &State{
		Version:     Version,
		Targets:     []Target{},
		Domains:     []Domain{},
		Credentials: []Credential{},
	}
}

// Label returns the singular user-facing label for a kind.
func (k Kind) Label() string {
	switch k {
	case KindTarget:
		return "target"
	case KindDomain:
		return "domain"
	case KindCredential:
		return "credential"
	default:
		return string(k)
	}
}

// Title returns the plural section title for a kind.
func (k Kind) Title() string {
	switch k {
	case KindTarget:
		return "Targets"
	case KindDomain:
		return "Domains"
	case KindCredential:
		return "Credentials"
	default:
		return string(k)
	}
}

// AllKinds lists the collections in display order.
var AllKinds = []Kind{KindTarget, KindDomain, KindCredential}

// List returns a copy of the entries for kind in generic form.
func (s *State) List(kind Kind) []Item {
	switch kind {
	case KindTarget:
		out := make([]Item, 0, len(s.Targets))
		for _, e := range s.Targets {
			out = append(out, Item{ID: e.ID, Value: e.Value, Note: e.Note})
		}
		return out
	case KindDomain:
		out := make([]Item, 0, len(s.Domains))
		for _, e := range s.Domains {
			out = append(out, Item{ID: e.ID, Value: e.Value, Note: e.Note})
		}
		return out
	case KindCredential:
		out := make([]Item, 0, len(s.Credentials))
		for _, e := range s.Credentials {
			out = append(out, Item{ID: e.ID, Value: e.Username, Password: e.Password, Note: e.Note})
		}
		return out
	default:
		return nil
	}
}

// ActiveID returns the active entry id for kind, if any.
func (s *State) ActiveID(kind Kind) *int {
	var id *int
	switch kind {
	case KindTarget:
		id = s.ActiveTarget
	case KindDomain:
		id = s.ActiveDomain
	case KindCredential:
		id = s.ActiveCredential
	}
	if id == nil {
		return nil
	}
	v := *id
	return &v
}

func (s *State) setActiveID(kind Kind, id *int) {
	switch kind {
	case KindTarget:
		s.ActiveTarget = id
	case KindDomain:
		s.ActiveDomain = id
	case KindCredential:
		s.ActiveCredential = id
	}
}

// Active returns the currently active entry for kind, or nil.
func (s *State) Active(kind Kind) *Item {
	activeID := s.ActiveID(kind)
	if activeID == nil {
		return nil
	}
	for _, item := range s.List(kind) {
		if item.ID == *activeID {
			copy := item
			return &copy
		}
	}
	return nil
}

// Find returns the entry with the given id.
func (s *State) Find(kind Kind, id int) (Item, error) {
	for _, item := range s.List(kind) {
		if item.ID == id {
			return item, nil
		}
	}
	return Item{}, fmt.Errorf("%s #%d not found", kind.Label(), id)
}

func (s *State) nextID(kind Kind) int {
	maxID := 0
	for _, item := range s.List(kind) {
		if item.ID > maxID {
			maxID = item.ID
		}
	}
	return maxID + 1
}

// CleanLine trims a single-line value and validates it.
func CleanLine(value, label string) (string, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return "", fmt.Errorf("%s cannot be empty", label)
	}
	if strings.ContainsAny(text, "\r\n") {
		return "", fmt.Errorf("%s must be a single line", label)
	}
	if strings.IndexFunc(text, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%s must not contain control characters", label)
	}
	return text, nil
}

// CleanNote normalizes a note into a trimmed single line.
func CleanNote(note string) string {
	text := strings.TrimSpace(note)
	text = strings.ReplaceAll(text, "\r\n", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	return strings.TrimSpace(text)
}

// AddValue adds a target or domain entry.
func (s *State) AddValue(kind Kind, value, note string, activate bool) (Item, error) {
	if kind != KindTarget && kind != KindDomain {
		return Item{}, fmt.Errorf("cannot add a value to %s", kind.Label())
	}
	clean, err := CleanLine(value, kind.Label())
	if err != nil {
		return Item{}, err
	}
	for _, existing := range s.List(kind) {
		if existing.Value == clean {
			return Item{}, fmt.Errorf("%s '%s' already exists (#%d)", kind.Label(), clean, existing.ID)
		}
	}
	item := Item{ID: s.nextID(kind), Value: clean, Note: CleanNote(note)}
	switch kind {
	case KindTarget:
		s.Targets = append(s.Targets, Target{ID: item.ID, Value: item.Value, Note: item.Note})
	case KindDomain:
		s.Domains = append(s.Domains, Domain{ID: item.ID, Value: item.Value, Note: item.Note})
	}
	if activate || s.Active(kind) == nil {
		id := item.ID
		s.setActiveID(kind, &id)
	}
	return item, nil
}

// AddTarget adds a target entry.
func (s *State) AddTarget(value, note string, activate bool) (Item, error) {
	return s.AddValue(KindTarget, value, note, activate)
}

// AddDomain adds a domain entry.
func (s *State) AddDomain(value, note string, activate bool) (Item, error) {
	return s.AddValue(KindDomain, value, note, activate)
}

// AddCredential adds a credential entry.
func (s *State) AddCredential(username, password, note string, activate bool) (Item, error) {
	cleanUser, err := CleanLine(username, "username")
	if err != nil {
		return Item{}, err
	}
	for _, existing := range s.Credentials {
		if existing.Username == cleanUser && existing.Password == password {
			return Item{}, fmt.Errorf("credential '%s' already exists (#%d)", cleanUser, existing.ID)
		}
	}
	item := Item{ID: s.nextID(KindCredential), Value: cleanUser, Password: password, Note: CleanNote(note)}
	s.Credentials = append(s.Credentials, Credential{
		ID:       item.ID,
		Username: item.Value,
		Password: item.Password,
		Note:     item.Note,
	})
	if activate || s.Active(KindCredential) == nil {
		id := item.ID
		s.setActiveID(KindCredential, &id)
	}
	return item, nil
}

// Use selects an entry as active.
func (s *State) Use(kind Kind, id int) (Item, error) {
	item, err := s.Find(kind, id)
	if err != nil {
		return Item{}, err
	}
	entryID := item.ID
	s.setActiveID(kind, &entryID)
	return item, nil
}

// Unset clears the active entry for kind.
func (s *State) Unset(kind Kind) {
	s.setActiveID(kind, nil)
}

// Delete removes an entry, clearing the active selection if it pointed to it.
func (s *State) Delete(kind Kind, id int) (Item, error) {
	item, err := s.Find(kind, id)
	if err != nil {
		return Item{}, err
	}
	switch kind {
	case KindTarget:
		for i, e := range s.Targets {
			if e.ID == id {
				s.Targets = append(s.Targets[:i], s.Targets[i+1:]...)
				break
			}
		}
	case KindDomain:
		for i, e := range s.Domains {
			if e.ID == id {
				s.Domains = append(s.Domains[:i], s.Domains[i+1:]...)
				break
			}
		}
	case KindCredential:
		for i, e := range s.Credentials {
			if e.ID == id {
				s.Credentials = append(s.Credentials[:i], s.Credentials[i+1:]...)
				break
			}
		}
	}
	if active := s.ActiveID(kind); active != nil && *active == id {
		s.setActiveID(kind, nil)
	}
	return item, nil
}

// SetNote updates an entry's note.
func (s *State) SetNote(kind Kind, id int, note string) (Item, error) {
	item, err := s.Find(kind, id)
	if err != nil {
		return Item{}, err
	}
	clean := CleanNote(note)
	switch kind {
	case KindTarget:
		for i := range s.Targets {
			if s.Targets[i].ID == id {
				s.Targets[i].Note = clean
			}
		}
	case KindDomain:
		for i := range s.Domains {
			if s.Domains[i].ID == id {
				s.Domains[i].Note = clean
			}
		}
	case KindCredential:
		for i := range s.Credentials {
			if s.Credentials[i].ID == id {
				s.Credentials[i].Note = clean
			}
		}
	}
	item.Note = clean
	return item, nil
}

// SetLHost validates and sets LHOST.
func (s *State) SetLHost(value string) (string, error) {
	clean, err := CleanLine(value, "LHOST")
	if err != nil {
		return "", err
	}
	s.LHost = clean
	return s.LHost, nil
}

// ClearLHost clears LHOST.
func (s *State) ClearLHost() {
	s.LHost = ""
}

// SetLPort validates and sets LPORT (1-65535).
func (s *State) SetLPort(value string) (string, error) {
	text := strings.TrimSpace(value)
	port, err := strconv.Atoi(text)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid port '%s' (use 1-65535)", Sanitize(value))
	}
	s.LPort = strconv.Itoa(port)
	return s.LPort, nil
}

// ClearLPort clears LPORT.
func (s *State) ClearLPort() {
	s.LPort = ""
}

// Describe formats an entry for CLI/TUI display.
func Describe(kind Kind, item Item) string {
	var text string
	if kind == KindCredential {
		password := item.Password
		if password == "" {
			password = "(empty)"
		}
		text = fmt.Sprintf("%s / %s", item.Value, password)
	} else {
		text = item.Value
	}
	if item.Note != "" {
		text += " - " + item.Note
	}
	return Sanitize(text)
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// ShellQuote quotes a string for safe use in POSIX shells, matching the
// behavior of Python's shlex.quote.
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ShellEnvScript renders the shell exports for the active values.
func (s *State) ShellEnvScript() string {
	lines := []string{"# Generated by lootbox; do not edit."}

	if target := s.Active(KindTarget); target != nil {
		lines = append(lines, "export LB_TARGET="+ShellQuote(target.Value))
	} else {
		lines = append(lines, "unset LB_TARGET")
	}

	if domain := s.Active(KindDomain); domain != nil {
		lines = append(lines, "export LB_DOMAIN="+ShellQuote(domain.Value))
	} else {
		lines = append(lines, "unset LB_DOMAIN")
	}

	if cred := s.Active(KindCredential); cred != nil {
		lines = append(lines, "export LB_USER="+ShellQuote(cred.Value))
		lines = append(lines, "export LB_PASS="+ShellQuote(cred.Password))
	} else {
		lines = append(lines, "unset LB_USER")
		lines = append(lines, "unset LB_PASS")
	}

	if s.LHost != "" {
		lines = append(lines, "export LHOST="+ShellQuote(s.LHost))
	} else {
		lines = append(lines, "unset LHOST")
	}

	if s.LPort != "" {
		lines = append(lines, "export LPORT="+ShellQuote(s.LPort))
	} else {
		lines = append(lines, "unset LPORT")
	}

	return strings.Join(lines, "\n") + "\n"
}

func ensureParentDir(path string) error {
	parent := filepath.Dir(path)
	if parent == "" || parent == "." {
		return nil
	}
	return os.MkdirAll(parent, 0o700)
}

func atomicWrite(path string, content []byte, mode os.FileMode) error {
	if err := ensureParentDir(path); err != nil {
		return err
	}
	parent := filepath.Dir(path)
	tmp, err := os.CreateTemp(parent, "."+filepath.Base(path)+".")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	success = true
	return nil
}

// WriteEnvFile writes env.sh and returns its path.
func WriteEnvFile(s *State, statePath string) (string, error) {
	path := EnvFilePath(statePath)
	content := []byte(s.ShellEnvScript())
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		if chmodErr := os.Chmod(path, 0o600); chmodErr == nil {
			return path, nil
		}
	}
	if err := atomicWrite(path, content, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// SaveStateOnly writes the state file (encrypting it if the state was loaded
// from or converted to an encrypted store) without touching the env file.
func SaveStateOnly(s *State, path string) error {
	if path == "" {
		path = StatePath()
	}
	var (
		data []byte
		err  error
	)
	if s.encryption != nil {
		data, err = marshalEncrypted(s, s.encryption)
	} else {
		data, err = encodeStateJSON(s)
	}
	if err != nil {
		return err
	}
	return atomicWrite(path, data, 0o600)
}

// Save writes the state file and the generated env file.
func Save(s *State, path string) error {
	if path == "" {
		path = StatePath()
	}
	if err := SaveStateOnly(s, path); err != nil {
		return err
	}
	if _, err := WriteEnvFile(s, path); err != nil {
		return err
	}
	return nil
}

// Load reads and normalizes a state file. A missing file yields Default().
// Encrypted stores are decrypted transparently using LOOTBOX_PASSPHRASE,
// LOOTBOX_PASSPHRASE_FILE, or an interactive prompt.
func Load(path string) (*State, error) {
	if path == "" {
		path = StatePath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return nil, fmt.Errorf("could not read state file '%s': %w", path, err)
	}
	// Tighten permissions if an existing store was left readable by others.
	if runtimeSupportsPermissions() {
		_ = os.Chmod(path, 0o600)
	}
	if env, ok := detectEncryptedEnvelope(data); ok {
		return loadEncryptedState(path, env)
	}
	s, err := parseStateJSON(data)
	if err != nil {
		return nil, fmt.Errorf("could not parse state file '%s': %w", path, err)
	}
	return s, nil
}

func runtimeSupportsPermissions() bool {
	return os.PathSeparator == '/'
}

func toInt(value any) (int, bool) {
	switch v := value.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return int(i), true
		}
		if f, err := v.Float64(); err == nil {
			return int(f), true
		}
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return i, true
		}
	case float64:
		return int(v), true
	case int:
		return v, true
	}
	return 0, false
}

func toString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		if v {
			return "True"
		}
		return "False"
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

func normalize(raw any) (*State, error) {
	obj, ok := raw.(map[string]any)
	if !ok || obj == nil {
		return nil, errors.New("state file is not a JSON object")
	}
	s := Default()

	parseEntries := func(field string) ([]map[string]any, error) {
		value, exists := obj[field]
		if !exists || value == nil {
			return []map[string]any{}, nil
		}
		list, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("state field '%s' must be a list", field)
		}
		out := make([]map[string]any, 0, len(list))
		for _, entry := range list {
			item, ok := entry.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("state field '%s' contains a non-object entry", field)
			}
			out = append(out, item)
		}
		return out, nil
	}

	parseID := func(field string, entry map[string]any, seen map[int]bool) (int, error) {
		rawID, exists := entry["id"]
		if !exists {
			return 0, fmt.Errorf("state field '%s' contains an entry without an integer id", field)
		}
		id, ok := toInt(rawID)
		if !ok {
			return 0, fmt.Errorf("state field '%s' contains an entry without an integer id", field)
		}
		if seen[id] {
			return 0, fmt.Errorf("state field '%s' has duplicate id #%d", field, id)
		}
		seen[id] = true
		return id, nil
	}

	targets, err := parseEntries("targets")
	if err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	for _, entry := range targets {
		id, err := parseID("targets", entry, seen)
		if err != nil {
			return nil, err
		}
		s.Targets = append(s.Targets, Target{
			ID:    id,
			Value: toString(entry["value"]),
			Note:  toString(entry["note"]),
		})
	}

	domains, err := parseEntries("domains")
	if err != nil {
		return nil, err
	}
	seen = map[int]bool{}
	for _, entry := range domains {
		id, err := parseID("domains", entry, seen)
		if err != nil {
			return nil, err
		}
		s.Domains = append(s.Domains, Domain{
			ID:    id,
			Value: toString(entry["value"]),
			Note:  toString(entry["note"]),
		})
	}

	creds, err := parseEntries("credentials")
	if err != nil {
		return nil, err
	}
	seen = map[int]bool{}
	for _, entry := range creds {
		id, err := parseID("credentials", entry, seen)
		if err != nil {
			return nil, err
		}
		s.Credentials = append(s.Credentials, Credential{
			ID:       id,
			Username: toString(entry["username"]),
			Password: toString(entry["password"]),
			Note:     toString(entry["note"]),
		})
	}

	parseActive := func(field string) *int {
		value, exists := obj[field]
		if !exists || value == nil {
			return nil
		}
		if str, ok := value.(string); ok && str == "" {
			return nil
		}
		if id, ok := toInt(value); ok {
			return &id
		}
		return nil
	}
	s.ActiveTarget = parseActive("active_target")
	s.ActiveDomain = parseActive("active_domain")
	s.ActiveCredential = parseActive("active_credential")

	s.LHost = toString(obj["lhost"])
	s.LPort = toString(obj["lport"])
	s.Version = Version
	return s, nil
}
