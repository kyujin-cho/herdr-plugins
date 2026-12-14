// Package profile stores Backend.AI endpoints and access keys; secret keys go to the OS keychain.
package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

const keychainService = "bai-herdr"

// Profile is one manager endpoint and one keypair.
type Profile struct {
	Name      string `json:"-"`
	Endpoint  string `json:"endpoint"`
	AccessKey string `json:"access_key"`
	AllowHTTP bool   `json:"allow_http,omitempty"`
}

// Store is ~/.config/bai-herdr/profiles.json.
type Store struct {
	Current  string              `json:"current"`
	Profiles map[string]*Profile `json:"profiles"`
	path     string
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,31}$`)

// ValidName reports whether a profile name is usable in file names and machine names.
func ValidName(n string) bool { return nameRe.MatchString(n) }

// ConfigDir is $BAI_HERDR_CONFIG or ~/.config/bai-herdr.
func ConfigDir() string {
	if d := os.Getenv("BAI_HERDR_CONFIG"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "bai-herdr")
}

// Load reads the store; a missing file is an empty store.
func Load() (*Store, error) {
	s := &Store{Profiles: map[string]*Profile{}, path: filepath.Join(ConfigDir(), "profiles.json")}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	if s.Profiles == nil {
		s.Profiles = map[string]*Profile{}
	}
	for n, p := range s.Profiles {
		p.Name = n
	}
	return s, nil
}

// Save writes the store atomically (0600).
func (s *Store) Save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Names lists profile names, sorted.
func (s *Store) Names() []string {
	var n []string
	for k := range s.Profiles {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// Get returns the named profile, or the current one when name is empty.
func (s *Store) Get(name string) (*Profile, error) {
	if name == "" {
		name = os.Getenv("BAI_HERDR_PROFILE")
	}
	if name == "" {
		name = s.Current
	}
	if name == "" {
		if len(s.Profiles) == 1 {
			for _, p := range s.Profiles {
				return p, nil
			}
		}
		return nil, errors.New("no profile selected: run `bai-herdr profile add <name> --endpoint URL --access-key KEY`")
	}
	p, ok := s.Profiles[name]
	if !ok {
		return nil, fmt.Errorf("no profile %q (have: %s)", name, strings.Join(s.Names(), ", "))
	}
	return p, nil
}

// CheckEndpoint refuses plain http to a non-loopback host unless allowed: the container's private
// key is downloaded over this connection.
func CheckEndpoint(endpoint string, allowHTTP bool) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("endpoint %q is not an http(s) URL", endpoint)
	}
	if u.Scheme == "https" || allowHTTP {
		return nil
	}
	host := u.Hostname()
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("endpoint %s is plain http: the session's ssh private key would cross the network unencrypted; use https, or pass --allow-http for a trusted network", endpoint)
}

// SetSecret stores the secret key. macOS: Keychain via `security -i` (the secret goes over
// stdin, not argv). Elsewhere: a 0600 file under the config dir.
func SetSecret(profile, secret string) error {
	if runtime.GOOS == "darwin" {
		cmd := exec.Command("/usr/bin/security", "-i")
		cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -l %s -w %s\n",
			keychainService, quote(profile), quote("bai-herdr "+profile), quote(secret)))
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		cmd.Stdout = &stderr
		if err := cmd.Run(); err != nil || strings.Contains(stderr.String(), "rror") {
			return fmt.Errorf("keychain: %v %s", err, strings.TrimSpace(stderr.String()))
		}
		return nil
	}
	dir := filepath.Join(ConfigDir(), "secrets")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, profile), []byte(secret+"\n"), 0o600)
}

// Secret reads the stored secret key.
func Secret(profile string) (string, error) {
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", keychainService, "-a", profile, "-w").Output()
		if err != nil {
			return "", fmt.Errorf("no secret key for profile %q in the Keychain; run `bai-herdr profile add` again", profile)
		}
		return strings.TrimRight(string(out), "\r\n"), nil
	}
	b, err := os.ReadFile(filepath.Join(ConfigDir(), "secrets", profile))
	if err != nil {
		return "", fmt.Errorf("no secret key for profile %q: %w", profile, err)
	}
	return strings.TrimSpace(string(b)), nil
}

// DeleteSecret removes the stored secret key; a missing one is not an error.
func DeleteSecret(profile string) {
	if runtime.GOOS == "darwin" {
		_ = exec.Command("/usr/bin/security", "delete-generic-password", "-s", keychainService, "-a", profile).Run()
		return
	}
	_ = os.Remove(filepath.Join(ConfigDir(), "secrets", profile))
}

// quote makes a word for `security -i`, which splits its input lines like a shell.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
