// Command bai-herdr opens Backend.AI compute sessions as Herdr machines over the manager's
// tcpproxy stream to each session's sshd.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/term"

	"baiherdr/internal/bai"
	"baiherdr/internal/profile"
	"baiherdr/internal/state"
)

var version = "0.1.0-dev"

const usage = `bai-herdr: open Backend.AI sessions as Herdr machines.

Profiles:
  bai-herdr profile add <name> --endpoint URL --access-key KEY [--allow-http]
                                (secret key: prompted, piped on stdin, or --from-env)
  bai-herdr profile ls | use <name> | rm <name>

Sessions:
  bai-herdr ls [--profile P] [--json]       running sessions (every profile unless --profile)
  bai-herdr attach [--profile P] [--identity KEY] [--json] <session>
                                            register the session as a Herdr machine
  bai-herdr attached [--json]               attached machines and whether each one answers (no manager call)
  bai-herdr detach [--json] <machine|session>
                                            remove the machine and its spaces from Herdr, even when it
                                            does not answer (nothing is asked of the session)
  bai-herdr gc [--json]                     detach sessions that are no longer running
  bai-herdr ssh <session|machine> [-- cmd]  ssh through the same config (no cmd: /opt/kernel/tmux attach)

Internal:
  bai-herdr tunnel --profile P <session-id> ssh ProxyCommand (stdio <-> tcpproxy?app=sshd)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "profile":
		err = cmdProfile(args)
	case "ls", "list":
		err = cmdLs(args)
	case "attach":
		err = cmdAttach(args)
	case "attached":
		err = cmdAttached(args)
	case "detach":
		err = cmdDetach(args)
	case "gc":
		err = cmdGC(args)
	case "ssh":
		err = cmdSSH(args)
	case "tunnel":
		err = cmdTunnel(args)
	case "version", "--version":
		fmt.Println("bai-herdr", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		err = fmt.Errorf("unknown command %q (see bai-herdr help)", cmd)
	}
	if err != nil {
		var je jsonErr
		if errors.As(err, &je) {
			_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"error": je.err.Error()})
		}
		fmt.Fprintln(os.Stderr, "bai-herdr:", err)
		os.Exit(1)
	}
}

// jsonErr marks an error that is also printed as {"error": ...} on stdout for --json callers.
type jsonErr struct{ err error }

func (e jsonErr) Error() string { return e.err.Error() }
func (e jsonErr) Unwrap() error { return e.err }

func wrapJSON(asJSON bool, err error) error {
	if err != nil && asJSON {
		return jsonErr{err}
	}
	return err
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// parse lets flags come before or after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		if args[0] == "--" {
			return append(pos, args[1:]...), nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func client(p *profile.Profile) (*bai.Client, error) {
	if err := profile.CheckEndpoint(p.Endpoint, p.AllowHTTP); err != nil {
		return nil, err
	}
	sk, err := profile.Secret(p.Name)
	if err != nil {
		return nil, err
	}
	return bai.New(p.Endpoint, p.AccessKey, sk)
}

func ctxTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithTimeout(ctx, d)
	return ctx, func() { cancel(); stop() }
}

// ---- profile ----

func cmdProfile(args []string) error {
	if len(args) == 0 {
		args = []string{"ls"}
	}
	st, err := profile.Load()
	if err != nil {
		return err
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("profile add", flag.ContinueOnError)
		endpoint := fs.String("endpoint", "", "manager endpoint URL")
		ak := fs.String("access-key", "", "access key")
		fromEnv := fs.Bool("from-env", false, "take endpoint and keys from BACKEND_ENDPOINT, BACKEND_ACCESS_KEY, BACKEND_SECRET_KEY")
		allowHTTP := fs.Bool("allow-http", false, "allow a plain-http endpoint on a trusted network")
		pos, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 1 || !profile.ValidName(pos[0]) {
			return errors.New("usage: bai-herdr profile add <name> --endpoint URL --access-key KEY (name: letters, digits, _ . -)")
		}
		var sk string
		if *fromEnv {
			if *endpoint == "" {
				*endpoint = os.Getenv("BACKEND_ENDPOINT")
			}
			if *ak == "" {
				*ak = os.Getenv("BACKEND_ACCESS_KEY")
			}
			sk = os.Getenv("BACKEND_SECRET_KEY")
		}
		if *endpoint == "" || *ak == "" {
			return errors.New("--endpoint and --access-key are required")
		}
		*endpoint = strings.TrimRight(*endpoint, "/")
		if err := profile.CheckEndpoint(*endpoint, *allowHTTP); err != nil {
			return err
		}
		if sk == "" {
			if sk, err = readSecret(); err != nil {
				return err
			}
		}
		c, err := bai.New(*endpoint, *ak, sk)
		if err != nil {
			return err
		}
		ctx, cancel := ctxTimeout(30 * time.Second)
		defer cancel()
		sessions, err := c.Sessions(ctx, "RUNNING")
		if err != nil {
			return fmt.Errorf("checking the keypair against %s: %w", *endpoint, err)
		}
		if err := profile.SetSecret(pos[0], sk); err != nil {
			return err
		}
		st.Profiles[pos[0]] = &profile.Profile{Name: pos[0], Endpoint: *endpoint, AccessKey: *ak, AllowHTTP: *allowHTTP}
		if st.Current == "" {
			st.Current = pos[0]
		}
		if err := st.Save(); err != nil {
			return err
		}
		fmt.Printf("profile %s saved (%d running sessions)\n", pos[0], len(sessions))
		return nil
	case "ls", "list":
		for _, n := range st.Names() {
			p := st.Profiles[n]
			mark := " "
			if n == st.Current {
				mark = "*"
			}
			fmt.Printf("%s %-16s %s  %s\n", mark, n, p.Endpoint, p.AccessKey)
		}
		return nil
	case "use":
		if len(args) != 2 {
			return errors.New("usage: bai-herdr profile use <name>")
		}
		if _, ok := st.Profiles[args[1]]; !ok {
			return fmt.Errorf("no profile %q", args[1])
		}
		st.Current = args[1]
		return st.Save()
	case "rm", "remove":
		if len(args) != 2 {
			return errors.New("usage: bai-herdr profile rm <name>")
		}
		if _, ok := st.Profiles[args[1]]; !ok {
			return fmt.Errorf("no profile %q", args[1])
		}
		s, err := state.Open()
		if err != nil {
			return err
		}
		for _, a := range s.Machines {
			if a.Profile == args[1] {
				s.Close()
				return fmt.Errorf("machine %s still uses profile %s: detach it first", a.Machine, args[1])
			}
		}
		s.Close()
		delete(st.Profiles, args[1])
		if st.Current == args[1] {
			st.Current = ""
		}
		profile.DeleteSecret(args[1])
		return st.Save()
	default:
		return fmt.Errorf("unknown profile command %q", args[0])
	}
}

func readSecret() (string, error) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, "Secret key: ")
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no secret key on stdin")
	}
	return strings.TrimSpace(line), nil
}

// ---- ls ----

type sessionRow struct {
	Profile      string `json:"profile"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Image        string `json:"image"`
	Architecture string `json:"architecture"`
	Type         string `json:"type"`
	ClusterSize  int    `json:"cluster_size"`
	CreatedAt    string `json:"created_at"`
	Connectable  bool   `json:"connectable"`
	Reason       string `json:"reason,omitempty"`
	Machine      string `json:"machine,omitempty"`
}

