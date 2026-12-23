package main

import (
	"flag"
	"strings"
	"testing"

	"baiherdr/internal/state"
)

func TestExtractKey(t *testing.T) {
	pem := "-----BEGIN RSA PRIVATE KEY-----\nMIIabc\n-----END RSA PRIVATE KEY-----"
	for name, in := range map[string]string{
		"plain":         pem + "\n",
		"tar padding":   "id_container\x00\x00\x00ustar\x00" + pem + "\n\x00\x00\x00\x00",
		"openssh block": strings.ReplaceAll(pem, "RSA", "OPENSSH"),
	} {
		got := string(extractKey([]byte(in)))
		if !strings.HasPrefix(got, "-----BEGIN ") || !strings.HasSuffix(got, "PRIVATE KEY-----\n") || strings.Contains(got, "\x00") {
			t.Errorf("%s: %q", name, got)
		}
	}
	if extractKey([]byte("")) != nil || extractKey([]byte("-----BEGIN X-----\nabc")) != nil {
		t.Error("empty or unterminated input must give nil")
	}
}

func TestParseFlagsAnywhere(t *testing.T) {
	for _, args := range [][]string{
		{"--profile", "p", "sess"},
		{"sess", "--profile", "p"},
	} {
		fs := newTestFlags()
		prof := fs.String("profile", "", "")
		pos, err := parse(fs, args)
		if err != nil || *prof != "p" || len(pos) != 1 || pos[0] != "sess" {
			t.Errorf("%v: pos=%v profile=%q err=%v", args, pos, *prof, err)
		}
	}
}

func newTestFlags() *flag.FlagSet { return flag.NewFlagSet("t", flag.ContinueOnError) }

func TestSSHArgv(t *testing.T) {
	got := strings.Join(sshArgv("/s/ssh_config", "bai-x", nil), " ")
	if want := "ssh -F /s/ssh_config -t bai-x /opt/kernel/tmux attach"; got != want {
		t.Fatalf("interactive: got %q, want %q", got, want)
	}
	got = strings.Join(sshArgv("/s/ssh_config", "bai-x", []string{"uname", "-a"}), " ")
	if want := "ssh -F /s/ssh_config bai-x uname -a"; got != want {
		t.Fatalf("with command: got %q, want %q", got, want)
	}
}

func TestCoreSession(t *testing.T) {
	a := coreSession("2f1c3d4e-5a6b-4c7d-8e9f-0a1b2c3d4e5f")
	if a != "bai-2f1c3d4e5a6b" {
		t.Fatalf("got %q", a)
	}
	if coreSession("2f1c3d4e-0000-4c7d-8e9f-0a1b2c3d4e5f") == a {
		t.Fatal("different sessions share a core session")
	}
}

func TestAttachedRows(t *testing.T) {
	rows := attachedRows([]*state.Attached{
		{Machine: "bai-a", SessionID: "1"}, {Machine: "bai-b", SessionID: "2"}, {Machine: "bai-c", SessionID: "3"},
	}, map[string]hcMachine{
		"bai-a": {Name: "bai-a", State: "connected"},
		"bai-b": {Name: "bai-b", State: "unreachable", Target: "ssh -F cfg bai-b", Why: "cannot reach ssh -F cfg bai-b: session gone"},
		"other": {Name: "other", State: "unreachable"},
	})
	if len(rows) != 3 {
		t.Fatalf("rows: %+v", rows)
	}
	for i, want := range [][2]string{{"connected", ""}, {"unreachable", "session gone"}, {"removed", ""}} {
		if rows[i].State != want[0] || rows[i].Why != want[1] {
			t.Errorf("row %d = %+v, want %v", i, rows[i], want)
		}
	}
}
