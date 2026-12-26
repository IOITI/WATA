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
var firsts = []string{"ACME_EMAIL", "ADMIN_ALLOWED_IPS", "ADMIN_ENTRYPOINT", "ADMIN_PORT"}

// env is what the leader gives of its own, each value as it is written there, its quotes included.
type env struct {
	Shared map[string]string `json:"shared"`
	First  map[string]string `json:"first"`
	Admin  bool              `json:"admin"` // the console has a domain
}

var setting = regexp.MustCompile(`^\s*([A-Z][A-Z0-9_]*)=(.*)$`)

func linesOfEnv(base string) ([]string, error) {
	text, err := os.ReadFile(filepath.Join(base, ".env"))
	if errors.Is(err, fs.ErrNotExist) || len(text) == 0 {
		return nil, nil
	}
	return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n"), err
}

func envOf(base string) (e env, err error) {
	lines, err := linesOfEnv(base)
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
	return e, err
}

// takes writes in this server's .env what the leader gave, and says whether anything changed. address is this server's own: its
// domain, until the operator gives it another.
func (e env) takes(base, address string) (bool, error) {
	lines, err := linesOfEnv(base)
	if err != nil {
		return false, err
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
