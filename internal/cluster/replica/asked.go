package replica

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What is asked of the database itself.

func (k *Keeper) opens(ctx context.Context) error {
	if k.db != nil && !k.db.IsClosed() {
		return nil
	}
	k.db = nil
	at, err := pgx.ParseConfig("sslmode=disable database=postgres application_name=watacluster")
	if err != nil {
		return err
	}
	at.Host, at.User, at.Password, at.Fallbacks = k.Socket, k.User, "", nil
	at.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	at.RuntimeParams["synchronous_commit"] = "local" // what the agent does itself waits for nobody
	db, err := pgx.ConnectConfig(ctx, at)
	if err != nil {
		return err
	}
	k.db = db
	return nil
}

func (k *Keeper) ask(ctx context.Context, sql string) (string, error) {
	return k.askWithin(ctx, answerWithin, sql)
}

// askWithin gives the one text that a command answers. After a failure the connection is opened anew.
func (k *Keeper) askWithin(ctx context.Context, within time.Duration, sql string) (said string, err error) {
	ctx, end := context.WithTimeout(ctx, within)
	defer end()
	if err := k.opens(ctx); err != nil {
		return "", err
	}
	if err := k.db.QueryRow(ctx, sql).Scan(&said); err != nil {
		k.closes()
		return "", err
	}
	return said, nil
}

// looks reads what there is.
func (k *Keeper) looks(ctx context.Context) {
	k.facts.Follower, k.facts.Behind = "", nil
	if k.stopped != nil {
		return // stopped on purpose
	}
	said, err := k.ask(ctx, "SELECT pg_is_in_recovery()::text || ' ' || extract(epoch FROM pg_postmaster_start_time())::text")
	if err != nil {
		if time.Since(k.answered) > silentFor {
			k.say("answer", errors.New("it does not answer."))
		}
		return
	}
	k.say("answer", nil)
	k.answered = time.Now()
	recovers, started, _ := strings.Cut(said, " ")
	if started != k.started {
		k.started, k.proven, k.facts.Waits = started, "", ""
	}
	k.facts.Primary = recovers == "false"
	if !k.facts.Primary {
		k.facts.Waits = ""
		return
	}
	said, err = k.ask(ctx, "SELECT coalesce(string_agg(application_name || '|' || pg_wal_lsn_diff(pg_current_wal_lsn(), write_lsn)::bigint || '|' || "+
		"coalesce(reply_time::text, ''), E'\\n' ORDER BY application_name), '') FROM pg_stat_replication WHERE state = 'streaming' AND write_lsn IS NOT NULL")
	if err != nil {
		return
	}
	k.hears(said, time.Now())
}

// hears notes which copies stream, and picks the one in step.
func (k *Keeper) hears(said string, now time.Time) {
	last := k.replies
	k.replies, k.facts.Behind = map[string]reply{}, map[string]int64{}
	var near []string
	for line := range strings.Lines(said) {
		parts := strings.SplitN(strings.TrimSpace(line), "|", 3)
		if len(parts) != 3 || strings.Contains(parts[0], " ") {
			continue // a first copy being made
		}
		var behind int64
		_, _ = fmt.Sscan(parts[1], &behind)
		name, one := parts[0], reply{parts[2], now}
		if before, is := last[name]; is && before.text == one.text {
			one.at = before.at // by this server's clock: the text is the other one's
		}
		k.replies[name], k.facts.Behind[name] = one, behind
		if now.Sub(one.at) < quietFor && behind < mostBehind {
			near = append(near, name)
		}
	}
	waits := waitsIn(k.Data)
	switch {
	case len(near) == 0:
	case slices.Contains(near, waits):
		k.facts.Follower = waits
	default:
		k.facts.Follower = near[0]
	}
}

func (k *Keeper) streaming() (names []string) {
	for name := range k.replies {
		names = append(names, name)
	}
	return names
}

// proves sees that each commit waits for a server by now. PostgreSQL says that it was told to well before it does: only once its
// checkpointer has seen to it. A commit that did wait finds, as it ends, its row at the other server; one that did not is
// answered before the row can have got there. Many in a row leave no room for chance.
func (k *Keeper) proves(ctx context.Context, by string) bool {
	quoted := "'" + strings.ReplaceAll(by, "'", "''") + "'"
	for range proofs {
		limited, end := context.WithTimeout(ctx, answerWithin)
		answers, err := k.db.PgConn().Exec(limited, "BEGIN; SET LOCAL synchronous_commit = remote_write; "+
			"SELECT set_config('wata.at', pg_logical_emit_message(true, 'wata', 'proof')::text, false); COMMIT; "+
			"SELECT coalesce(bool_or(write_lsn >= current_setting('wata.at')::pg_lsn), false)::text FROM pg_stat_replication WHERE application_name = "+quoted).ReadAll()
		late := limited.Err()
		end()
		if err != nil || late != nil {
			k.closes()
			return false
		}
		last := answers[len(answers)-1]
		if len(last.Rows) != 1 || string(last.Rows[0][0]) != "true" {
			return false
		}
	}
	return true
}

// slots has the leader keep, for each other server, what that one has not received; and for nobody else.
func (k *Keeper) slots(ctx context.Context, others []string) error {
	said, err := k.ask(ctx, "SELECT coalesce(string_agg(slot_name || ' ' || active::text || ' ' || coalesce(wal_status, ''), ','), '') FROM pg_replication_slots WHERE slot_type = 'physical'")
	if err != nil {
		return err
	}
	var wanted []string
	for _, one := range others {
		wanted = append(wanted, slot(one))
	}
	var there []string
	for one := range strings.SplitSeq(said, ",") {
		parts := strings.Split(one, " ")
		if len(parts) != 3 {
			continue
		}
		if parts[1] == "false" && strings.HasPrefix(parts[0], "wata_") && (parts[2] == "lost" || !slices.Contains(wanted, parts[0])) {
			if _, err := k.ask(ctx, "SELECT pg_drop_replication_slot('"+parts[0]+"')::text || ''"); err != nil {
				return err
			}
			continue
		}
		there = append(there, parts[0])
	}
	for _, one := range wanted {
		if !slices.Contains(there, one) {
			if _, err := k.ask(ctx, "SELECT slot_name::text FROM pg_create_physical_replication_slot('"+one+"')"); err != nil {
				return err
			}
		}
	}
	return nil
}

// Received is up to where this server's copy received the leader's log.
func (k *Keeper) Received(ctx context.Context) (string, error) {
	at, err := pgx.ParseConfig("sslmode=disable database=postgres application_name=watacluster")
	if err != nil {
		return "", err
	}
	at.Host, at.User, at.Password, at.Fallbacks = k.Socket, k.User, "", nil
	db, err := pgx.ConnectConfig(ctx, at)
	if err != nil {
		return "", err
	}
	defer db.Close(ctx)
	var said string
	err = db.QueryRow(ctx, "SELECT coalesce(pg_last_wal_receive_lsn()::text, '0/0')").Scan(&said)
	return said, err
}
