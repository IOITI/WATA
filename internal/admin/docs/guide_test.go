package docs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/admin/catalog"
	"github.com/IOITI/wata/internal/pine"
	"github.com/IOITI/wata/internal/reference"
)

// The guide itself: that it holds together, what its pages do not say, and that what they name is there. How it is written is
// in docs/notes/guide.md.

const (
	mostOfThePictures = 6 << 20 // they are in the console's program
	longTitle         = 45
	longSummary       = 130
)

func TestTheGuideHoldsTogether(t *testing.T) {
	g := Read()
	for _, wrong := range g.Wrong {
		t.Error(wrong)
	}
	if len(g.Sections) < 3 || len(g.Pages()) < 3 {
		t.Fatalf("%d sections and %d pages", len(g.Sections), len(g.Pages()))
	}
	twins, all := map[*Picture]bool{}, 0
	for _, one := range g.pictures {
		twins[one.Dark] = true
	}
	for _, one := range g.pictures {
		all += len(one.Content)
		switch twin := one.Dark; {
		case twins[one] && one.shown:
			t.Errorf("a page shows %s, which is another's dark twin: it shows the light one", one.Name)
		case twins[one]:
		case !one.shown:
			t.Errorf("no page shows %s", one.Name)
		case twin == nil:
			t.Errorf("%s has no dark twin", one.Name)
		case one.Width != twin.Width || one.Height != twin.Height:
			t.Errorf("%s is %d × %d, and its dark twin %d × %d", one.Name, one.Width, one.Height, twin.Width, twin.Height)
		}
	}
	if all > mostOfThePictures {
		t.Errorf("the pictures are %d bytes, for %d at most", all, mostOfThePictures)
	}
}

// pagesFiles are the pages as they are written, by their file.
func pagesFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, page := range Read().Pages() {
		file := "docs/guide/" + page.ID() + ".md"
		files[file] = reference.File(t, file)
	}
	return files
}

func TestThePagesAreWrittenForTheirFourReaders(t *testing.T) {
	refused := []struct {
		what    string
		pattern *regexp.Regexp
	}{
		{"HTML", regexp.MustCompile(`</?[a-zA-Z!][^>]*>?`)},
		{"a heading that is neither ## nor ###", regexp.MustCompile(`^(?:#|#{4,}) `)},
		{"a heading in a quote or a list", regexp.MustCompile(`^\s*(?:>|[-*+] |\d+\. )\s*#{1,6} `)},
		{"a line under a heading in place of its #", regexp.MustCompile(`^(?:=+|-+)\s*$`)},
		{"a task list", regexp.MustCompile(`^\s*[-*+] \[[ x]\] `)},
		{"spaces at the end of a line", regexp.MustCompile(`\s$`)},
		{"a percentage with a space, or an amount before its sign: 95% and €5, as the console writes them", regexp.MustCompile(`\d[ \x{a0}\x{202f}][%€]`)},
		{"an address of the console: a link to its page of the guide says where it is", regexp.MustCompile(`\]\(/`)},
		{"what a version changed, which is the CHANGELOG's", regexp.MustCompile(`(?i)\b(?:since|from|until|before|as of) (?:version |release )?v?\d+\.\d+|\bv\d+\.\d+`)},
	}
	for file, text := range pagesFiles(t) {
		text = strings.Replace(text, "\n<!-- pages: ", "\n", 1)
		first := true
		lines(text, func(line string, is kind) {
			if first || is != isText { // the first is its title
				first = false
				return
			}
			seen := masked(line)
			for _, one := range refused {
				if found := one.pattern.FindString(seen); found != "" {
					t.Errorf("%s: %s (%q in %q)", file, one.what, found, line)
				}
			}
			if strings.Count(seen, "](") != len(link.FindAllString(seen, -1)) {
				t.Errorf("%s: a link that is not read, or is cut by the end of its line: %q", file, line)
			}
		})
	}
	for _, page := range Read().Pages() {
		if len([]rune(page.Title)) > longTitle || len([]rune(page.Summary)) > longSummary || !strings.HasSuffix(page.Summary, ".") {
			t.Errorf("%s: a title is %d characters at most, a summary one sentence of %d at most", page.ID(), longTitle, longSummary)
		}
	}
}

