package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	workspaceVersion    = 1
	defaultLootboxID    = "default"
	defaultLootboxName  = "Default"
	workspaceRegistFile = "lootboxes.json"
)

// Lootbox describes one named set of lootbox collections.
type Lootbox struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type workspaceRegistry struct {
	Version   int       `json:"version"`
	Active    string    `json:"active"`
	Lootboxes []Lootbox `json:"lootboxes"`
}

// Workspace manages multiple lootbox collections sharing one env file.
type Workspace struct {
	BasePath     string
	Dir          string
	EnvPath      string
	RegistryPath string

	registry workspaceRegistry
}

// OpenWorkspace opens the workspace for the configured state location.
func OpenWorkspace() (*Workspace, error) {
	return OpenWorkspaceAt(StatePath())
}

// OpenWorkspaceAt opens (or initializes) the workspace rooted at basePath.
// The default lootbox uses basePath itself so existing single-store installs
// continue to work transparently.
func OpenWorkspaceAt(basePath string) (*Workspace, error) {
	if basePath == "" {
		basePath = StatePath()
	}
	abs, err := filepath.Abs(basePath)
	if err == nil {
		basePath = abs
	}
	dir := filepath.Dir(basePath)
	ws := &Workspace{
		BasePath:     basePath,
		Dir:          dir,
		EnvPath:      EnvFilePath(basePath),
		RegistryPath: filepath.Join(dir, workspaceRegistFile),
	}

	changed := false
	data, readErr := os.ReadFile(ws.RegistryPath)
	switch {
	case readErr == nil:
		if os.PathSeparator == '/' {
			_ = os.Chmod(ws.RegistryPath, 0o600)
		}
		if err := json.Unmarshal(data, &ws.registry); err != nil {
			return nil, fmt.Errorf("could not parse lootbox registry '%s': %w", Sanitize(ws.RegistryPath), err)
		}
		if ws.registry.Version != workspaceVersion {
			ws.registry.Version = workspaceVersion
			changed = true
		}
		if ws.registry.Lootboxes == nil {
			ws.registry.Lootboxes = []Lootbox{}
		}
		seenIDs := map[string]bool{}
		for _, lb := range ws.registry.Lootboxes {
			if lb.ID == "" || lb.Name == "" {
				return nil, fmt.Errorf("lootbox registry '%s' contains an invalid entry", Sanitize(ws.RegistryPath))
			}
			if seenIDs[lb.ID] {
				return nil, fmt.Errorf("lootbox registry '%s' contains duplicate id %q", Sanitize(ws.RegistryPath), lb.ID)
			}
			seenIDs[lb.ID] = true
		}
		if !seenIDs[defaultLootboxID] {
			ws.registry.Lootboxes = append([]Lootbox{{ID: defaultLootboxID, Name: defaultLootboxName}}, ws.registry.Lootboxes...)
			changed = true
		}
		if !ws.idExists(ws.registry.Active) {
			ws.registry.Active = defaultLootboxID
			changed = true
		}
	case errors.Is(readErr, os.ErrNotExist):
		if err := ensureParentDir(basePath); err != nil {
			return nil, err
		}
		ws.registry = workspaceRegistry{
			Version: workspaceVersion,
			Active:  defaultLootboxID,
			Lootboxes: []Lootbox{
				{ID: defaultLootboxID, Name: defaultLootboxName},
			},
		}
		changed = true
	default:
		return nil, fmt.Errorf("could not read lootbox registry '%s': %w", Sanitize(ws.RegistryPath), readErr)
	}

	// Ensure the default collection file exists on first startup (or if it was
	// removed while the registry remained).
	if _, err := os.Stat(ws.BasePath); errors.Is(err, os.ErrNotExist) {
		encoded, encErr := encodeStateJSON(Default())
		if encErr != nil {
			return nil, encErr
		}
		if err := atomicWrite(ws.BasePath, encoded, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}

	if changed {
		if err := ws.saveRegistry(); err != nil {
			return nil, err
		}
	}
	return ws, nil
}

func (w *Workspace) idExists(id string) bool {
	for _, lb := range w.registry.Lootboxes {
		if lb.ID == id {
			return true
		}
	}
	return false
}

func (w *Workspace) saveRegistry() error {
	w.registry.Version = workspaceVersion
	w.registry.Lootboxes = append([]Lootbox(nil), w.registry.Lootboxes...)
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(w.registry); err != nil {
		return err
	}
	return atomicWrite(w.RegistryPath, []byte(buf.String()), 0o600)
}

// Lootboxes returns the available lootboxes in registry order.
func (w *Workspace) Lootboxes() []Lootbox {
	out := make([]Lootbox, len(w.registry.Lootboxes))
	copy(out, w.registry.Lootboxes)
	return out
}

// ActiveID returns the id of the active lootbox.
func (w *Workspace) ActiveID() string {
	return w.registry.Active
}

// Active returns the active lootbox descriptor.
func (w *Workspace) Active() Lootbox {
	for _, lb := range w.registry.Lootboxes {
		if lb.ID == w.registry.Active {
			return lb
		}
	}
	return Lootbox{ID: defaultLootboxID, Name: defaultLootboxName}
}

// ActiveName returns the display name of the active lootbox.
func (w *Workspace) ActiveName() string {
	return w.Active().Name
}

// PathFor returns the state file path for a lootbox id.
func (w *Workspace) PathFor(id string) string {
	if id == defaultLootboxID {
		return w.BasePath
	}
	return filepath.Join(w.Dir, "lootbox-"+id+".json")
}

// ActivePath returns the state file path of the active lootbox.
func (w *Workspace) ActivePath() string {
	return w.PathFor(w.registry.Active)
}

// Resolve finds a lootbox by name or id (case-insensitive).
func (w *Workspace) Resolve(query string) (Lootbox, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return Lootbox{}, errors.New("lootbox name cannot be empty")
	}
	for _, lb := range w.registry.Lootboxes {
		if strings.EqualFold(lb.ID, query) || strings.EqualFold(lb.Name, query) {
			return lb, nil
		}
	}
	return Lootbox{}, fmt.Errorf("lootbox '%s' not found", Sanitize(query))
}

