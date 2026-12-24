package state

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/crypto/scrypt"
	"golang.org/x/term"
)

const (
	encryptedFormat  = "lootbox-encrypted-v1"
	scryptN          = 1 << 15
	scryptR          = 8
	scryptP          = 1
	encryptionKeyLen = 32
)

const (
	maxScryptN = 1 << 17
	maxScryptR = 16
	maxScryptP = 4
)

type encryptionInfo struct {
	key  []byte
	salt []byte
	n    int
	r    int
	p    int
}

type encryptedEnvelope struct {
	Format     string `json:"format"`
	KDF        string `json:"kdf"`
	N          int    `json:"n"`
	R          int    `json:"r"`
	P          int    `json:"p"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// Encrypted reports whether the loaded state was decrypted and will be saved
// encrypted again.
func (s *State) Encrypted() bool {
	return s != nil && s.encryption != nil
}

// HasActiveEnv reports whether any environment variable would be exported for
// the current state.
func (s *State) HasActiveEnv() bool {
	return s.Active(KindHost) != nil ||
		s.Active(KindCredential) != nil ||
		s.LHost != "" ||
		s.LPort != ""
}

// ClearActive clears all active selections and listener settings while leaving
// the stored loot entries intact.
func (s *State) ClearActive() {
	s.ActiveHost = nil
	s.ActiveCredential = nil
	s.LHost = ""
	s.LPort = ""
}

func encodeStateJSON(s *State) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func parseStateJSON(data []byte) (*State, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			err = errors.New("unexpected trailing data")
		}
		return nil, err
	}
	return normalize(raw)
}

func validateScryptParams(n, r, p int) error {
	if n < 2 || n > maxScryptN || (n&(n-1)) != 0 || r < 1 || r > maxScryptR || p < 1 || p > maxScryptP {
		return errors.New("invalid encryption parameters")
	}
	return nil
}

func deriveKey(passphrase string, salt []byte, n, r, p int) ([]byte, error) {
	if err := validateScryptParams(n, r, p); err != nil {
		return nil, err
	}
	return scrypt.Key([]byte(passphrase), salt, n, r, p, encryptionKeyLen)
}

// ReadPassphraseFile reads an encryption passphrase from a file, trimming
// trailing newlines and refusing files readable by group or others.
func ReadPassphraseFile(path string) (string, error) {
	full := ExpandHome(strings.TrimSpace(path))
	info, err := os.Stat(full)
	if err != nil {
		return "", fmt.Errorf("could not read passphrase file '%s': %w", Sanitize(path), err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("passphrase file '%s' is a directory", Sanitize(path))
	}
	if os.PathSeparator == '/' && info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("passphrase file '%s' must not be accessible by group or others (chmod 600)", Sanitize(path))
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", fmt.Errorf("could not read passphrase file '%s': %w", Sanitize(path), err)
	}
	passphrase := strings.TrimRight(string(data), "\r\n")
	if passphrase == "" {
		return "", errors.New("passphrase file is empty")
	}
	return passphrase, nil
}

func passphraseFromEnv() (string, bool, error) {
	if file := strings.TrimSpace(os.Getenv("LOOTBOX_PASSPHRASE_FILE")); file != "" {
		passphrase, err := ReadPassphraseFile(file)
		if err != nil {
			return "", true, err
		}
		return passphrase, true, nil
	}
	if value := os.Getenv("LOOTBOX_PASSPHRASE"); value != "" {
		return value, true, nil
	}
	return "", false, nil
}

func promptHidden(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	raw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func existingPassphrase() (string, error) {
	if value, ok, err := passphraseFromEnv(); ok {
		if err != nil {
			return "", err
		}
		if value == "" {
			return "", errors.New("passphrase cannot be empty")
		}
		return value, nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New("state is encrypted: set LOOTBOX_PASSPHRASE or LOOTBOX_PASSPHRASE_FILE, or run on an interactive terminal")
	}
	value, err := promptHidden("Lootbox passphrase: ")
	if err != nil {
		return "", err
	}
	if value == "" {
		return "", errors.New("passphrase cannot be empty")
	}
	return value, nil
}

func newPassphrase() (string, error) {
	if value, ok, err := passphraseFromEnv(); ok {
		if err != nil {
			return "", err
		}
		if value == "" {
			return "", errors.New("passphrase cannot be empty")
		}
		return value, nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New("encryption requires a passphrase: set LOOTBOX_PASSPHRASE or LOOTBOX_PASSPHRASE_FILE, or run on an interactive terminal")
	}
	first, err := promptHidden("New lootbox passphrase: ")
	if err != nil {
		return "", err
	}
	if first == "" {
		return "", errors.New("passphrase cannot be empty")
	}
	second, err := promptHidden("Confirm passphrase: ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("passphrases do not match")
	}
	return first, nil
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

func marshalEncrypted(s *State, info *encryptionInfo) ([]byte, error) {
	plain, err := encodeStateJSON(s)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(info.key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	ciphertext := gcm.Seal(nil, nonce, plain, []byte(encryptedFormat))
	env := encryptedEnvelope{
		Format:     encryptedFormat,
		KDF:        "scrypt",
		N:          info.n,
		R:          info.r,
		P:          info.p,
		Salt:       base64.StdEncoding.EncodeToString(info.salt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(env); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func detectEncryptedEnvelope(data []byte) (*encryptedEnvelope, bool) {
	var probe struct {
		Format string `json:"format"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, false
	}
	if probe.Format != encryptedFormat {
		return nil, false
	}
	var env encryptedEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, false
	}
	return &env, true
}