// codes are what a page shows as code: what stands between backquotes, and the lines of its blocks.
func codes(text string) []string {
	var found []string
	lines(text, func(line string, is kind) {
		switch is {
		case isCode:
			found = append(found, strings.TrimSpace(line))
		case isText:
			for seen, from := masked(line), 0; from < len(seen); {
				at := strings.IndexByte(seen[from:], 0)
				if at < 0 {
					return
				}
				from += at
				to := from + len(seen[from:]) - len(strings.TrimLeft(seen[from:], "\x00"))
				found = append(found, strings.Trim(line[from:to], "` "))
				from = to
			}
		}
	})
	return found
}

func TestWhatThePagesNameIsThere(t *testing.T) {
	install := reference.File(t, "deploy/install_package.sh")
	written := reference.File(t, "deploy/.env.example") + reference.File(t, "deploy/docker-compose.yml") + reference.File(t, "etc/config_example.json")
	var roots []string
	setting := func(name string) bool {
		return slices.ContainsFunc(catalog.Params(), func(one *catalog.Param) bool {
			rest, is := strings.CutPrefix(one.Path, name)
			return is && (rest == "" || rest[0] == '.' || rest[0] == '[')
		})
	}
	for _, one := range catalog.Params() {
		root, _, _ := strings.Cut(one.Path, ".")
		if !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	// The Nasdaq 100 as a script asks for it: CAPITAL_US100.
	asset := func(name string) bool {
		ticker, is := pine.ParseTicker(name)
		return is && strings.EqualFold(ticker.Key, "us100")
	}
	command := regexp.MustCompile(`^wata[a-z]+$`)
	variable := regexp.MustCompile(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$`)
	path := regexp.MustCompile(`^[a-z_]+(?:\.[a-z_]+|\[[a-z_]+\])+$`)
	named := 0
	for file, text := range pagesFiles(t) {
		for _, code := range codes(text) {
			first, _, _ := strings.Cut(code, " ")
			root, _, _ := strings.Cut(code, ".")
			switch {
			case command.MatchString(first):
				if named++; !strings.Contains(install, "chmod +x /usr/local/bin/"+first+"\n") {
					t.Errorf("%s names the command %s, which the installation does not make", file, first)
				}
			case variable.MatchString(code):
				if named++; !strings.Contains(written, code) && !asset(code) {
					t.Errorf("%s names %s, which neither .env nor the compose file nor the configuration has", file, code)
				}
			case strings.Contains(file, "/settings-"): // made from the catalog, each key under where it is
			case path.MatchString(code) && slices.Contains(roots, root) && !strings.HasSuffix(code, ".example.com"):
				if named++; !setting(code) {
					t.Errorf("%s names the setting %s, which is not in the catalog", file, code)
				}
			}
		}
	}
	if named < 10 {
		t.Errorf("%d commands, variables and settings named, which is not how it was", named)
	}
}

// The page of Claude's tools is written by hand, a line each: it has them all, and says of each whether it writes.
func TestThePageOfClaudesToolsHasThemAll(t *testing.T) {
	var tools []struct {
		Name        string
		Annotations struct{ ReadOnlyHint bool }
	}
	if err := json.Unmarshal([]byte(reference.File(t, "internal/admin/toolbox/tools.json")), &tools); err != nil || len(tools) < 50 {
		t.Fatal(err, len(tools))
	}
	said := map[string][]bool{}
	for _, row := range regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\| (\\*\\*Writes\\*\\*: )?").FindAllStringSubmatch(reference.File(t, "docs/guide/reference/claude-tools.md"), -1) {
		said[row[1]] = append(said[row[1]], row[2] != "")
	}
	for _, tool := range tools {
		if writes := said[tool.Name]; len(writes) != 1 || writes[0] == tool.Annotations.ReadOnlyHint {
			t.Errorf("%s has %d lines on the page of Claude's tools, which say that it writes: %v, and it only reads: %v",
				tool.Name, len(writes), writes, tool.Annotations.ReadOnlyHint)
		}
		delete(said, tool.Name)
	}
	for name := range said {
		t.Errorf("the page of Claude's tools has %s, which is none", name)
	}
}

// inTheDark are the colours of a diagram's dark twin, by those of the light one.
var inTheDark = map[string]string{
	"#ffffff": "#171717", "#e5e5e5": "#404040", "#171717": "#fafafa", "#737373": "#a3a3a3",
	"#2563eb": "#60a5fa", "#15803d": "#4ade80", "#b91c1c": "#f87171",
}

// A diagram is drawn once, for a light page: its dark twin is the same in other colours.
//
//	WATA_KEEP=1 go test ./internal/admin/docs/
//
// writes the twins anew.
func TestADiagramsDarkTwinIsTheSameInOtherColours(t *testing.T) {
	folder := filepath.Join(reference.Root(t), "docs", "guide", "pictures")
	diagrams, err := filepath.Glob(filepath.Join(folder, "*.svg"))
	if err != nil || len(diagrams) == 0 {
		t.Fatal(err, len(diagrams))
	}
	colour := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	for _, file := range diagrams {
		name := filepath.Base(file)
		if strings.HasSuffix(name, dark+".svg") {
			continue
		}
		drawn, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		twin := colour.ReplaceAllStringFunc(string(drawn), func(light string) string {
			if inTheDark[light] == "" {
				t.Errorf("%s: %s is no colour of a diagram", name, light)
			}
			return inTheDark[light]
		})
		beside := strings.TrimSuffix(file, ".svg") + dark + ".svg"
		if os.Getenv("WATA_KEEP") != "" {
			if err := os.WriteFile(beside, []byte(twin), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if kept, err := os.ReadFile(beside); err != nil || string(kept) != twin {
			t.Errorf("%s has not its dark twin (%v): WATA_KEEP=1 go test ./internal/admin/docs/", name, err)
		}
	}
}

// Questions as an operator would ask them, each with the part of the guide that answers it: it is among the first three found.
func TestTheGuideAnswersWhatOneAsks(t *testing.T) {
	for question, answer := range map[string]string{
		"Why did my position not sell the moment it reached the stop-loss?": "trading/exits#why-a-sale-can-end-below-the-stop-loss",
		"change the stop loss":                               "trading/exits#set-the-stop-loss-and-the-take-profit",
		"what happens at the end of the day":                 "trading/market-hours#the-hours-of-a-day",
		"is a position kept overnight":                       "trading/exits#nothing-is-kept-overnight",
		"sell everything now":                                "trading/exits#sell-a-position-yourself",
		"turbo knocked out":                                  "start/what-it-is#what-a-turbo-is",
		"what happens when a service stops":                  "start/how-it-works#when-a-service-stops",
		"how do I go live":                                   "signals/signal-rules#switch-it-to-live",
		"no signal comes from my rule":                       "signals/signal-rules#when-no-signal-comes",
		"try a rule before it trades":                        "signals/signal-rules#try-it-before-it-trades",
		"the console does not open":                          "operating/when-something-goes-wrong#the-console-does-not-open",
		"what is a turbo":                                    "start/what-it-is#what-a-turbo-is",
		"can I lose all my money":                            "start/what-it-is",
		"can I trade the DAX":                                "start/what-it-is#what-it-does-not-do",
		"can I use another broker":                           "start/faq#can-wata-trade-with-another-broker-than-saxo",
		"do I need TradingView":                              "start/faq#do-i-need-tradingview",
		"do I have to write code":                            "start/faq#do-i-have-to-write-code",
		"raspberry pi":                                       "start/faq#does-it-run-on-a-raspberry-pi-an-arm-server-or-windows",
		"does WATA make money":                               "start/faq#does-it-make-money",
		"how much money do I need to start":                  "start/faq#how-much-money-should-i-start-with",
		"my taxes":                                           "start/faq#what-about-taxes",
		"trade several accounts":                             "start/faq#can-it-trade-several-accounts",
		"what data leaves my server":                         "start/faq#what-data-leaves-my-server-and-for-whom",
		"report a bug":                                       "start/faq#where-do-i-ask-a-question-or-report-a-bug",
		"my first strategy":                                  "start/first-strategy",
		"how long before I can go live":                      "start/first-strategy#before-you-begin-what-takes-time",
		"what should I try next after a bad backtest":        "start/first-strategy#your-next-idea",
		"the price went through my stop":                     "trading/exits#why-a-sale-can-end-below-the-stop-loss",
		"the services of WATA":                               "start/how-it-works#the-services",
		"what if the trader is down":                         "operating/when-something-goes-wrong#a-service-is-down",
		"where are my files kept":                            "start/how-it-works#where-things-are-kept",
		"how much memory for the server":                     "start/what-you-need#a-server",
		"create a telegram bot":                              "start/what-you-need#a-telegram-bot",
		"what does it cost":                                  "start/what-you-need#what-it-costs",
		"Saxo asks me to sign in again":                      "start/connect-saxo#when-saxo-asks-you-to-sign-in-again",
		"SaxoTraderGO signs me out":                          "start/connect-saxo#prices-in-real-time",
		"use the simulation account":                         "start/connect-saxo#the-simulation-account",
		"why is the next entry blocked":                      "trading/dashboard#will-the-next-signal-be-traded",
		"why was my signal refused":                          "trading/from-signal-to-order#what-refuses-an-entry",
		"what became of a signal":                            "trading/from-signal-to-order#find-out-what-became-of-a-signal",
		"buy a turbo by hand":                                "trading/from-signal-to-order#send-a-signal-yourself",
		"which turbo is bought":                              "trading/turbo-and-size#which-turbo-it-buys",
		"risk less on each trade":                            "trading/turbo-and-size#how-many-it-buys",
		"Saxo refused my order for funds":                    "trading/turbo-and-size#when-saxo-refuses-an-order-for-funds",
		"export my trades to a spreadsheet":                  "trading/positions-and-orders#look-at-your-trades",
		"slippage":                                           "trading/positions-and-orders#what-a-trade-loses-on-the-way",
		"Saxo refuses a sale":                                "trading/positions-and-orders#when-saxo-refuses-a-sale",
		"New York time":                                      "trading/market-hours#whose-clock",
		"does it trade on holidays":                          "trading/market-hours#weekends-and-holidays",
		"no trade around the CPI":                            "trading/market-hours#stay-out-of-us-releases",
		"stale price":                                        "trading/watchlist#read-the-page",
		"pause trading":                                      "trading/protections",
		"limit the loss of a day":                            "trading/protections#limits-of-the-day",
		"stop when the account falls":                        "trading/protections#protect-the-account",
		"a day is missing from the prices":                   "signals/recorded-prices#when-prices-are-missing",
		"download the history of the Nasdaq":                 "signals/recorded-prices#download-the-past",
		"what is a range bar":                                "signals/recorded-prices#bars-of-time-or-of-range",
		"import a script from TradingView":                   "signals/indicators-and-charts#bring-in-a-script",
		"does my indicator repaint":                          "signals/indicators-and-charts#can-it-be-a-rule",
		"add an alert to an indicator":                       "signals/indicators-and-charts#give-it-alerts",
		"syminfo.mintick":                                    "signals/indicators-and-charts#what-differs-from-tradingview",
		"mute the alerts of a chart":                         "signals/indicators-and-charts#see-the-prices",
		"sign in to LuxAlgo":                                 "signals/luxalgo-library#switch-it-on",
		"the licence of an indicator":                        "signals/luxalgo-library#take-it-as-a-script",
		"are my signals late":                                "signals/engine-monitor",
		"the feed is behind":                                 "signals/engine-monitor#when-something-is-wrong",
		"start a backtest":                                   "research/start-a-backtest#start-one",
		"turbos made up from the index":                      "research/start-a-backtest#recorded-turbos-or-made-up-ones",
		"can I trust this backtest":                          "research/read-a-result#can-it-be-believed",
		"is my strategy better than chance":                  "research/read-a-result#does-it-beat-chance",
		"the worst drawdown of a run":                        "research/read-a-result#the-figures",
		"try several values of a setting":                    "research/sweeps-and-robustness#sweep-a-setting",
		"overfitting":                                        "research/sweeps-and-robustness#read-a-sweep",
		"apply the settings of a backtest":                   "research/configurations#apply-a-run-to-wata",
		"run a backtest every evening":                       "research/configurations#make-it-again-each-evening",
		"paper trading":                                      "research/paper-trading",
		"is my strategy broken":                              "research/paper-trading#edge-watch-broken-or-just-unlucky",
		"why is live different from the backtest":            "research/paper-trading#live-paper-and-backtest-side-by-side",
		"what is a trend day":                                "research/market-days#the-type-of-a-session",
		"write a note on a day":                              "research/market-days#read-the-calendar",
		"why does my strategy fail":                          "research/recurring-failures",
		"combine two strategies":                             "research/portfolios",
		"find a second strategy":                             "research/portfolios#find-a-second-strategy",
		"the lock box":                                       "research/experiments#the-lock-box",
		"open an experiment":                                 "research/experiments#open-an-experiment",
		"how much did I make this month":                     "research/your-trades",
		"the daily report":                                   "operating/telegram#the-daily-report",
		"how long does WATA take to buy":                     "research/your-trades",
		"how much does the AI agent cost":                    "ai/the-ai-agent#what-it-costs-and-its-limits",
		"I spent too much on the AI":                         "ai/the-ai-agent#what-it-costs-and-its-limits",
		"set the Claude API key":                             "ai/the-ai-agent#switch-it-on",
		"what does the AI see of my trades":                  "ai/the-ai-agent#what-it-sees",
		"can the AI agent trade":                             "ai/the-ai-agent",
		"apply a proposal of the agent":                      "ai/what-it-may-propose#before-you-apply-a-proposal",
		"what does the agent remember":                       "ai/memory-and-routines",
		"start a research task":                              "ai/memory-and-routines#give-it-a-task",
		"the research queue":                                 "ai/memory-and-routines#the-research-queue",
		"a debrief every evening":                            "ai/memory-and-routines#what-it-can-write-by-itself",
		"connect Claude Code":                                "ai/claude-mcp#connect-claude-code",
		"make a token for Claude":                            "ai/claude-mcp#open-the-door",
		"revoke a token":                                     "operating/security#if-something-was-seen-or-stolen",
		"restart a service":                                  "operating/day-to-day#start-a-service-again",
		"how do I change a setting":                          "operating/day-to-day#change-a-setting",
		"undo a change of the configuration":                 "operating/day-to-day#go-back-to-an-earlier-configuration",
		"where are the logs":                                 "operating/day-to-day#read-the-logs",
		"who signed in":                                      "operating/day-to-day#see-who-signed-in-and-who-did-what",
		"install a new release":                              "operating/releases",
		"undo an update":                                     "operating/releases#go-back-to-the-previous-release",
		"update WATA":                                        "operating/releases",
		"upgrade to a new version":                           "operating/releases",
		"the position monitor is down":                       "operating/when-something-goes-wrong#the-position-monitor-is-down",
		"the certificate has expired":                        "operating/when-something-goes-wrong#the-console-does-not-open",
		"config.json is refused":                             "operating/when-something-goes-wrong#a-mistake-in-configjson",
		"change the password of the database":                "operating/security#the-passwords-of-the-database-and-of-rabbitmq",
		"make the console read-only":                         "operating/security#make-the-console-read-only",
		"a server was left behind":                           "operating/several-servers#bring-back-a-server-that-was-left-behind",
		"a service waits for the new release":                "operating/releases#apply-what-waits",
		"go back to the previous release":                    "operating/releases#go-back-to-the-previous-release",
		"open the console from my phone":                     "operating/access",
		"Forbidden":                                          "operating/access#when-it-refuses-you",
		"I forgot my password":                               "operating/access#when-it-refuses-you",
		"how do I change a password":                         "operating/access#your-password-and-your-code",
		"where are the credentials kept":                     "operating/security#where-the-credentials-are",
		"my phone was stolen":                                "operating/security#if-something-was-seen-or-stolen",
		"rotate the webhook token":                           "operating/security#the-two-tokens-wata-makes-itself",
		"restore a backup of the database":                   "operating/backups-and-disk#bring-back-a-copy",
		"copy the backups off the server":                    "operating/backups-and-disk#send-them-off-the-server",
		"the disk is full":                                   "operating/backups-and-disk#the-disk",
		"move WATA to a new server":                          "operating/backups-and-disk#move-to-another-server",
		"add a second server":                                "operating/several-servers#add-a-second-server",
		"what happens when a server fails":                   "operating/several-servers#when-a-server-fails",
		"ask the Telegram bot":                               "operating/telegram#ask-the-bot",
		"why did I get no message on Telegram":               "operating/telegram#when-no-message-comes",
		"what to do with an open position when WATA is down": "operating/when-something-goes-wrong#if-a-position-is-open",
		"nothing is bought":                                  "operating/when-something-goes-wrong#nothing-is-bought",
		"a service is down":                                  "operating/when-something-goes-wrong#a-service-is-down",
		"the server restarted":                               "operating/when-something-goes-wrong#after-the-server-restarted",
		"stoploss_percent":                                   "reference/settings-trading#stop-loss-take-profit-and-trailing-stop",
		"what is stop_overshoot_percent":                     "reference/settings-trading#pauses-trades-and-breakers",
		"day_files_retention_days":                           "reference/settings-prices#kept-and-watched-1",
		"the heap of the shadow rules":                       "reference/settings-prices#pine-runners",
		"effort of the triage":                               "reference/settings-ai#alert-triage",
		"how long before I am signed out when idle":          "reference/settings-server#sessions",
		"database connections at most":                       "reference/settings-server#postgresql",
		"the address of the webhook":                         "reference/webhook#set-up-an-alert",
		"set up an alert in TradingView":                     "reference/webhook#set-up-an-alert",
		"what does a webhook message hold":                   "reference/webhook#the-message",
		"my alert does not arrive":                           "reference/webhook#when-it-doesnt-work",
		"the tools of Claude":                                "reference/claude-tools",
		"what does pine_rule_check do":                       "reference/claude-tools#scripts",
		"lockbox_set":                                        "reference/claude-tools#experiments",
		"watastop":                                           "reference/server-commands#start-stop-look",
		"watadeploy rollback":                                "reference/server-commands#releases",
		"watamcptoken":                                       "reference/server-commands#sign-ins-and-secrets",
		"what is a knock-out level":                          "reference/glossary#turbos-and-orders",
		"what does repaint mean":                             "reference/glossary#signals",
		"what is overfitting":                                "reference/glossary#research",
	} {
		var found []string
		for _, one := range Read().Search(question, 3) {
			found = append(found, strings.TrimPrefix(one.Address(), "/docs/"))
		}
		if !slices.Contains(found, answer) {
			t.Errorf("%q: %s is not among %v", question, answer, found)
		}
	}
}