// SetActive selects an existing lootbox as active and persists the choice.
func (w *Workspace) SetActive(id string) (Lootbox, error) {
	for _, lb := range w.registry.Lootboxes {
		if lb.ID == id {
			old := w.registry.Active
			w.registry.Active = lb.ID
			if err := w.saveRegistry(); err != nil {
				w.registry.Active = old
				return Lootbox{}, err
			}
			return lb, nil
		}
	}
	return Lootbox{}, fmt.Errorf("lootbox '%s' not found", Sanitize(id))
}

func slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) > 32 {
		slug = strings.Trim(slug[:32], "-")
	}
	if slug == "" {
		slug = "lootbox"
	}
	return slug
}

// Create adds a new empty lootbox, makes it active, and persists the registry.
func (w *Workspace) Create(name string) (Lootbox, error) {
	clean, err := CleanLine(name, "lootbox name")
	if err != nil {
		return Lootbox{}, err
	}
	for _, lb := range w.registry.Lootboxes {
		if strings.EqualFold(lb.Name, clean) {
			return Lootbox{}, fmt.Errorf("lootbox '%s' already exists", clean)
		}
	}
	baseSlug := slugify(clean)
	candidate := baseSlug
	for i := 2; ; i++ {
		if candidate != defaultLootboxID && !w.idExists(candidate) {
			path := w.PathFor(candidate)
			_, statErr := os.Stat(path)
			if errors.Is(statErr, os.ErrNotExist) {
				break
			}
			if statErr != nil {
				return Lootbox{}, statErr
			}
		}
		if i > 10000 {
			return Lootbox{}, errors.New("could not allocate a unique lootbox id")
		}
		candidate = fmt.Sprintf("%s-%d", baseSlug, i)
	}
	lb := Lootbox{ID: candidate, Name: clean}
	newPath := w.PathFor(candidate)
	encoded, err := encodeStateJSON(Default())
	if err != nil {
		return Lootbox{}, err
	}
	if err := atomicWrite(newPath, encoded, 0o600); err != nil {
		return Lootbox{}, err
	}
	oldActive := w.registry.Active
	w.registry.Lootboxes = append(w.registry.Lootboxes, lb)
	w.registry.Active = lb.ID
	if err := w.saveRegistry(); err != nil {
		w.registry.Lootboxes = w.registry.Lootboxes[:len(w.registry.Lootboxes)-1]
		w.registry.Active = oldActive
		_ = os.Remove(newPath)
		return Lootbox{}, err
	}
	return lb, nil
}

// SyncEnvFile updates the generated env file to match state. If the state has
// no active values, the env file is removed.
func SyncEnvFile(s *State, statePath string) error {
	if s.HasActiveEnv() {
		_, err := WriteEnvFile(s, statePath)
		return err
	}
	envPath := EnvFilePath(statePath)
	if err := os.Remove(envPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("could not remove env file '%s': %w", Sanitize(envPath), err)
	}
	return nil
}
