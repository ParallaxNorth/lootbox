// Package state manages the lootbox JSON store and generated shell env file.
package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Version is the current state file schema version.
const Version = 3

// Kind identifies a collection of loot entries.
type Kind string

const (
	KindHost       Kind = "host"
	KindCredential Kind = "cred"
)

// Host is a host entry with an IP address, a URL/domain, or both.
type Host struct {
	ID   int    `json:"id"`
	IP   string `json:"ip"`
	URL  string `json:"url"`
	Note string `json:"note"`
}

// Credential is a username/password pair.
type Credential struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Password string `json:"password"`
	Hash     string `json:"hash"`
	Domain   string `json:"domain"`
	Note     string `json:"note"`
}

// Item is a generic view of a loot entry used by the CLI and TUI.
type Item struct {
	ID       int
	IP       string
	URL      string
	Username string
	Password string
	Hash     string
	Domain   string
	Note     string
}

// State is the complete lootbox store.
type State struct {
	Version          int          `json:"version"`
	Hosts            []Host       `json:"hosts"`
	ActiveHost       *int         `json:"active_host"`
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
		Hosts:       []Host{},
		Credentials: []Credential{},
	}
}

// Label returns the singular user-facing label for a kind.
func (k Kind) Label() string {
	switch k {
	case KindHost:
		return "host"
	case KindCredential:
		return "credential"
	default:
		return string(k)
	}
}

// Title returns the plural section title for a kind.
func (k Kind) Title() string {
	switch k {
	case KindHost:
		return "Hosts"
	case KindCredential:
		return "Credentials"
	default:
		return string(k)
	}
}

// AllKinds lists the collections in display order.
var AllKinds = []Kind{KindHost, KindCredential}

