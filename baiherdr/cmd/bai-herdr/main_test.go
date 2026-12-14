package main

import (
	"flag"
	"strings"
	"testing"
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
