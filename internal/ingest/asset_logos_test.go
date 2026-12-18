package ingest

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"talon/internal/market"
	"talon/internal/storage"
)

type logoTransport func(*http.Request) (*http.Response, error)

func (fn logoTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestLogoSources(t *testing.T) {
	const directory = `{"data":[{"assetCode":"BAT","logoUrl":"https://bin.bnbstatic.com/bat.png"},{"assetCode":"OTHER","logoUrl":"https://unknown.example/x.png"}]}`
	client := &http.Client{Transport: logoTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != assetDirectory {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(directory))}, nil
	})}
	collector := logoCollector{client: client}
	if err := collector.directory(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(collector.urls) != 1 || collector.urls["BAT"] != "https://bin.bnbstatic.com/bat.png" {
		t.Fatal(collector.urls)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 28, 28))); err != nil {
		t.Fatal(err)
	}
	if !validLogo(buf.Bytes()) || validLogo(buf.Bytes()[:36]) || validLogo([]byte("bad response")) {
		t.Fatal("PNG validation")
	}
}

func TestLogoPriorityFallbackAndRecovery(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := storage.Open(ctx, filepath.Join(dir, "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	var listings []market.Listing
	for _, ticker := range []string{"NEW", "BAT"} {
		listings = append(listings, market.Listing{AssetKey: "binance:" + ticker, Ticker: ticker, Symbol: ticker + "USDT", Status: "TRADING", Tick: "0.01", Step: "1", Multiplier: "1"})
	}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		if err := store.SaveCatalog(ctx, "binance", kind, listings, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.SetWatch(ctx, "2", true, 0); err != nil {
		t.Fatal(err)
	}
	due, err := store.DueLogos(ctx, now)
	if err != nil || len(due) != 2 || due[0].Ticker != "BAT" {
		t.Fatalf("priority: %+v %v", due, err)
	}
	data := []byte("bundled image")
	collector := logoCollector{store: store, assets: fstest.MapFS{"asset-logos/web3icons-bat.png": {Data: data}}}
	for _, item := range due {
		if err := collector.sync(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	if next, err := store.DueLogos(ctx, now.Add(2*time.Hour)); err != nil || len(next) != 1 || next[0].Ticker != "NEW" {
		t.Fatalf("retry: %+v %v", next, err)
	}
	if next, err := store.DueLogos(ctx, now.Add(31*24*time.Hour)); err != nil || len(next) != 2 {
		t.Fatalf("refresh: %+v %v", next, err)
	}
	if err := store.RetryLogo(ctx, 2, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	cached, digest, err := store.AssetLogo(ctx, 2)
	if err != nil || !bytes.Equal(cached, data) {
		t.Fatalf("stale cache: %v", err)
	}
	for _, kind := range []market.Kind{market.Spot, market.Perpetual} {
		rows, err := store.Instruments(ctx, kind, 0, 10)
		if err != nil || len(rows) != 2 || rows[1].LogoSHA256 != digest {
			t.Fatalf("shared logo: %+v %v", rows, err)
		}
	}
	if err := os.Remove(filepath.Join(dir, "asset-logos", "2-"+digest+".png")); err != nil {
		t.Fatal(err)
	}
	if err := store.CheckLogoCache(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.AssetLogo(ctx, 2); !errors.Is(err, storage.ErrNotFound) {
		t.Fatal(err)
	}
	if next, err := store.DueLogos(ctx, now); err != nil || len(next) != 1 || next[0].Ticker != "BAT" {
		t.Fatalf("repair: %+v %v", next, err)
	}
}
