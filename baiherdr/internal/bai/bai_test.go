package bai

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Expected values come from ai.backend.common.auth.utils.generate_signature with the same inputs.
func TestSignMatchesPython(t *testing.T) {
	c, err := New("http://10.0.0.1:8081", "AKIATEST", "secret-test")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("http://10.0.0.1:8081/stream/session/abc/tcpproxy?app=sshd")
	for _, tc := range []struct {
		at   time.Time
		date string
		sig  string
	}{
		{time.Date(2026, 12, 14, 1, 2, 3, 456789000, time.UTC), "2026-12-14T01:02:03.456789+00:00",
			"ce27b5298f5ec9c2cab771ae30023ab2567a299bd5714660586442d54b748437"},
		{time.Date(2026, 12, 14, 1, 2, 3, 0, time.UTC), "2026-12-14T01:02:03+00:00",
			"fca8cfb2f001e44c150dc33ebad1fdbd631d362c50f62bfe519c0b01679dc2da"},
	} {
		h := http.Header{}
		c.signAt(h, "GET", u, tc.at)
		if h.Get("Date") != tc.date {
			t.Errorf("Date = %q, want %q", h.Get("Date"), tc.date)
		}
		want := "BackendAI signMethod=HMAC-SHA256, credential=AKIATEST:" + tc.sig
		if h.Get("Authorization") != want {
			t.Errorf("Authorization = %q, want %q", h.Get("Authorization"), want)
		}
	}
}

func TestParsePorts(t *testing.T) {
	asString := json.RawMessage(`"[{\"name\": \"sshd\", \"protocol\": \"tcp\", \"container_ports\": [2200]}]"`)
	asList := json.RawMessage(`[{"name": "ttyd", "protocol": "http", "container_ports": [7681]}]`)
	if p := parsePorts(asString); len(p) != 1 || p[0].Name != "sshd" || p[0].ContainerPorts[0] != 2200 {
		t.Errorf("string form: %+v", p)
	}
	if p := parsePorts(asList); len(p) != 1 || p[0].Name != "ttyd" {
		t.Errorf("list form: %+v", p)
	}
	if p := parsePorts(json.RawMessage(`null`)); p != nil {
		t.Errorf("null: %+v", p)
	}
	s := Session{ServicePorts: parsePorts(asList)}
	if s.HasSSHD() {
		t.Error("ttyd only must not count as sshd")
	}
}

func TestFind(t *testing.T) {
	ss := []Session{
		{ID: "0d943567-0252-4fb7-8644-91f5e105874c", Name: "a"},
		{ID: "0d943567-9999-4fb7-8644-91f5e105874c", Name: "b"},
		{ID: "85f4391f-030c-4a94-96f3-c4e4b49a6ff3", Name: "c"},
	}
	if s, err := Find(ss, "b"); err != nil || s.Name != "b" {
		t.Errorf("by name: %v %v", s, err)
	}
	if s, err := Find(ss, "85f4391f"); err != nil || s.Name != "c" {
		t.Errorf("by prefix: %v %v", s, err)
	}
	if _, err := Find(ss, "0d943567"); err == nil || !strings.Contains(err.Error(), "matches 2") {
		t.Errorf("ambiguous prefix: %v", err)
	}
	if _, err := Find(ss, "0d94"); err == nil {
		t.Error("short prefix must not match")
	}
}

func TestEnded(t *testing.T) {
	for s, want := range map[string]bool{"": true, "TERMINATED": true, "TERMINATING": true, "ERROR": true, "CANCELLED": true,
		"RUNNING": false, "RESTARTING": false, "RUNNING_DEGRADED": false, "PREEMPTED": false, "PENDING": false} {
		if Ended(s) != want {
			t.Errorf("Ended(%q) != %v", s, want)
		}
	}
}
