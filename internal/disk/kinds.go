package disk

import (
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
)

// The kinds of data that take the disk, read from a sample of what was measured (folders, tables, Docker, dumps). They are
// read each time, so that a kind changed here applies to the samples already kept.

// Model is how a kind grows, for the projection.
type Model string

const (
	Trend   Model = "trend"   // at the pace measured, nothing removes it
	Months  Model = "months"  // monthly partitions, dropped once older than a number of months
	Days    Model = "days"    // days removed once older than a number of days
	Cap     Model = "cap"     // removed beyond a size
	Backups Model = "backups" // the dumps: the Sunday ones hold the bars
)

// The families, in the order they are shown.
const (
	prices    = "Prices"
	backtests = "Backtests and research"
	database  = "Database"
	dumps     = "Backups"
	logs      = "Logs"
	releases  = "Releases and Docker"
	admin     = "Admin"
	other     = "Other WATA files"
	system    = "System"
)

// Families groups the kinds.
var Families = []string{prices, backtests, database, dumps, logs, releases, admin, other, system}

// logCap is what each service's log takes at most: it rotates at 2 MiB, 31 files kept besides the one written.
const logCap = 32 * 2 * 1024 * 1024

const (
	databaseFolder = "var/lib/postgresql"
	logFolder      = "var/log"
	releaseFolder  = "release"
)

var (
	saxoTables    = []string{"price_bar_10s", "price_recorder_coverage", "price_volume", "price_instrument"}
	capitalTables = []string{"capital_bar_10s", "capital_coverage", "capital_minute", "capital_instrument", "capital_feed_state"}
	taTables      = []string{"ta_engine_tick", "ta_rule_run"}

	// partitioned names the tables split by month, by the kind each belongs to.
	partitioned = map[string]string{"saxo_bars": "price_bar_10s", "capital_bars": "capital_bar_10s"}

	partitionName = regexp.MustCompile(`_y(\d{4})m(\d{2})$`)
)

// Kind is one sort of data on the disk.
type Kind struct {
	ID, Label, Family string
	Model             Model
	Knob              string // the retention a projection may change, "" when there is none
	Link              string // where it is set or seen in the console, "" when nowhere
	Note              string
}

// Kinds are all of them, in the order they are shown.
var Kinds = []Kind{
	{"saxo_bars", "Saxo's recorded prices", prices, Months, "saxo_retention_months", "/data/providers/saxo",
		"The price recorder's ten-second bars of the turbos and the index, in PostgreSQL."},
	{"capital_bars", "Capital.com's prices", prices, Months, "capital_retention_months", "/data/providers/capital",
		"The Capital.com feed's ten-second bars and minutes, in PostgreSQL."},
	{"capital_day_files", "Capital.com's day files", prices, Days, "capital_day_files_days", "/data/providers/capital",
		"The same bars written as a file per day, for backtests on files."},
	{"dukascopy", "Dukascopy's history", prices, Days, "dukascopy_retain_days", "/data/providers/dukascopy",
		"The hours downloaded and the bars made of them."},
	{"price_export", "Price exports", prices, Trend, "", "", "The files wataprices export writes on the server; never removed."},
	{"backtest_runs", "Backtest runs", backtests, Trend, "", "/backtests",
		"Each run's folder, paper days included (kept 60 days); a run is removed by hand."},
	{"signal_cache", "Pine answers kept", backtests, Cap, "signal_cache_mb", "/config",
		"What the Pine runner answered, kept so that a script run again on the same days costs nothing."},
	{"research_export", "Research export", backtests, Days, "research_keep_days", "/backtests",
		"The finished days written for the lab on the Mac."},
	{"backtests_other", "Other backtest files", backtests, Trend, "", "/backtests",
		"Paper trading's index, Edge Watch's models, the turbo model, the former backtester's runs."},
	{"ta_monitoring", "TA engine monitoring", database, Days, "ta_monitoring_days", "/ta/monitor",
		"The engine's ticks and rule runs, in PostgreSQL."},
	{"trading_records", "Trading records", database, Trend, "", "",
		"Positions, orders, requests to Saxo, signals and the other tables; never removed."},
	{"database_other", "Database's own files", database, Trend, "", "",
		"The write-ahead log, the catalog and the free space inside the tables' files."},
	{"backups", "Database dumps", dumps, Backups, "", "/system", "14 nightly dumps without the bars, 4 Sunday ones with them."},
	{"wata_logs", "WATA's logs", logs, Cap, "", "/logs", "Each service's log, rotated at 64 MiB."},
	{"container_logs", "Docker's container logs", logs, Trend, "", "",
		"What each container writes to its standard output, kept by Docker."},
	{"system_logs", "System logs", logs, Trend, "", "", "/var/log, the system journal included."},
	{"releases", "Release folders", releases, Trend, "", "/system#release",
		"A folder per release installed; watadeploy prune keeps the newest three and those in use."},
	{"docker_images", "Docker images", releases, Trend, "", "/system#release",
		"WATA's images per release, PostgreSQL's, RabbitMQ's, Traefik's."},
	{"docker_build_cache", "Docker build cache", releases, Trend, "", "",
		"What Docker kept of each image's build; a cleanup takes what nothing used for a day."},
	{"docker_containers", "Containers' own files", releases, Trend, "", "", "What each container wrote outside its mounts."},
	{"admin_files", "Admin's files", admin, Trend, "", "/ta/indicators",
		"Pine scripts and their versions, signal rules, the AI agent's conversations and memory."},
	{"wata_other", "Other WATA files", other, Trend, "", "",
		"RabbitMQ's data, certificates, settings, keys and what older versions left."},
	{"system", "System", system, Trend, "", "", "Everything else on the disk: the system, its packages, other users' files."},
}

