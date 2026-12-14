// Command spike checks the tcpproxy ssh path to a Backend.AI session before bai-herdr is written.
//
//	spike tunnel <session-id>   ProxyCommand: stdio <-> WS /stream/session/<id>/tcpproxy?app=sshd
//	spike key <session-id> <out> download /home/work/id_container
//
// Reads BACKEND_ENDPOINT, BACKEND_ACCESS_KEY, BACKEND_SECRET_KEY.
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"
)

const apiVersion = "v9.20250722"

func hmacSHA256(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return m.Sum(nil)
}

func isoformat(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05") + "+00:00"
	}
	return t.Format("2006-01-02T15:04:05.000000") + "+00:00"
}

// sign sets Date, X-BackendAI-Version and Authorization like ai.backend.common.auth.utils.
func sign(h http.Header, method string, u *url.URL, contentType, ak, sk string) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	date := isoformat(now)
	empty := sha256.Sum256(nil)
	signStr := strings.Join([]string{
		strings.ToUpper(method), u.RequestURI(), date, "host:" + u.Host,
		"content-type:" + contentType, "x-backendai-version:" + apiVersion,
		hex.EncodeToString(empty[:]),
	}, "\n")
	key := hmacSHA256([]byte(sk), []byte(now.Format("20060102")))
	key = hmacSHA256(key, []byte(u.Host))
	sig := hex.EncodeToString(hmacSHA256(key, []byte(signStr)))
	h.Set("Date", date)
	h.Set("X-BackendAI-Version", apiVersion)
	h.Set("Authorization", fmt.Sprintf("BackendAI signMethod=HMAC-SHA256, credential=%s:%s", ak, sig))
}

func env() (*url.URL, string, string) {
	u, err := url.Parse(os.Getenv("BACKEND_ENDPOINT"))
	if err != nil || u.Host == "" {
		die("BACKEND_ENDPOINT is not a URL")
	}
	return u, os.Getenv("BACKEND_ACCESS_KEY"), os.Getenv("BACKEND_SECRET_KEY")
}

func die(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "spike: "+f+"\n", a...)
	os.Exit(1)
}

func tunnel(sess string) {
	base, ak, sk := env()
	u := *base
	u.Path = "/stream/session/" + url.PathEscape(sess) + "/tcpproxy"
	u.RawQuery = "app=sshd"
	h := http.Header{}
	sign(h, "GET", &u, "application/octet-stream", ak, sk)
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, resp, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		if resp != nil {
			b, _ := io.ReadAll(resp.Body)
			die("dial: %v: %s", err, b)
		}
		die("dial: %v", err)
	}
	c.SetReadLimit(-1)
	nc := websocket.NetConn(ctx, c, websocket.MessageBinary)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for range t.C {
			pctx, pc := context.WithTimeout(ctx, 10*time.Second)
			_ = c.Ping(pctx)
			pc()
		}
	}()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(nc, os.Stdin); done <- struct{}{} }()
	go func() { _, _ = io.Copy(os.Stdout, nc); done <- struct{}{} }()
	<-done
	_ = nc.Close()
}

func key(sess, out string) {
	base, ak, sk := env()
	u := *base
	u.Path = "/session/" + url.PathEscape(sess) + "/download_single"
	u.RawQuery = url.Values{"file": {"/home/work/id_container"}}.Encode()
	req, _ := http.NewRequest("POST", u.String(), nil)
	sign(req.Header, "POST", &u, "application/octet-stream", ak, sk)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		die("download: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		die("download: %s: %s", resp.Status, b)
	}
	i := bytes.Index(b, []byte("-----BEGIN"))
	if i < 0 {
		die("no private key in %d bytes", len(b))
	}
	b = b[i:]
	if j := bytes.Index(b, []byte("-----END")); j >= 0 {
		if k := bytes.Index(b[j+8:], []byte("-----")); k >= 0 {
			b = append(b[:j+8+k+5:j+8+k+5], '\n')
		}
	}
	if err := os.WriteFile(out, b, 0o600); err != nil {
		die("write: %v", err)
	}
}

func main() {
	if len(os.Args) < 3 {
		die("usage: spike tunnel <session> | spike key <session> <out>")
	}
	switch os.Args[1] {
	case "tunnel":
		tunnel(os.Args[2])
	case "key":
		if len(os.Args) < 4 {
			die("usage: spike key <session> <out>")
		}
		key(os.Args[2], os.Args[3])
	default:
		die("unknown command %q", os.Args[1])
	}
}
