package shadow

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/IOITI/wata/internal/config"
	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
	"github.com/IOITI/wata/internal/program"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/vault"
)

// Role is a service that can be run beside its live one.
type Role struct {
	Name string // its WATA_APP_ROLE, whose key opens what is sealed for it
	Log  string // the application's name in its log
	// Tables are the live tables it has a copy of its own of: what it writes there is read from there. All others are read
	// live, and a write to one is refused by the database.
	Tables []string
	live   bool // it compares as it runs, its verdicts kept: the report reads those
}

// The roles.
var (
	Trader = Role{Name: "trader", Log: "wata-trader-async", Tables: []string{
		"signal_journal", "signal_alert_time", "order_request", "order_execution", "turbo_data_order", "service_heartbeat",
	}}
	Recorder = Role{Name: "price_recorder", Log: "wata-price-recorder", Tables: []string{
		"price_instrument", "price_bar_10s", "price_recorder_coverage", "price_volume",
	}}
	Scheduler = Role{Name: "scheduler", Log: "wata-scheduler", live: true}
	Control   = Role{Name: "service_control", Log: "wata-service-control", live: true}
	Web       = Role{Name: "web_server", Log: "wata-api", live: true}
	Watchlist = Role{Name: "watchlist_manager", Log: "wata-watchlist-manager", live: true}
	Engine    = Role{Name: "ta_engine", Log: "wata-ta-engine", Tables: []string{
		"ta_signal", "ta_engine_state", "ta_rule_state", "ta_engine_tick", "ta_rule_run", "service_heartbeat",
	}}
	Monitor = Role{Name: "position_monitor", Log: "wata-position-monitor", Tables: []string{
		"order_request", "order_execution", "turbo_data_order", "position_live_value", "position_worst", "service_heartbeat",
	}}
)

// Schema is where a role's own tables are.
func (r Role) Schema() string { return postgres.ShadowSchema + "_" + r.Name }

// The variables a shadow is told by. It never uses the address of the database in config.json, which may write all.
const (
	DSNVariable      = "WATA_SHADOW_DSN"      // the database, as the user wata_shadow
	folderVariable   = "WATA_SHADOW_DIR"      // the folder it writes in, its own
	requestsVariable = "WATA_SHADOW_REQUESTS" // its share of the requests to Saxo, a minute
)

// Beside is what a role beside its live service is made of.
type Beside struct {
	Role   Role
	Config *config.Config // the live one, its folders and its database put aside
	// LiveLogs is where the live services write their logs, which is only read.
	LiveLogs string
	Log      *logging.Log
	// Own writes in the role's schema and in shadow, reads the live tables; Live reads the live tables alone.
	Own, Live *postgres.DB
	Keys      vault.Keys
	Budget    *Budget
	Version   string

	started time.Time
	writing program.Background
}

// Open makes ready what a role needs, or says why it will not run: the database's user could change something live, a
// folder of the live services can be written, the shadow's own is among them.
//
// readOnly are folders of the live services the role reads beside those the configuration names.
func Open(ctx context.Context, role Role, variable func(string) string, readOnly ...string) (*Beside, error) {
	dsn, folder := variable(DSNVariable), variable(folderVariable)
	if dsn == "" || folder == "" {
		return nil, fmt.Errorf("%s and %s must be set: a shadow uses no database nor folder of the live services", DSNVariable, folderVariable)
	}
	requests := RequestsAMinute
	if said := variable(requestsVariable); said != "" {
		n, err := strconv.Atoi(said)
		if err != nil {
			return nil, fmt.Errorf("%s is no number of requests: %q", requestsVariable, said)
		}
		requests = n
	}
	budget, err := NewBudget(requests)
	if err != nil {
		return nil, err
	}
	c, liveLogs, err := configFor(variable("WATA_CONFIG_PATH"), folder, dsn, readOnly)
	if err != nil {
		return nil, err
	}
	log, err := logging.Open(c, role.Log)
	if err != nil {
		return nil, err
	}
	b := &Beside{
		Role: role, Config: c, LiveLogs: liveLogs, Log: log, Budget: budget, Version: program.Version(), started: time.Now().UTC(),
		Keys: vault.Keys{Folder: cmp.Or(variable("WATA_KEYS_DIR"), vault.KeysFolder)},
	}
	if err := b.open(ctx, dsn); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}