// List returns a copy of the entries for kind in generic form.
func (s *State) List(kind Kind) []Item {
	switch kind {
	case KindHost:
		out := make([]Item, 0, len(s.Hosts))
		for _, e := range s.Hosts {
			out = append(out, Item{ID: e.ID, IP: e.IP, URL: e.URL, Note: e.Note})
		}
		return out
	case KindCredential:
		out := make([]Item, 0, len(s.Credentials))
		for _, e := range s.Credentials {
			out = append(out, Item{ID: e.ID, Username: e.Username, Password: e.Password, Hash: e.Hash, Domain: e.Domain, Note: e.Note})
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
	case KindHost:
		id = s.ActiveHost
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
	case KindHost:
		s.ActiveHost = id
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

func cleanOptionalLine(value, label string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	return CleanLine(value, label)
}

// CleanIP validates an optional IP address.
func CleanIP(value string) (string, error) {
	clean, err := cleanOptionalLine(value, "IP")
	if err != nil || clean == "" {
		return clean, err
	}
	if net.ParseIP(clean) == nil {
		return "", fmt.Errorf("invalid IP address '%s'", Sanitize(clean))
	}
	return clean, nil
}

// CleanURL validates an optional URL/domain value.
func CleanURL(value string) (string, error) {
	return cleanOptionalLine(value, "URL")
}

// ClassifyHostValue decides whether a free-form value is an IP or a URL/domain.
func ClassifyHostValue(value string) (ip, url string) {
	text := strings.TrimSpace(value)
	if text == "" {
		return "", ""
	}
	if net.ParseIP(text) != nil {
		return text, ""
	}
	return "", text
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

// AddHost adds a host entry with an IP, URL, or both.
func (s *State) AddHost(ip, url, note string, activate bool) (Item, error) {
	cleanIP, err := CleanIP(ip)
	if err != nil {
		return Item{}, err
	}
	cleanURL, err := CleanURL(url)
	if err != nil {
		return Item{}, err
	}
	if cleanIP == "" && cleanURL == "" {
		return Item{}, errors.New("host requires an IP, URL, or both")
	}
	for _, existing := range s.Hosts {
		if cleanIP != "" && existing.IP == cleanIP {
			return Item{}, fmt.Errorf("host with IP '%s' already exists (#%d)", Sanitize(cleanIP), existing.ID)
		}
		if cleanURL != "" && existing.URL == cleanURL {
			return Item{}, fmt.Errorf("host with URL '%s' already exists (#%d)", Sanitize(cleanURL), existing.ID)
		}
	}
	host := Host{ID: s.nextID(KindHost), IP: cleanIP, URL: cleanURL, Note: CleanNote(note)}
	s.Hosts = append(s.Hosts, host)
	if activate || s.Active(KindHost) == nil {
		id := host.ID
		s.setActiveID(KindHost, &id)
	}
	return Item{ID: host.ID, IP: host.IP, URL: host.URL, Note: host.Note}, nil
}

// AddCredential adds a credential entry.
func (s *State) AddCredential(username, password, hash, domain, note string, activate bool) (Item, error) {
	cleanUser, err := CleanLine(username, "username")
	if err != nil {
		return Item{}, err
	}
	cleanHash, err := cleanOptionalLine(hash, "hash")
	if err != nil {
		return Item{}, err
	}
	cleanDomain, err := cleanOptionalLine(domain, "domain")
	if err != nil {
		return Item{}, err
	}
	for _, existing := range s.Credentials {
		if existing.Username == cleanUser && existing.Password == password && existing.Hash == cleanHash && existing.Domain == cleanDomain {
			return Item{}, fmt.Errorf("credential '%s' already exists (#%d)", cleanUser, existing.ID)
		}
	}
	item := Item{ID: s.nextID(KindCredential), Username: cleanUser, Password: password, Hash: cleanHash, Domain: cleanDomain, Note: CleanNote(note)}
	s.Credentials = append(s.Credentials, Credential{
		ID:       item.ID,
		Username: item.Username,
		Password: item.Password,
		Hash:     item.Hash,
		Domain:   item.Domain,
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
	case KindHost:
		for i, e := range s.Hosts {
			if e.ID == id {
				s.Hosts = append(s.Hosts[:i], s.Hosts[i+1:]...)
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
	case KindHost:
		for i := range s.Hosts {
			if s.Hosts[i].ID == id {
				s.Hosts[i].Note = clean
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

// CombineCandidates returns hosts that can be combined with host id.
func (s *State) CombineCandidates(id int) []Item {
	var source *Host
	for i := range s.Hosts {
		if s.Hosts[i].ID == id {
			source = &s.Hosts[i]
			break
		}
	}
	if source == nil {
		return nil
	}
	wantURLOnly := source.IP != "" && source.URL == ""
	wantIPOnly := source.URL != "" && source.IP == ""
	if !wantURLOnly && !wantIPOnly {
		return nil
	}
	var out []Item
	for _, h := range s.Hosts {
		if h.ID == source.ID {
			continue
		}
		if wantURLOnly && h.IP == "" && h.URL != "" {
			out = append(out, Item{ID: h.ID, IP: h.IP, URL: h.URL, Note: h.Note})
		}
		if wantIPOnly && h.IP != "" && h.URL == "" {
			out = append(out, Item{ID: h.ID, IP: h.IP, URL: h.URL, Note: h.Note})
		}
	}
	return out
}

// CombineHosts merges an IP-only host with a URL-only host into one host.
func (s *State) CombineHosts(idA, idB int) (Item, error) {
	idxA, idxB := -1, -1
	for i := range s.Hosts {
		if s.Hosts[i].ID == idA {
			idxA = i
		}
		if s.Hosts[i].ID == idB {
			idxB = i
		}
	}
	if idxA == -1 {
		return Item{}, fmt.Errorf("host #%d not found", idA)
	}
	if idxB == -1 {
		return Item{}, fmt.Errorf("host #%d not found", idB)
	}
	if idA == idB {
		return Item{}, errors.New("cannot combine a host with itself")
	}
	a, b := s.Hosts[idxA], s.Hosts[idxB]
	aIPOnly := a.IP != "" && a.URL == ""
	aURLOnly := a.URL != "" && a.IP == ""
	bIPOnly := b.IP != "" && b.URL == ""
	bURLOnly := b.URL != "" && b.IP == ""
	var ipHost, urlHost Host
	switch {
	case aIPOnly && bURLOnly:
		ipHost, urlHost = a, b
	case bIPOnly && aURLOnly:
		ipHost, urlHost = b, a
	default:
		return Item{}, errors.New("combine requires one IP-only host and one URL-only host")
	}
	merged := ipHost
	merged.URL = urlHost.URL
	switch {
	case merged.Note == "":
		merged.Note = urlHost.Note
	case urlHost.Note != "" && urlHost.Note != merged.Note:
		merged.Note = merged.Note + "; " + urlHost.Note
	}
	hosts := make([]Host, 0, len(s.Hosts)-1)
	for _, h := range s.Hosts {
		switch h.ID {
		case urlHost.ID:
			continue
		case ipHost.ID:
			hosts = append(hosts, merged)
		default:
			hosts = append(hosts, h)
		}
	}
	s.Hosts = hosts
	if s.ActiveHost != nil && *s.ActiveHost == urlHost.ID {
		id := merged.ID
		s.ActiveHost = &id
	}
	return Item{ID: merged.ID, IP: merged.IP, URL: merged.URL, Note: merged.Note}, nil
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
		user := item.Username
		if item.Domain != "" {
			user = item.Domain + `\` + user
		}
		password := item.Password
		if password == "" {
			password = "(empty)"
		}
		text = fmt.Sprintf("%s / %s", user, password)
		if item.Hash != "" {
			text += " / hash " + item.Hash
		}
	} else {
		parts := make([]string, 0, 2)
		if item.IP != "" {
			parts = append(parts, item.IP)
		}
		if item.URL != "" {
			parts = append(parts, item.URL)
		}
		text = strings.Join(parts, " / ")
	}
	if item.Note != "" {
		text += " - " + item.Note
	}
	return Sanitize(text)
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// ShellQuote quotes a string for safe use in POSIX shells.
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
	lines := []string{
		"# Generated by lootbox; do not edit.",
		"unset LB_TARGET",
		"unset LB_DOMAIN",
	}
	if host := s.Active(KindHost); host != nil {
		if host.IP != "" {
			lines = append(lines, "export LB_IP="+ShellQuote(host.IP))
		} else {
			lines = append(lines, "unset LB_IP")
		}
		if host.URL != "" {
			lines = append(lines, "export LB_URL="+ShellQuote(host.URL))
		} else {
			lines = append(lines, "unset LB_URL")
		}
	} else {
		lines = append(lines, "unset LB_IP", "unset LB_URL")
	}

	if cred := s.Active(KindCredential); cred != nil {
		lines = append(lines, "export LB_USER="+ShellQuote(cred.Username))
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

	if _, hasHosts := obj["hosts"]; hasHosts {
		hosts, err := parseEntries("hosts")
		if err != nil {
			return nil, err
		}
		seen := map[int]bool{}
		for _, entry := range hosts {
			id, err := parseID("hosts", entry, seen)
			if err != nil {
				return nil, err
			}
			ip := strings.TrimSpace(toString(entry["ip"]))
			url := strings.TrimSpace(toString(entry["url"]))
			note := toString(entry["note"])
			if ip == "" && url == "" {
				return nil, fmt.Errorf("state field 'hosts' contains host #%d without an IP or URL", id)
			}
			if ip != "" && net.ParseIP(ip) == nil {
				return nil, fmt.Errorf("state field 'hosts' contains host #%d with invalid IP '%s'", id, Sanitize(ip))
			}
			s.Hosts = append(s.Hosts, Host{ID: id, IP: ip, URL: url, Note: note})
		}
		s.ActiveHost = parseActive("active_host")
	} else {
		// Migrate legacy targets/domains into unified hosts.
		migrateErr := migrateLegacyHosts(s, obj, parseEntries, parseID, parseActive)
		if migrateErr != nil {
			return nil, migrateErr
		}
	}

	creds, err := parseEntries("credentials")
	if err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	for _, entry := range creds {
		id, err := parseID("credentials", entry, seen)
		if err != nil {
			return nil, err
		}
		s.Credentials = append(s.Credentials, Credential{
			ID:       id,
			Username: toString(entry["username"]),
			Password: toString(entry["password"]),
			Hash:     toString(entry["hash"]),
			Domain:   toString(entry["domain"]),
			Note:     toString(entry["note"]),
		})
	}
	s.ActiveCredential = parseActive("active_credential")
	s.LHost = toString(obj["lhost"])
	s.LPort = toString(obj["lport"])
	s.Version = Version
	return s, nil
}

func migrateLegacyHosts(
	s *State,
	obj map[string]any,
	parseEntries func(string) ([]map[string]any, error),
	parseID func(string, map[string]any, map[int]bool) (int, error),
	parseActive func(string) *int,
) error {
	targets, err := parseEntries("targets")
	if err != nil {
		return err
	}
	domains, err := parseEntries("domains")
	if err != nil {
		return err
	}
	nextID := 1
	targetMap := map[int]int{}
	seen := map[int]bool{}
	for _, entry := range targets {
		oldID, err := parseID("targets", entry, seen)
		if err != nil {
			return err
		}
		value := strings.TrimSpace(toString(entry["value"]))
		ip, url := ClassifyHostValue(value)
		if ip == "" && url == "" {
			continue
		}
		host := Host{ID: nextID, IP: ip, URL: url, Note: toString(entry["note"])}
		s.Hosts = append(s.Hosts, host)
		targetMap[oldID] = nextID
		nextID++
	}
	domainMap := map[int]int{}
	seen = map[int]bool{}
	for _, entry := range domains {
		oldID, err := parseID("domains", entry, seen)
		if err != nil {
			return err
		}
		value := strings.TrimSpace(toString(entry["value"]))
		if value == "" {
			continue
		}
		host := Host{ID: nextID, URL: value, Note: toString(entry["note"])}
		s.Hosts = append(s.Hosts, host)
		domainMap[oldID] = nextID
		nextID++
	}
	var targetHostID, domainHostID *int
	if old := parseActive("active_target"); old != nil {
		if id, ok := targetMap[*old]; ok {
			targetHostID = &id
		}
	}
	if old := parseActive("active_domain"); old != nil {
		if id, ok := domainMap[*old]; ok {
			domainHostID = &id
		}
	}
	switch {
	case targetHostID != nil && domainHostID != nil:
		combined := false
		if _, err := s.CombineHosts(*targetHostID, *domainHostID); err == nil {
			combined = true
		}
		if combined {
			id := *targetHostID
			s.ActiveHost = &id
		} else {
			id := *targetHostID
			s.ActiveHost = &id
		}
	case targetHostID != nil:
		id := *targetHostID
		s.ActiveHost = &id
	case domainHostID != nil:
		id := *domainHostID
		s.ActiveHost = &id
	}
	_ = obj
	return nil
}