func loadEncryptedStateWithPassphrase(path string, env *encryptedEnvelope, passphrase string) (*State, error) {
	if env.KDF != "scrypt" {
		return nil, fmt.Errorf("could not decrypt state file '%s': unsupported key derivation function %q", Sanitize(path), env.KDF)
	}
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil || len(salt) < 8 {
		return nil, fmt.Errorf("could not decrypt state file '%s': invalid salt", Sanitize(path))
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return nil, fmt.Errorf("could not decrypt state file '%s': invalid nonce", Sanitize(path))
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("could not decrypt state file '%s': invalid ciphertext", Sanitize(path))
	}
	if err := validateScryptParams(env.N, env.R, env.P); err != nil {
		return nil, fmt.Errorf("could not decrypt state file '%s': %w", Sanitize(path), err)
	}
	if passphrase == "" {
		return nil, errors.New("passphrase cannot be empty")
	}
	key, err := deriveKey(passphrase, salt, env.N, env.R, env.P)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		zeroBytes(key)
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		zeroBytes(key)
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		zeroBytes(key)
		return nil, fmt.Errorf("could not decrypt state file '%s': invalid nonce length", Sanitize(path))
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(encryptedFormat))
	if err != nil {
		zeroBytes(key)
		return nil, fmt.Errorf("could not decrypt state file '%s': wrong passphrase or corrupted data", Sanitize(path))
	}
	s, err := parseStateJSON(plain)
	if err != nil {
		zeroBytes(key)
		return nil, fmt.Errorf("could not parse state file '%s': %w", Sanitize(path), err)
	}
	s.encryption = &encryptionInfo{key: key, salt: salt, n: env.N, r: env.R, p: env.P}
	return s, nil
}

func loadEncryptedState(path string, env *encryptedEnvelope) (*State, error) {
	passphrase, err := existingPassphrase()
	if err != nil {
		return nil, err
	}
	return loadEncryptedStateWithPassphrase(path, env, passphrase)
}

// PassphraseFromEnv returns a passphrase supplied via LOOTBOX_PASSPHRASE or
// LOOTBOX_PASSPHRASE_FILE, if present.
func PassphraseFromEnv() (string, bool, error) {
	return passphraseFromEnv()
}

