package state

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestMachineName(t *testing.T) {
	s := &State{Machines: map[string]*Attached{
		"bai-dev": {Machine: "bai-dev", SessionID: "11111111-aaaa-bbbb-cccc-dddddddddddd"},
	}}
	none := func(string) bool { return false }
	if n := s.MachineName("dev", "11111111-aaaa-bbbb-cccc-dddddddddddd", none); n != "bai-dev" {
		t.Errorf("same session keeps its name: %s", n)
	}
	if n := s.MachineName("dev", "22222222-aaaa-bbbb-cccc-dddddddddddd", none); n != "bai-dev-222222" {
		t.Errorf("another session with the name: %s", n)
	}
	if n := s.MachineName("my session/x", "33333333-aaaa-bbbb-cccc-dddddddddddd", none); n != "bai-my-session-x" {
		t.Errorf("unsafe characters: %s", n)
	}
	taken := func(n string) bool { return n == "bai-web" }
	if n := s.MachineName("web", "44444444-aaaa-bbbb-cccc-dddddddddddd", taken); n != "bai-web-444444" {
		t.Errorf("name used by another hc machine: %s", n)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/local/bin/bai-herdr": "/usr/local/bin/bai-herdr",
		"/Users/a b/bin":           "'/Users/a b/bin'",
		"it's":                     `'it'\''s'`,
		"":                         "''",
	} {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

// The generated config must parse: ssh -G prints the resolved options of a Host.
func TestSSHConfigParses(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh")
	}
	dir := t.TempDir() + "/with space"
	t.Setenv("BAI_HERDR_STATE", dir)
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id := "0d943567-0252-4fb7-8644-91f5e105874c"
	s.Machines["bai-x"] = &Attached{Machine: "bai-x", Profile: "devlab", SessionID: id, Identity: s.KeyPath(id)}
	if err := s.Save("/opt/my tools/bai-herdr"); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("ssh", "-G", "-F", s.SSHConfig(), "bai-x").CombinedOutput()
	if err != nil {
		t.Fatalf("ssh -G: %v\n%s", err, out)
	}
	got := string(out)
	for _, want := range []string{
		"hostname " + id,
		"user work",
		"hostkeyalias bai-" + id,
		"proxycommand '/opt/my tools/bai-herdr' tunnel --profile devlab %h",
		"identityfile " + strings.ToLower(s.KeyPath(id)),
		"batchmode yes",
	} {
		if !strings.Contains(strings.ToLower(got), strings.ToLower(want)) {
			t.Errorf("ssh -G lacks %q", want)
		}
	}
	if fi, err := os.Stat(s.SSHConfig()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("ssh_config mode: %v %v", fi.Mode(), err)
	}
}