// inWATA are the kinds inside /app/wata: what is left of it is "Other WATA files".
var inWATA = []string{
	"capital_day_files", "dukascopy", "price_export", "backtest_runs", "signal_cache", "research_export",
	"backtests_other", "backups", "wata_logs", "admin_files", "releases",
}

// bytesOf is a number of bytes a sample holds, when it holds one.
func bytesOf(value any) (int64, bool) {
	n, is := pyjson.Real(value)
	return int64(n), is
}

// Sizes is each kind's bytes in a sample. A kind that was not measured is not in it.
func Sizes(sample *pyjson.Object) map[string]int64 {
	found := map[string]int64{}
	from := func(kind string, values *pyjson.Object, key string) {
		if n, is := bytesOf(values.Get(key)); is {
			found[kind] = n
		}
	}
	folders := sample.In("folders")
	for kind, folder := range map[string]string{
		"capital_day_files": "var/lib/price_history/capital", "dukascopy": "var/lib/price_history/dukascopy",
		"research_export": "var/lib/price_history/research", "price_export": "var/lib/price_export",
		"backtest_runs": "var/lib/backtests/runs", "signal_cache": "var/lib/backtests/_signal_cache",
		"backups": "var/lib/backups", "wata_logs": logFolder, "admin_files": "var/lib/admin",
	} {
		from(kind, folders, folder)
	}
	host := sample.In("host_folders")
	from("container_logs", host, "/var/lib/docker/containers")
	from("system_logs", host, "/var/log")
	docker := sample.In("docker")
	from("docker_images", docker, "images")
	from("docker_build_cache", docker, "build_cache")
	from("docker_containers", docker, "containers")

	tables := sample.In("tables")
	if tables.Len() > 0 {
		for name := range tables.Keys() {
			kind := "trading_records"
			switch {
			case slices.Contains(saxoTables, name):
				kind = "saxo_bars"
			case slices.Contains(capitalTables, name):
				kind = "capital_bars"
			case slices.Contains(taTables, name):
				kind = "ta_monitoring"
			}
			n, _ := bytesOf(tables.Get(name))
			found[kind] += n
		}
		for _, kind := range []string{"saxo_bars", "capital_bars", "ta_monitoring", "trading_records"} {
			found[kind] += 0
		}
	}

	// less leaves in a kind what a total holds beyond other kinds, when the total was measured.
	less := func(kind string, total int64, measured bool, parts ...string) {
		if !measured {
			return
		}
		for _, part := range parts {
			total -= found[part]
		}
		found[kind] = max(0, total)
	}
	backtestsFolder, measured := bytesOf(folders.Get("var/lib/backtests"))
	less("backtests_other", backtestsFolder, measured, "backtest_runs", "signal_cache")
	if versions, is := sample.Get("releases").(*pyjson.Object); is {
		total, _ := bytesOf(folders.Get(releaseFolder))
		for _, value := range versions.All() {
			n, _ := bytesOf(value)
			total += n
		}
		found["releases"] = total
	}
	stored, measured := bytesOf(folders.Get(databaseFolder))
	inDatabase := stored
	if _, saxo := found["saxo_bars"]; saxo {
		less("database_other", stored, measured, "saxo_bars", "capital_bars", "ta_monitoring", "trading_records")
	}
	if !measured {
		inDatabase = found["saxo_bars"] + found["capital_bars"] + found["ta_monitoring"] + found["trading_records"]
	}
	whole, measured := bytesOf(folders.Get(""))
	less("wata_other", whole-inDatabase, measured, inWATA...)

	// The kinds outside /app/wata are on Docker's or the system's folders: all of them on one disk here.
	if holding := HoldingWATA(sample); holding != nil && len(sample.List("filesystems")) == 1 {
		used, _ := bytesOf(holding.Get("used"))
		for _, n := range found {
			used -= n
		}
		found["system"] = max(0, used)
	}
	return found
}

// FamilySizes is what each family takes, of the sizes of a sample.
func FamilySizes(sizes map[string]int64) map[string]int64 {
	totals := map[string]int64{}
	for _, family := range Families {
		totals[family] = 0
	}
	for _, kind := range Kinds {
		totals[kind.Family] += sizes[kind.ID]
	}
	return totals
}

// HoldingWATA is the filesystem that holds /app/wata, whose free space the alarms judge; nil without one.
func HoldingWATA(sample *pyjson.Object) *pyjson.Object {
	var first *pyjson.Object
	for i, one := range sample.List("filesystems") {
		filesystem, _ := one.(*pyjson.Object)
		if pyjson.Truthy(filesystem.Get("wata")) {
			return filesystem
		}
		if i == 0 {
			first = filesystem
		}
	}
	return first
}

// LogCap is the most WATA's logs may take: each service's rotation, and what is there besides.
func LogCap(sample *pyjson.Object) int64 {
	services := int64(0)
	for path := range sample.In("folders").Keys() {
		if strings.HasPrefix(path, logFolder+"/wata-") {
			services++
		}
	}
	return max(services, 1) * logCap
}

// PartitionMonth is the month of a partition named <table>_yYYYYmMM, as YYYY-MM.
func PartitionMonth(name string) (string, bool) {
	found := partitionName.FindStringSubmatch(name)
	if found == nil {
		return "", false
	}
	return found[1] + "-" + found[2], true
}