func (b *Beside) open(ctx context.Context, dsn string) error {
	var err error
	b.Own, err = postgres.Open(dsn, postgres.Options{
		Min: 1, Max: 4,
		Settings: map[string]string{"search_path": b.Role.Schema() + "," + postgres.ShadowSchema + ",public", "application_name": "wata-shadow " + b.Role.Name},
		Refused:  b.refused,
	}, b.Log.Logger)
	if err != nil {
		return err
	}
	problems, err := b.Own.ShadowPrivileges(ctx)
	if err != nil {
		return fmt.Errorf("what the database's user may do could not be read: %w", err)
	}
	if len(problems) > 0 {
		return fmt.Errorf("wata-shadow will not run, since it could change what is live: %s", strings.Join(problems, "; "))
	}
	if err := b.Own.ShadowTables(ctx); err != nil {
		return fmt.Errorf("the schema %s cannot be written (wata-shadow setup --print-sql): %w", postgres.ShadowSchema, err)
	}
	if len(b.Role.Tables) > 0 {
		if err := b.Own.LikeLive(ctx, b.Role.Tables); err != nil {
			return fmt.Errorf("the schema %s cannot be written (wata-shadow setup --print-sql): %w", b.Role.Schema(), err)
		}
	}
	b.Live, err = postgres.Open(dsn, postgres.Options{
		Max:      3,
		Settings: map[string]string{"search_path": "public", "default_transaction_read_only": "on", "application_name": "wata-shadow " + b.Role.Name},
	}, b.Log.Logger)
	return err
}