type profileRows struct {
	Name     string       `json:"name"`
	Endpoint string       `json:"endpoint"`
	Current  bool         `json:"current"`
	Error    string       `json:"error,omitempty"`
	Sessions []sessionRow `json:"sessions"`
}

func cmdLs(args []string) error {
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	prof := fs.String("profile", "", "only this profile")
	asJSON := fs.Bool("json", false, "JSON output")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	err := func() error {
		st, err := profile.Load()
		if err != nil {
			return err
		}
		names := st.Names()
		if *prof != "" {
			names = []string{*prof}
		}
		s, err := state.Open()
		if err != nil {
			return err
		}
		attached := s.Sorted()
		s.Close()
		var out []profileRows
		for _, n := range names {
			p, err := st.Get(n)
			if err != nil {
				return err
			}
			pr := profileRows{Name: n, Endpoint: p.Endpoint, Current: n == st.Current, Sessions: []sessionRow{}}
			c, err := client(p)
			if err == nil {
				ctx, cancel := ctxTimeout(30 * time.Second)
				var sessions []bai.Session
				sessions, err = c.Sessions(ctx, "RUNNING")
				cancel()
				for _, x := range sessions {
					r := sessionRow{Profile: n, ID: x.ID, Name: x.Name, Image: x.Image, Architecture: x.Architecture,
						Type: strings.ToLower(x.Type), ClusterSize: x.ClusterSize, CreatedAt: x.CreatedAt, Connectable: x.HasSSHD()}
					if !r.Connectable {
						r.Reason = "the session has no sshd service port"
					}
					for _, a := range attached {
						if a.Profile == n && a.SessionID == x.ID {
							r.Machine = a.Machine
						}
					}
					pr.Sessions = append(pr.Sessions, r)
				}
			}
			if err != nil {
				pr.Error = err.Error()
			}
			out = append(out, pr)
		}
		if *asJSON {
			return printJSON(map[string]any{"profiles": out})
		}
		if len(out) == 0 {
			fmt.Println("no profiles: run `bai-herdr profile add <name> --endpoint URL --access-key KEY`")
		}
		for _, pr := range out {
			fmt.Printf("%s (%s)\n", pr.Name, pr.Endpoint)
			if pr.Error != "" {
				fmt.Printf("  error: %s\n", pr.Error)
			}
			for _, r := range pr.Sessions {
				m := r.Machine
				if m == "" && !r.Connectable {
					m = "(" + r.Reason + ")"
				}
				fmt.Printf("  %s  %-28s %-7s %-50s %s\n", r.ID[:8], r.Name, r.Architecture, r.Image, m)
			}
		}
		return nil
	}()
	return wrapJSON(*asJSON, err)
}