// IsEncryptedFile reports whether path contains an encrypted state envelope.
func IsEncryptedFile(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	_, ok := detectEncryptedEnvelope(data)
	return ok, nil
}

// LoadWithPassphrase loads a state file using an explicit passphrase when the
// file is encrypted. It never prompts on the terminal.
func LoadWithPassphrase(path, passphrase string) (*State, error) {
	if path == "" {
		path = StatePath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return nil, fmt.Errorf("could not read state file '%s': %w", Sanitize(path), err)
	}
	if runtimeSupportsPermissions() {
		_ = os.Chmod(path, 0o600)
	}
	if env, ok := detectEncryptedEnvelope(data); ok {
		return loadEncryptedStateWithPassphrase(path, env, passphrase)
	}
	s, err := parseStateJSON(data)
	if err != nil {
		return nil, fmt.Errorf("could not parse state file '%s': %w", Sanitize(path), err)
	}
	return s, nil
}

// Encrypt converts the state store at path to an encrypted file using a
// passphrase from LOOTBOX_PASSPHRASE, LOOTBOX_PASSPHRASE_FILE, or an interactive
// prompt. The plaintext file is overwritten and removed before the encrypted
// file is put in place.
func Encrypt(s *State, path string) error {
	if s.Encrypted() {
		return errors.New("state store is already encrypted")
	}
	passphrase, err := newPassphrase()
	if err != nil {
		return err
	}
	return EncryptWithPassphrase(s, path, passphrase)
}

// EncryptWithPassphrase encrypts the state store at path using the supplied
// passphrase.
func EncryptWithPassphrase(s *State, path, passphrase string) error {
	if path == "" {
		path = StatePath()
	}
	if s.Encrypted() {
		return errors.New("state store is already encrypted")
	}
	if passphrase == "" {
		return errors.New("passphrase cannot be empty")
	}
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return err
	}
	key, err := deriveKey(passphrase, salt, scryptN, scryptR, scryptP)
	if err != nil {
		return err
	}
	info := &encryptionInfo{key: key, salt: salt, n: scryptN, r: scryptR, p: scryptP}
	data, err := marshalEncrypted(s, info)
	if err != nil {
		zeroBytes(key)
		return err
	}
	if _, statErr := os.Stat(path); statErr == nil {
		if err := secureReplaceFile(path, data, 0o600); err != nil {
			zeroBytes(key)
			return err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		zeroBytes(key)
		return statErr
	} else {
		if err := atomicWrite(path, data, 0o600); err != nil {
			zeroBytes(key)
			return err
		}
	}
	s.encryption = info
	return nil
}

// EncryptWithPassphraseFile encrypts the state store using a passphrase read
// from a file.
func EncryptWithPassphraseFile(s *State, path, passphraseFile string) error {
	passphrase, err := ReadPassphraseFile(passphraseFile)
	if err != nil {
		return err
	}
	return EncryptWithPassphrase(s, path, passphrase)
}

// Decrypt removes encryption from the state store at path and writes plaintext.
func Decrypt(s *State, path string) error {
	if path == "" {
		path = StatePath()
	}
	if !s.Encrypted() {
		return errors.New("state store is not encrypted")
	}
	data, err := encodeStateJSON(s)
	if err != nil {
		return err
	}
	old := s.encryption
	s.encryption = nil
	if err := atomicWrite(path, data, 0o600); err != nil {
		s.encryption = old
		return err
	}
	zeroBytes(old.key)
	return nil
}

// UnsetScript returns a shell snippet that unsets every lootbox variable.
func UnsetScript() string {
	return strings.Join([]string{
		"# Generated by lootbox; do not edit.",
		"unset LB_TARGET",
		"unset LB_DOMAIN",
		"unset LB_IP",
		"unset LB_URL",
		"unset LB_USER",
		"unset LB_PASS",
		"unset LHOST",
		"unset LPORT",
	}, "\n") + "\n"
}