// configFor is the live configuration with what a shadow may not use put aside: its logs and what it writes beside them go
// in its own folder, and the database is its own user's.
func configFor(path, folder, dsn string, readOnly []string) (c *config.Config, liveLogs string, err error) {
	if path == "" {
		return nil, "", errors.New("WATA_CONFIG_PATH not set")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	live, err := config.Parse(content) // refused as the services refuse it
	if err != nil {
		return nil, "", err
	}
	if err := ownFolder(folder, path, live, readOnly); err != nil {
		return nil, "", err
	}
	value, err := pyjson.Unmarshal(content)
	if err != nil {
		return nil, "", err
	}
	data := value.(*pyjson.Object)
	section := func(of *pyjson.Object, name string) *pyjson.Object {
		if inner, is := of.Get(name).(*pyjson.Object); is {
			return inner
		}
		inner := &pyjson.Object{}
		of.Set(name, inner)
		return inner
	}
	section(section(data, "logging"), "persistant").Set("log_path", filepath.Join(folder, "logs"))
	section(section(data, "authentication"), "persistant").Set("token_path", filepath.Join(folder, "no-token.json"))
	section(data, "postgresql").Set("dsn", dsn)
	c, err = config.New(data)
	return c, live.Text("logging.persistant.log_path", ""), err
}

// ownFolder refuses a folder that is one of the live services', and live folders that could be written: in its container
// they are mounted read-only.
func ownFolder(folder, path string, live *config.Config, readOnly []string) error {
	if !filepath.IsAbs(folder) {
		return fmt.Errorf("%s must be a whole path: %q", folderVariable, folder)
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	own, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return err
	}
	folders := append([]string{filepath.Dir(path), live.Text("logging.persistant.log_path", "")}, readOnly...)
	for _, file := range []string{"authentication.persistant.token_path", "webserver.persistant.token_path"} {
		if at := live.Text(file, ""); at != "" {
			folders = append(folders, filepath.Dir(at))
		}
	}
	for _, one := range folders {
		at, err := filepath.EvalSymlinks(one)
		if one == "" || err != nil {
			continue // not there: nothing can be written in it
		}
		if within(own, at) || within(at, own) {
			return fmt.Errorf("the shadow's folder %s and the live folder %s are one in the other", own, at)
		}
		const write = 2
		if syscall.Access(at, write) == nil {
			return fmt.Errorf("the live folder %s can be written: wata-shadow runs only where it is mounted read-only", at)
		}
	}
	return nil
}

func within(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// noteWithin is how long a line about the shadow itself has to be written.
const noteWithin = 5 * time.Second

func (b *Beside) write(what string, row func(ctx context.Context) error) {
	unkept := "wata-shadow could not keep " + what
	b.writing.Go(b.Log.Logger, unkept, func() {
		ctx, stop := context.WithTimeout(context.Background(), noteWithin)
		defer stop()
		if err := row(ctx); err != nil {
			b.Log.Warn(unkept + ": " + b.Log.Secrets.Redact(err.Error()))
		}
	})
}

// Note keeps what was not done, without waiting for the database.
func (b *Beside) Note(kind, detail string) {
	b.write("a note", func(ctx context.Context) error {
		return b.Own.ShadowSay(ctx, b.Role.Name, kind, b.Log.Secrets.Redact(detail))
	})
}

// Say keeps what the operator would have been told.
func (b *Beside) Say(_ context.Context, text string) error {
	b.Note("said", text)
	return nil
}

func (b *Beside) refused(statement string) {
	if strings.Contains(statement, "shadow.") {
		return // the note of it was refused: there is nothing to write it in
	}
	b.write("a refused write", func(ctx context.Context) error { return b.Own.ShadowRefused(ctx, b.Role.Name, statement) })
}

// usageEvery is how often what the run has used is written.
const usageEvery = time.Minute

// Keep writes what the run uses, every minute until ctx ends, then once more.
func (b *Beside) Keep(ctx context.Context) {
	tick := time.NewTicker(usageEvery)
	defer tick.Stop()
	for {
		b.noteUsage()
		select {
		case <-ctx.Done():
			b.noteUsage()
			return
		case <-tick.C:
		}
	}
}

func (b *Beside) noteUsage() {
	asked, waited, refused := b.Budget.Used()
	var used syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &used)
	rss := int64(used.Maxrss)
	if runtime.GOOS == "darwin" {
		rss /= 1024 // in bytes there, in kB on Linux
	}
	u := postgres.ShadowUsage{
		Role: b.Role.Name, StartedAt: b.started, SeenAt: time.Now().UTC(), Requests: asked, WaitedMS: waited.Milliseconds(),
		Refused: refused, RSS: rss,
		CPU: time.Duration(used.Utime.Nano() + used.Stime.Nano()).Seconds(),
	}
	b.write("what the run uses", func(ctx context.Context) error { return b.Own.NoteShadowUsage(ctx, u) })
}

// Close writes what is left to write and closes the database.
func (b *Beside) Close() {
	b.writing.Wait(noteWithin)
	if b.Live != nil {
		b.Live.Close()
	}
	if b.Own != nil {
		b.Own.Close()
	}
	if b.Log != nil {
		b.Log.Close()
	}
}

// Setup is what the operator runs once, as the database's owner, to make wata-shadow's user. Nothing here runs it.
func Setup(out io.Writer) {
	fmt.Fprintf(out, `-- wata-shadow's user: it reads what is live, and writes in schemas of its own alone. Run once, as the database's
-- owner, after choosing a password of its own:
--   docker exec -i postgres psql -v ON_ERROR_STOP=1 -v password="'…'" -U <owner> -d <database> < shadow.sql
CREATE ROLE %[1]s LOGIN PASSWORD :password NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 30;
ALTER ROLE %[1]s SET search_path = %[2]s, public;
ALTER ROLE %[1]s SET statement_timeout = '30s';
ALTER ROLE %[1]s SET lock_timeout = '2s';
ALTER ROLE %[1]s SET idle_in_transaction_session_timeout = '30s';
GRANT USAGE ON SCHEMA public TO %[1]s;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO %[1]s;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO %[1]s;
`, postgres.ShadowUser, postgres.ShadowSchema)
	schemas := []string{postgres.ShadowSchema}
	for _, role := range Roles {
		schemas = append(schemas, role.Schema())
	}
	for _, schema := range schemas {
		fmt.Fprintf(out, "CREATE SCHEMA IF NOT EXISTS %s AUTHORIZATION %s;\n", schema, postgres.ShadowUser)
	}
	fmt.Fprintf(out, `-- To undo it all, once the shadows are stopped:
--   DROP SCHEMA %[1]s CASCADE; DROP OWNED BY %[2]s; DROP ROLE %[2]s;
`, strings.Join(schemas, ", "), postgres.ShadowUser)
}

// Compared keeps a verdict of a role that compares as it runs.
func (b *Beside) Compared(ctx context.Context, what string, same bool, live, shadow, not string) {
	v := postgres.Verdict{Role: b.Role.Name, At: time.Now(), What: what, Same: same, Not: not,
		Live: b.Log.Secrets.Redact(live), Shadow: b.Log.Secrets.Redact(shadow)}
	within, stop := context.WithTimeout(context.WithoutCancel(ctx), noteWithin)
	defer stop()
	if err := b.Own.ShadowCompared(within, v); err != nil {
		b.Log.Warn("wata-shadow could not keep a comparison: " + b.Log.Secrets.Redact(err.Error()))
	}
}
