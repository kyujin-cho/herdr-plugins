package bai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ServicePort is one entry of a session's service_ports.
type ServicePort struct {
	Name           string `json:"name"`
	Protocol       string `json:"protocol"`
	ContainerPorts []int  `json:"container_ports"`
}

// Session is a compute session as the legacy compute_session_list returns it.
type Session struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Image        string        `json:"image"`
	Architecture string        `json:"architecture"`
	Type         string        `json:"type"`
	Status       string        `json:"status"`
	ClusterSize  int           `json:"cluster_size"`
	CreatedAt    string        `json:"created_at"`
	AccessKey    string        `json:"access_key"`
	ServicePorts []ServicePort `json:"service_ports"`
}

// HasSSHD reports whether the session publishes the sshd service over tcp.
func (s Session) HasSSHD() bool {
	for _, p := range s.ServicePorts {
		if p.Name == "sshd" && p.Protocol == "tcp" {
			return true
		}
	}
	return false
}

const sessionListQuery = `query($limit: Int!, $offset: Int!, $status: String, $ak: String) {
  compute_session_list(limit: $limit, offset: $offset, status: $status, access_key: $ak) {
    total_count
    items { id name image architecture type status cluster_size created_at access_key service_ports }
  }
}`

// Sessions lists this access key's sessions in the given status ("" = every status).
func (c *Client) Sessions(ctx context.Context, status string) ([]Session, error) {
	const page = 100
	var out []Session
	for offset := 0; ; offset += page {
		var r struct {
			List struct {
				Total int `json:"total_count"`
				Items []struct {
					Session
					ServicePorts json.RawMessage `json:"service_ports"`
				} `json:"items"`
			} `json:"compute_session_list"`
		}
		vars := map[string]any{"limit": page, "offset": offset, "ak": c.AccessKey}
		if status != "" {
			vars["status"] = status
		}
		if err := c.GQL(ctx, sessionListQuery, vars, &r); err != nil {
			return nil, err
		}
		for _, it := range r.List.Items {
			s := it.Session
			s.ServicePorts = parsePorts(it.ServicePorts)
			// Admins can see other keys' sessions; the stream API only serves the owner.
			if s.AccessKey != "" && s.AccessKey != c.AccessKey {
				continue
			}
			out = append(out, s)
		}
		if len(r.List.Items) < page || offset+page >= r.List.Total {
			return out, nil
		}
	}
}

// Status returns a session's status; "" with no error when the manager has no such session.
func (c *Client) Status(ctx context.Context, id string) (string, error) {
	var r struct {
		S *struct {
			Status string `json:"status"`
		} `json:"compute_session"`
	}
	if err := c.GQL(ctx, `query($id: UUID!) { compute_session(id: $id) { status } }`, map[string]any{"id": id}, &r); err != nil {
		return "", err
	}
	if r.S == nil {
		return "", nil
	}
	return r.S.Status, nil
}

// Ended reports whether a status (from Status) means the session will not run again.
func Ended(status string) bool {
	switch status {
	case "", "TERMINATING", "TERMINATED", "ERROR", "CANCELLED":
		return true
	}
	return false
}

// service_ports comes as a JSON string on most manager versions and as a list on some.
func parsePorts(raw json.RawMessage) []ServicePort {
	var ports []ServicePort
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		_ = json.Unmarshal([]byte(s), &ports)
		return ports
	}
	_ = json.Unmarshal(raw, &ports)
	return ports
}

// Find resolves a RUNNING session by id, id prefix (8+ chars) or name.
func Find(sessions []Session, ref string) (Session, error) {
	var hits []Session
	for _, s := range sessions {
		if s.ID == ref || s.Name == ref {
			return s, nil
		}
		if len(ref) >= 8 && strings.HasPrefix(s.ID, ref) {
			hits = append(hits, s)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return Session{}, fmt.Errorf("no running session %q owned by this access key", ref)
	default:
		return Session{}, fmt.Errorf("%q matches %d sessions; use the full id", ref, len(hits))
	}
}