// Deactivate clears all active environment values (keeping stored loot entries)
// and removes the generated env file.
func Deactivate(s *State, path string) error {
	if path == "" {
		path = StatePath()
	}
	s.ClearActive()
	if _, statErr := os.Stat(path); statErr == nil {
		if err := SaveStateOnly(s, path); err != nil {
			return err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	envPath := EnvFilePath(path)
	if err := os.Remove(envPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("could not remove env file '%s': %w", envPath, err)
	}
	return nil
}

func overwriteAndRemove(path string, passes int) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	size := info.Size()
	buf := make([]byte, 32*1024)
	for pass := 0; pass < passes; pass++ {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			_ = f.Close()
			return err
		}
		remaining := size
		for remaining > 0 {
			n := int64(len(buf))
			if remaining < n {
				n = remaining
			}
			if _, err := io.ReadFull(rand.Reader, buf[:n]); err != nil {
				_ = f.Close()
				return err
			}
			if _, err := f.Write(buf[:n]); err != nil {
				_ = f.Close()
				return err
			}
			remaining -= n
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Remove(path)
}

func secureRemove(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return os.Remove(path)
	}
	if shredPath, err := exec.LookPath("shred"); err == nil {
		cmd := exec.Command(shredPath, "-z", "-n", "3", "--", path)
		if _, runErr := cmd.CombinedOutput(); runErr == nil {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		}
	}
	return overwriteAndRemove(path, 3)
}

func secureReplaceFile(path string, data []byte, mode os.FileMode) error {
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
	if _, err := tmp.Write(data); err != nil {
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
	if err := secureRemove(path); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	success = true
	return nil
}

// Nuke securely removes the stored state and generated env file (plus any
// leftover atomic-write temp files for them) using shred when available and a
// multi-pass overwrite fallback otherwise.
func Nuke(path string) error {
	if path == "" {
		path = StatePath()
	}
	dir := filepath.Dir(path)
	regPath := filepath.Join(dir, workspaceRegistFile)
	targets := []string{EnvFilePath(path), path, regPath}
	if defaultPath := StatePath(); filepath.Dir(defaultPath) == dir {
		targets = append(targets, defaultPath)
	}
	if data, err := os.ReadFile(regPath); err == nil {
		var reg workspaceRegistry
		if json.Unmarshal(data, &reg) == nil {
			for _, lb := range reg.Lootboxes {
				if lb.ID == defaultLootboxID {
					targets = append(targets, path)
				} else if lb.ID != "" && !strings.ContainsAny(lb.ID, `/\\`) {
					targets = append(targets, filepath.Join(dir, "lootbox-"+lb.ID+".json"))
				}
			}
		}
	}
	if matches, err := filepath.Glob(filepath.Join(dir, "lootbox-*.json")); err == nil {
		targets = append(targets, matches...)
	}

	var all []string
	for _, base := range targets {
		all = append(all, base)
		pattern := filepath.Join(filepath.Dir(base), "."+filepath.Base(base)+".*")
		if matches, err := filepath.Glob(pattern); err == nil {
			all = append(all, matches...)
		}
	}
	seen := map[string]bool{}
	for _, target := range all {
		if seen[target] {
			continue
		}
		seen[target] = true
		if err := secureRemove(target); err != nil {
			return err
		}
	}
	return nil
}

// Sanitize strips terminal escape sequences and control characters from
// untrusted display text so stored values cannot inject into the UI output.
func Sanitize(s string) string {
	stripped := ansi.Strip(s)
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return -1
		}
		return r
	}, stripped)
}

// DescribeMasked formats an entry for display with credentials masked.
func DescribeMasked(kind Kind, item Item) string {
	if kind == KindCredential {
		if item.Password != "" {
			item.Password = "••••••••"
		}
		if item.Hash != "" {
			item.Hash = "••••••••"
		}
	}
	return Describe(kind, item)
}
