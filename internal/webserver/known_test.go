package webserver

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The addresses that TradingView says it sends its alerts from: https://www.tradingview.com/support/solutions/43000529348
var tradingView = []string{"52.89.214.238", "34.212.75.30", "54.218.53.128", "52.32.178.7"}

func TestTheWebhookIsOpenToTradingViewAndToNobodyElse(t *testing.T) {
	if want := append([]string{"127.0.0.1", "192.168.65.1"}, tradingView...); !slices.Equal(known, want) {
		t.Errorf("taken from %q, want %q", known, want)
	}
	compose, err := os.ReadFile("../../deploy/docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`api-ip-whitelist\.ipallowlist\.sourcerange=([^"]+)"`).FindSubmatch(compose)
	if found == nil {
		t.Fatal("Traefik's list is not where it was")
	}
	if want := "127.0.0.1/32, " + strings.Join(tradingView, "/32, ") + "/32"; string(found[1]) != want {
		t.Errorf("Traefik lets in %s, want %s", found[1], want)
	}
}
