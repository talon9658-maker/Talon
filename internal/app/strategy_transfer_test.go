package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
	"talon/internal/strategy"
)

func TestStrategyTransferResolvesReferenceAndImportsOnlyAsDraft(t *testing.T) {
	source, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	destination, _ := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: t.TempDir()})
	ctx := context.Background()
	now := time.Now()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := source.store.SaveCatalog(ctx, "binance", market.Perpetual, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	if err := destination.store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	tree := strategy.Templates()[0].Tree
	tree.Scope, tree.InstrumentIDs = "static", []string{"1"}
	rule, err := source.store.ChangeStrategy(ctx, 0, storage.RuleChange{Name: "静态范围策略", Tree: &tree}, now.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := strconv.ParseInt(rule.ID, 10, 64)
	rule, err = source.store.ChangeStrategy(ctx, id, storage.RuleChange{State: "enabled", Revision: rule.Revision}, now.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if err := source.store.SetStrategyMute(ctx, id, now.Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get("http://" + source.Addr() + "/api/v1/strategies/" + rule.ID + "/export")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != 200 || response.Header.Get("Content-Disposition") != `attachment; filename="talon-strategy-1.json"` {
		t.Fatalf("export: %d %s %s %v", response.StatusCode, response.Header.Get("Content-Disposition"), body, err)
	}
	for _, forbidden := range []string{`"state"`, `"instrument_ids"`, `"muted_until"`, `"revision"`, `"profile"`, `"webhook"`} {
		if bytes.Contains(body, []byte(forbidden)) {
			t.Fatalf("export exposed nonportable field %s: %s", forbidden, body)
		}
	}
	var exchange storage.StrategyTransfer
	if err := json.Unmarshal(body, &exchange); err != nil || len(exchange.Instruments) != 1 || exchange.Instruments[0].Kind != market.Perpetual {
		t.Fatalf("portable instrument reference: %+v %v", exchange, err)
	}
	cookie, token := openTestSession(t, destination)
	importRule := func(body []byte, expected int) []byte {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+destination.Addr()+"/api/v1/strategies/import", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set(csrfHeader, token)
		request.AddCookie(cookie)
		resp, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		payload, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != expected {
			t.Fatalf("import: %d %s %v", resp.StatusCode, payload, err)
		}
		return payload
	}
	importRule(body, 422)
	importRule([]byte(strings.Replace(string(body), `"schema":1`, `"schema":1,"state":"enabled"`, 1)), 400)
	importRule(append(bytes.Clone(body), []byte(`{}`)...), 400)
	if rules, err := destination.store.StrategyRules(ctx, false); err != nil || len(rules) != 0 {
		t.Fatalf("rejected imports wrote rules: %+v %v", rules, err)
	}
	if err := destination.store.SaveCatalog(ctx, "binance", market.Perpetual, []market.Listing{listing}, now); err != nil {
		t.Fatal(err)
	}
	for _, expectedID := range []string{"1", "2"} {
		var saved storage.StrategyRule
		if err := json.Unmarshal(importRule(body, 201), &saved); err != nil || saved.ID != expectedID || saved.State != "draft" || saved.MutedUntil != 0 || saved.Version != 1 || !slices.Equal(saved.Tree.InstrumentIDs, []string{"2"}) {
			t.Fatalf("imported draft: %+v %v", saved, err)
		}
	}
	if active, err := destination.store.StrategyRules(ctx, true); err != nil || len(active) != 0 {
		t.Fatalf("import unexpectedly activated rules: %+v %v", active, err)
	}
}