// ---- attach / detach / gc ----

func exePath() string {
	if e := os.Getenv("BAI_HERDR_EXE"); e != "" {
		return e
	}
	e, err := os.Executable()
	if err != nil {
		return "bai-herdr"
	}
	return e
}

func hcPath() string {
	if p, err := exec.LookPath("hc"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin", "hc")
}

type hcMachine struct {
	Name      string `json:"name"`
	Target    string `json:"target"`
	State     string `json:"state"`
	Temporary bool   `json:"temporary"`
	Why       string `json:"why"`
}

func hcMachines() (map[string]hcMachine, error) {
	out, err := exec.Command(hcPath(), "machine", "ls", "--json").Output()
	if err != nil {
		return nil, fmt.Errorf("hc machine ls: %w", err)
	}
	var r struct {
		Machines []hcMachine `json:"machines"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("hc machine ls: %w", err)
	}
	m := map[string]hcMachine{}
	for _, x := range r.Machines {
		m[x.Name] = x
	}
	return m, nil
}

// hcRun runs hc and turns its {"error":{"message"}} answer into an error.
func hcRun(args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(hcPath(), args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	for _, b := range [][]byte{stdout.Bytes(), stderr.Bytes()} {
		var r struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(bytes.TrimSpace(b), &r) == nil && r.Error.Message != "" {
			return nil, fmt.Errorf("hc %s: %s", args[0]+" "+args[1], r.Error.Message)
		}
	}
	msg := strings.TrimSpace(stderr.String() + " " + stdout.String())
	return nil, fmt.Errorf("hc %s: %v %s", args[0]+" "+args[1], err, msg)
}

// extractKey keeps the PEM/OpenSSH private key block of a downloaded file.
func extractKey(b []byte) []byte {
	i := bytes.Index(b, []byte("-----BEGIN "))
	if i < 0 {
		return nil
	}
	b = b[i:]
	j := bytes.Index(b, []byte("-----END "))
	if j < 0 {
		return nil
	}
	k := bytes.Index(b[j+9:], []byte("-----"))
	if k < 0 {
		return nil
	}
	out := append([]byte{}, b[:j+9+k+5]...)
	return append(out, '\n')
}

type attachResult struct {
	Machine   string `json:"machine"`
	SessionID string `json:"session_id"`
	Session   string `json:"session"`
	Profile   string `json:"profile"`
	New       bool   `json:"new"`
}

func cmdAttach(args []string) error {
	fs := flag.NewFlagSet("attach", flag.ContinueOnError)
	prof := fs.String("profile", "", "profile")
	identity := fs.String("identity", "", "private key to use instead of the session's generated one")
	asJSON := fs.Bool("json", false, "JSON output")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	res, err := func() (*attachResult, error) {
		if len(pos) != 1 {
			return nil, errors.New("usage: bai-herdr attach [--profile P] <session>")
		}
		st, err := profile.Load()
		if err != nil {
			return nil, err
		}
		p, err := st.Get(*prof)
		if err != nil {
			return nil, err
		}
		c, err := client(p)
		if err != nil {
			return nil, err
		}
		ctx, cancel := ctxTimeout(60 * time.Second)
		defer cancel()
		sessions, err := c.Sessions(ctx, "RUNNING")
		if err != nil {
			return nil, err
		}
		sess, err := bai.Find(sessions, pos[0])
		if err != nil {
			return nil, err
		}
		if !sess.HasSSHD() {
			return nil, fmt.Errorf("session %s has no sshd service port, so it cannot be reached over ssh", sess.Name)
		}
		s, err := state.Open()
		if err != nil {
			return nil, err
		}
		defer s.Close()
		machines, err := hcMachines()
		if err != nil {
			return nil, err
		}
		if a := s.BySession(p.Name, sess.ID); a != nil {
			if _, ok := machines[a.Machine]; ok {
				return &attachResult{Machine: a.Machine, SessionID: sess.ID, Session: sess.Name, Profile: p.Name}, nil
			}
		}
		keyPath := *identity
		if keyPath == "" {
			b, err := c.DownloadFile(ctx, sess.ID, "/home/work/id_container")
			if err != nil {
				return nil, fmt.Errorf("downloading the session's ssh key: %w", err)
			}
			key := extractKey(b)
			if key == nil {
				return nil, errors.New("the session has no generated ssh key (/home/work/id_container is empty when your own public key is registered): pass --identity with your private key")
			}
			keyPath = s.KeyPath(sess.ID)
			if err := os.WriteFile(keyPath, key, 0o600); err != nil {
				return nil, err
			}
		} else if keyPath, err = filepath.Abs(keyPath); err != nil {
			return nil, err
		}
		name := s.MachineName(sess.Name, sess.ID, func(n string) bool { _, ok := machines[n]; return ok })
		s.Machines[name] = &state.Attached{Machine: name, Profile: p.Name, SessionID: sess.ID, SessionName: sess.Name,
			Identity: keyPath, AttachedAt: time.Now().UTC().Format(time.RFC3339)}
		if err := s.Save(exePath()); err != nil {
			return nil, err
		}
		// Not --temp: Herdr leaves temporary machines out of its window.
		if _, err := hcRun("machine", "add", "--via", s.ViaCommand(name), "--name", name,
			"--session", coreSession(sess.ID), "--install", "--json"); err != nil {
			forget(s, s.Machines[name])
			_ = s.Save(exePath())
			return nil, err
		}
		return &attachResult{Machine: name, SessionID: sess.ID, Session: sess.Name, Profile: p.Name, New: true}, nil
	}()
	if err != nil {
		return wrapJSON(*asJSON, err)
	}
	if *asJSON {
		return printJSON(res)
	}
	fmt.Println(res.Machine)
	return nil
}

// coreSession names the hc session a Backend.AI session's core runs as. hc keeps a core's
// identity, sockets and terminals in ~/.local/state/herdr-core/<session>/, and Backend.AI mounts
// ~/.local as a vfolder shared by every session of the user; under hc's default session, a second
// container would find the first one's core and hc refuses it as a copy. The name stays short
// because hc puts unix sockets in that directory (sun_path holds 108 bytes).
func coreSession(sessionID string) string {
	id := strings.ReplaceAll(sessionID, "-", "")
	if len(id) > 12 {
		id = id[:12]
	}
	return "bai-" + id
}

// forget drops a machine's entry, its downloaded key and its pinned host key.
func forget(s *state.State, a *state.Attached) {
	if a == nil {
		return
	}
	if a.Identity == s.KeyPath(a.SessionID) {
		_ = os.Remove(a.Identity)
	}
	_ = exec.Command("ssh-keygen", "-R", "bai-"+a.SessionID, "-f", s.KnownHosts()).Run()
	_ = os.Remove(s.KnownHosts() + ".old")
	delete(s.Machines, a.Machine)
}

func detach(s *state.State, a *state.Attached) error {
	machines, err := hcMachines()
	if err != nil {
		return err
	}
	if _, ok := machines[a.Machine]; ok {
		if _, err := hcRun("machine", "rm", a.Machine); err != nil {
			return err
		}
	}
	forget(s, a)
	return nil
}

func lookup(s *state.State, ref string) *state.Attached {
	if a, ok := s.Machines[ref]; ok {
		return a
	}
	for _, a := range s.Machines {
		if a.SessionID == ref || a.SessionName == ref || (len(ref) >= 8 && strings.HasPrefix(a.SessionID, ref)) {
			return a
		}
	}
	return nil
}

type attachedRow struct {
	Machine   string `json:"machine"`
	Profile   string `json:"profile"`
	SessionID string `json:"session_id"`
	Session   string `json:"session"`
	State     string `json:"state"` // hc's machine state, or "removed" when hc no longer has it
	Why       string `json:"why,omitempty"`
}

func attachedRows(attached []*state.Attached, machines map[string]hcMachine) []attachedRow {
	rows := []attachedRow{}
	for _, a := range attached {
		r := attachedRow{Machine: a.Machine, Profile: a.Profile, SessionID: a.SessionID, Session: a.SessionName, State: "removed"}
		if m, ok := machines[a.Machine]; ok {
			// hc's reason starts with the whole ssh command; keep what follows it.
			r.State, r.Why = m.State, strings.TrimPrefix(m.Why, "cannot reach "+m.Target+": ")
		}
		rows = append(rows, r)
	}
	return rows
}

// cmdAttached asks only the local hc, so it answers at once when a session or manager is gone.
func cmdAttached(args []string) error {
	fs := flag.NewFlagSet("attached", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "JSON output")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	err := func() error {
		s, err := state.Open()
		if err != nil {
			return err
		}
		attached := s.Sorted()
		s.Close()
		machines, err := hcMachines()
		if err != nil {
			return err
		}
		rows := attachedRows(attached, machines)
		if *asJSON {
			return printJSON(map[string]any{"machines": rows})
		}
		for _, r := range rows {
			fmt.Printf("%-36s %-12s %s\n", r.Machine, r.State, r.Why)
		}
		return nil
	}()
	return wrapJSON(*asJSON, err)
}

func cmdDetach(args []string) error {
	fs := flag.NewFlagSet("detach", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "JSON output")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	err = func() error {
		if len(pos) != 1 {
			return errors.New("usage: bai-herdr detach <machine|session>")
		}
		s, err := state.Open()
		if err != nil {
			return err
		}
		defer s.Close()
		a := lookup(s, pos[0])
		if a == nil {
			return fmt.Errorf("%q is not attached", pos[0])
		}
		name := a.Machine
		if err := detach(s, a); err != nil {
			return err
		}
		if err := s.Save(exePath()); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(map[string]any{"detached": []string{name}})
		}
		fmt.Println("detached", name)
		return nil
	}()
	return wrapJSON(*asJSON, err)
}

func cmdGC(args []string) error {
	fs := flag.NewFlagSet("gc", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "JSON output")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	err := func() error {
		st, err := profile.Load()
		if err != nil {
			return err
		}
		s, err := state.Open()
		if err != nil {
			return err
		}
		attached := s.Sorted()
		// Not locked while asking: a manager that does not answer must not hold up a detach.
		s.Close()
		clients := map[string]*bai.Client{} // nil: the profile's manager cannot be asked
		var ended []*state.Attached
		var detached, skipped []string
		for _, a := range attached {
			c, seen := clients[a.Profile]
			if !seen {
				if p, err := st.Get(a.Profile); err == nil {
					c, _ = client(p)
				}
				clients[a.Profile] = c
			}
			status, err := "", errors.New("no usable profile")
			if c != nil {
				ctx, cancel := ctxTimeout(30 * time.Second)
				status, err = c.Status(ctx, a.SessionID)
				cancel()
			}
			if err != nil { // the manager could not be asked: keep the machine
				skipped = append(skipped, a.Machine)
				continue
			}
			if !bai.Ended(status) { // RUNNING, RESTARTING, PREEMPTED and the like may come back
				continue
			}
			ended = append(ended, a)
		}
		if s, err = state.Open(); err != nil {
			return err
		}
		defer s.Close()
		for _, old := range ended {
			a := s.Machines[old.Machine]
			if a == nil || a.SessionID != old.SessionID { // detached or reused meanwhile
				continue
			}
			if err := detach(s, a); err != nil {
				return err
			}
			detached = append(detached, a.Machine)
		}
		if err := s.Save(exePath()); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(map[string]any{"detached": nonNil(detached), "skipped": nonNil(skipped)})
		}
		for _, d := range detached {
			fmt.Println("detached", d)
		}
		for _, d := range skipped {
			fmt.Println("kept (manager unreachable)", d)
		}
		return nil
	}()
	return wrapJSON(*asJSON, err)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func cmdSSH(args []string) error {
	pos, extra := args, []string(nil)
	for i, a := range args {
		if a == "--" {
			pos, extra = args[:i], args[i+1:]
			break
		}
	}
	if len(pos) != 1 {
		return errors.New("usage: bai-herdr ssh <session|machine> [-- cmd...]")
	}
	s, err := state.Open()
	if err != nil {
		return err
	}
	a := lookup(s, pos[0])
	cfg := s.SSHConfig()
	s.Close()
	if a == nil {
		return fmt.Errorf("%q is not attached: run `bai-herdr attach %s` first", pos[0], pos[0])
	}
	sshPath, err := exec.LookPath("ssh")
	if err != nil {
		return err
	}
	return syscall.Exec(sshPath, sshArgv(cfg, a.Machine, extra), os.Environ())
}

// kernelTmuxAttach is what an interactive `bai-herdr ssh` runs: the kernel's bundled tmux,
// attached to the session's existing tmux server, so a new connection lands in the same terminal.
const kernelTmuxAttach = "/opt/kernel/tmux attach"

// sshArgv builds the ssh command line. With no remote command it forces a tty (-t) and attaches
// to the kernel's tmux; an explicit command runs as given. Only this interactive path changes:
// ssh_config stays free of RemoteCommand, because hc, scp and rsync run their own commands with it.
func sshArgv(cfg, machine string, extra []string) []string {
	if len(extra) == 0 {
		return []string{"ssh", "-F", cfg, "-t", machine, kernelTmuxAttach}
	}
	return append([]string{"ssh", "-F", cfg, machine}, extra...)
}

// ---- tunnel ----

func cmdTunnel(args []string) error {
	fs := flag.NewFlagSet("tunnel", flag.ContinueOnError)
	prof := fs.String("profile", "", "profile")
	app := fs.String("app", "sshd", "service port name")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: bai-herdr tunnel --profile P <session-id>")
	}
	st, err := profile.Load()
	if err != nil {
		return err
	}
	p, err := st.Get(*prof)
	if err != nil {
		return err
	}
	c, err := client(p)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	dctx, dcancel := context.WithTimeout(ctx, 30*time.Second)
	conn, err := c.DialTCPProxy(dctx, pos[0], *app)
	dcancel()
	if err != nil {
		var ae *bai.APIError
		if errors.As(err, &ae) && (ae.Status == 404 || ae.Status == 400) {
			return fmt.Errorf("session %s is not reachable (terminated, or not RUNNING): %w", pos[0], err)
		}
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	nc := websocket.NetConn(ctx, conn, websocket.MessageBinary)
	go func() {
		t := time.NewTicker(25 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				pctx, pc := context.WithTimeout(ctx, 20*time.Second)
				if err := conn.Ping(pctx); err != nil && ctx.Err() == nil {
					fmt.Fprintln(os.Stderr, "bai-herdr tunnel: ping:", err)
					cancel()
				}
				pc()
			}
		}
	}()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(nc, os.Stdin); done <- struct{}{} }()
	go func() { _, _ = io.Copy(os.Stdout, nc); done <- struct{}{} }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	_ = nc.Close()
	return nil
}
