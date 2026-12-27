package agent

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The part of .env that the servers have in common. The rest is each one's own: its domains, its ports.

// shared are the same everywhere: config.json, which is copied, holds two of them.
var shared = []string{"POSTGRES_PASSWORD", "RABBITMQ_PASSWORD", "COMPOSE_PROFILES", "WATA_HEARTBEAT_URL", "CAPITAL_API_KEY", "CAPITAL_IDENTIFIER", "CAPITAL_PASSWORD",
	"BACKUP_AGE_RECIPIENT", "BACKUP_S3_BUCKET", "BACKUP_S3_PREFIX", "BACKUP_S3_PROVIDER", "BACKUP_S3_ENDPOINT", "BACKUP_S3_REGION",
	"BACKUP_S3_ACCESS_KEY_ID", "BACKUP_S3_SECRET_ACCESS_KEY", "BACKUP_OFFSITE_KEEP", "BACKUP_OFFSITE_KEEP_WEEKS"}

// firsts are given to a server that says nothing of them, and never changed there afterwards.
var firsts = []string{"ACME_EMAIL", "ADMIN_ALLOWED_IPS", "ADMIN_ENTRYPOINT", "ADMIN_PORT", "SAXO_REDIRECT_URL"}

// env is what the leader gives of its own, each value as it is written there, its quotes included.
type env struct {
	Shared map[string]string `json:"shared"`
	First  map[string]string `json:"first"`
	Admin  bool              `json:"admin"` // the console has a domain
}

var setting = regexp.MustCompile(`^\s*([A-Z][A-Z0-9_]*)=(.*)$`)

func linesOfEnv(base string) ([]string, error) {
	text, err := os.ReadFile(filepath.Join(base, ".env"))
	if err != nil || len(text) == 0 {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n"), nil
}

// envOf reads what this server gives. One whose .env is not there, or holds nothing of it, gives nothing: the others would
// strike out theirs.
func envOf(base string) (e env, err error) {
	lines, err := linesOfEnv(base)
	if err != nil {
		return e, err
	}
	e = env{Shared: map[string]string{}, First: map[string]string{}}
	for _, line := range lines {
		if m := setting.FindStringSubmatch(line); m != nil {
			switch {
			case slices.Contains(shared, m[1]):
				e.Shared[m[1]] = m[2]
			case slices.Contains(firsts, m[1]):
				e.First[m[1]] = m[2]
			case m[1] == "ADMIN_DOMAIN":
				e.Admin = true
			}
		}
	}
	if len(e.Shared) == 0 {
		return e, errors.New("The .env of this server holds nothing of what the servers share.")
	}
	return e, nil
}

// takes writes in this server's .env what the leader gave, and says whether anything changed. address is this server's own: its
// domain, until the operator gives it another.
func (e env) takes(base, address string) (bool, error) {
	if len(e.Shared) == 0 {
		return false, errors.New("The server that leads gave nothing of its .env.")
	}
	lines, err := linesOfEnv(base)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err // unread, it would be written over
	}
	before := strings.Join(lines, "\n")
	has := map[string]bool{}
	var now []string
	for _, line := range lines {
		m := setting.FindStringSubmatch(line)
		if m == nil {
			now = append(now, line)
			continue
		}
		name := m[1]
		if slices.Contains(shared, name) {
			value, is := e.Shared[name]
			if !is || has[name] {
				continue
			}
			line = name + "=" + value
		}
		has[name] = true
		now = append(now, line)
	}
	add := func(name, value string) {
		if !has[name] && value != "" {
			now = append(now, name+"="+value)
		}
	}
	for _, name := range shared {
		add(name, e.Shared[name])
	}
	for _, name := range firsts {
		add(name, e.First[name])
	}
	host, _, _ := net.SplitHostPort(address)
	add("API_DOMAIN", host)
	if e.Admin {
		add("ADMIN_DOMAIN", host)
	}
	text := strings.Join(now, "\n")
	if text == before {
		return false, nil
	}
	at := filepath.Join(base, ".env")
	if err := os.WriteFile(at+".part", []byte(text+"\n"), 0o600); err != nil {
		return false, err
	}
	return true, os.Rename(at+".part", at)
}
