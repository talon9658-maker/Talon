package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"talon/internal/market"
)

func TestMinuteCompactionRetainsProtectedAndIncompleteBuckets(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	now := start.AddDate(0, 0, 45)
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	listings := make([]market.Listing, 0, 5)
	for _, symbol := range []string{"AAA", "BBB", "BTC", "CCC", "DDD", "EEE", "FFF", "GGG"} {
		listings = append(listings, market.Listing{AssetKey: "binance:" + symbol, Ticker: symbol, Symbol: symbol + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
	}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, listings, start); err != nil {
		t.Fatal(err)
	}
	for _, listing := range listings {
		id := compactionInstrument(t, store, listing.Symbol)
		rows := compactionMinutes(start, 720)
		for index := 5; index < len(rows); index++ {
			rows[index].BaseVolume = "0." + strconv.FormatUint(uint64(index)*2654435761*uint64(id)%1000000007, 10)
		}
		if listing.Ticker == "AAA" {
			correction := rows[5]
			correction.Close, correction.AvailableAt = "12", correction.AvailableAt+compactionMinute
			rows = append(rows[:719:719], correction)
		}
		if err := store.SaveBars(ctx, id, compactionMinute, rows); err != nil {
			t.Fatal(err)
		}
	}
	id := compactionInstrument(t, store, "AAAUSDT")
	tracked := compactionInstrument(t, store, "BBBUSDT")
	benchmark := compactionInstrument(t, store, "BTCUSDT")
	manual := compactionInstrument(t, store, "CCCUSDT")
	watched := compactionInstrument(t, store, "DDDUSDT")
	if _, err := store.db.Exec(`INSERT INTO monitor_demand SELECT asset_id,'manual',2,?,0 FROM instrument WHERE id=?`, start.UnixMilli(), manual); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO watch SELECT asset_id,1,1,? FROM instrument WHERE id=?`, start.UnixMilli(), watched); err != nil {
		t.Fatal(err)
	}
	if err := transact(ctx, store.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO strategy_rule (id,name,state,revision,version,changed_at) VALUES(1,'retention','draft',1,1,0)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO strategy_version VALUES(1,1,'{}','digest',0)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO strategy_signal (id,rule_id,version,instrument_id,cutoff_at,evaluated_at,mode,evidence) VALUES(1,1,1,?,?,?,'strict','{}')`, tracked, start.UnixMilli()+60000, start.UnixMilli()+60000); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO strategy_track(signal_id,horizon_ms,due_at) VALUES(1,300000,?)`, start.UnixMilli()+360000)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	archiveCompactionInput(t, store, start)
	preview, err := store.PreviewArchive(ctx, now)
	if err != nil || len(preview.Tiers) != 4 || preview.Tiers[0].Sample == nil {
		t.Fatalf("compaction preview: %+v %v", preview, err)
	}
	sample := preview.Tiers[0].Sample
	if sample.State != "evaluated" || sample.CandidateRows <= 0 || sample.CandidateRows+sample.RetainedRows != sample.Rows ||
		sample.KeepReasons["manual_lock"] != 720 || sample.KeepReasons["focused_retention"] != 720 || sample.KeepReasons["signal_evidence"] != 1440 || sample.KeepReasons["incomplete_or_revised_bucket"] == 0 {
		t.Fatalf("candidate or protections are incorrect: %+v", sample)
	}
	if latest, err := store.LatestArchiveCompaction(ctx, 0); err != nil || latest != nil {
		t.Fatalf("preview created an audit or modified archive state: %+v %v", latest, err)
	}
	if _, err := store.compactArchive(ctx, now, func() error { return ErrArchiveSpace }); !errors.Is(err, ErrArchiveSpace) {
		t.Fatalf("compaction scratch protection: %v", err)
	}
	if _, err := store.db.Exec(`CREATE TRIGGER reject_compaction BEFORE INSERT ON bar_compaction BEGIN SELECT RAISE(ABORT,'test commit failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.compactArchive(ctx, now, func() error { return nil }); err == nil {
		t.Fatal("compaction must fail if the audit cannot be committed")
	}
	files, err := os.ReadDir(filepath.Join(filepath.Dir(path), "market-bars"))
	if err != nil || len(files) != 1 {
		t.Fatalf("failed compaction changed archive files: %v %v", files, err)
	}
	sourcePath := filepath.Join(filepath.Dir(path), "market-bars", files[0].Name())
	sourceContents, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DROP TRIGGER reject_compaction`); err != nil {
		t.Fatal(err)
	}
	result, err := store.compactArchive(ctx, now, func() error { return nil })
	if err != nil || result.RemovedRows == 0 || result.SavedBytes <= 0 {
		t.Fatalf("compaction: %+v, %v", result, err)
	}
	status, err := store.LatestArchiveCompaction(ctx, compactionMinute)
	if err != nil || status == nil || status.PendingCleanup || status.RemovedRows != result.RemovedRows || status.SavedBytes != result.SavedBytes || status.CompletedAt != now.UnixMilli() {
		t.Fatalf("compaction audit: %+v, %v", status, err)
	}
	from, to := start.UnixMilli(), start.Add(12*time.Hour).UnixMilli()
	fine, err := store.Bars(ctx, id, compactionMinute, from, to)
	if err != nil || len(fine) != 9 || len(market.MissingBars(fine, from, to, compactionMinute, now.UnixMilli())) == 0 {
		t.Fatalf("fine retention/gaps: %v, %v", fine, err)
	}
	coarse, err := store.BarsAsOf(ctx, id, compactionBucket, from, to, now.UnixMilli())
	if err != nil || len(coarse) != 142 || coarse[0].Open != "10" || coarse[0].High != "14" || coarse[0].Low != "9" || coarse[0].Close != "11" || coarse[0].BaseVolume != "0.625" || coarse[0].QuoteVolume != "6.875" {
		t.Fatalf("coarse retention: %v, %v", coarse, err)
	}
	earlier, err := store.BarsAsOf(ctx, id, compactionBucket, from, to, now.UnixMilli()-1)
	if err != nil || len(earlier) != 0 {
		t.Fatalf("new aggregates must not appear in point-in-time history before creation: %v, %v", earlier, err)
	}
	for _, protected := range []int64{manual, watched} {
		rows, err := store.Bars(ctx, protected, compactionMinute, from, to)
		if err != nil || len(rows) != 720 {
			t.Fatalf("protected asset %d changed: got %d, %v", protected, len(rows), err)
		}
	}
	for _, protected := range []int64{tracked, benchmark} {
		rows, err := store.Bars(ctx, protected, compactionMinute, from, from+2*compactionBucket)
		if err != nil || len(rows) != 10 {
			t.Fatalf("pending evidence %d changed: got %d, %v", protected, len(rows), err)
		}
	}
	var retired string
	if err := store.db.QueryRow(`SELECT old_path FROM bar_compaction WHERE unlinked=1`).Scan(&retired); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), filepath.FromSlash(retired))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retired fragment still exists or could not be checked: %v", err)
	}
	if err := os.WriteFile(sourcePath, sourceContents, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE bar_compaction SET unlinked=0 WHERE old_path=?`, retired); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var replacement string
	if err := store.db.QueryRow(`SELECT replacement_coarse FROM bar_compaction WHERE old_path=?`, retired).Scan(&replacement); err != nil {
		t.Fatal(err)
	}
	replacementPath := filepath.Join(filepath.Dir(path), filepath.FromSlash(replacement))
	replacementContents, err := os.ReadFile(replacementPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replacementPath, make([]byte, len(replacementContents)), 0600); err != nil {
		t.Fatal(err)
	}
	recovery, err := store.RecoverArchive(ctx)
	if err == nil || recovery.Retired != 0 || recovery.Quarantined != 0 {
		t.Fatalf("must preserve old fragment when replacement was damaged: %+v, %v", recovery, err)
	}
	if _, err := os.Stat(sourcePath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replacementPath, replacementContents, 0600); err != nil {
		t.Fatal(err)
	}
	recovery, err = store.RecoverArchive(ctx)
	if err != nil || recovery.Retired != 1 || recovery.Quarantined != 0 || recovery.Missing != 0 {
		t.Fatalf("recover after manifest switch and before unlink: %+v, %v", recovery, err)
	}
	if _, err := os.Stat(sourcePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retired fragment still exists after recovery: %v", err)
	}
	coarse, err = store.Bars(ctx, id, compactionBucket, from, to)
	if err != nil || len(coarse) != 142 {
		t.Fatalf("could not read replacement after restart: %d, %v", len(coarse), err)
	}
}

func TestArchivePreviewReportsCorruptionAndDoesNotPublish(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "talon.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	listing := market.Listing{AssetKey: "binance:BTC", Ticker: "BTC", Symbol: "BTCUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, start); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveBars(ctx, 1, compactionMinute, compactionMinutes(start, 10)); err != nil {
		t.Fatal(err)
	}
	archiveCompactionInput(t, store, start)
	var fragment string
	if err := store.db.QueryRow(`SELECT path FROM bar_partition`).Scan(&fragment); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(filepath.Dir(path), filepath.FromSlash(fragment)), 30); err != nil {
		t.Fatal(err)
	}
	now := start.AddDate(0, 0, 40)
	preview, err := store.PreviewArchive(ctx, now)
	if err != nil || len(preview.Tiers) != 4 || preview.Tiers[0].Sample == nil || preview.Tiers[0].Sample.State != "unreadable" || preview.Tiers[0].Sample.CandidateRows != 0 {
		t.Fatalf("corrupt Parquet was offered for cleanup: %+v %v", preview, err)
	}
	var manifests int
	if err := store.db.QueryRow(`SELECT count(*) FROM bar_partition`).Scan(&manifests); err != nil || manifests != 1 {
		t.Fatalf("preview changed the original manifest: %d %v", manifests, err)
	}
	store.archiveMu.Lock()
	_, err = store.PreviewArchive(ctx, now)
	store.archiveMu.Unlock()
	if !errors.Is(err, ErrPreviewBusy) {
		t.Fatalf("preview must not block pending archive writer: %v", err)
	}
}

func TestMinuteCompactionLeavesIndependentCoarseHistoryUnchanged(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	listing := market.Listing{AssetKey: "binance:AAA", Ticker: "AAA", Symbol: "AAAUSDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"}
	if err := store.SaveCatalog(ctx, "binance", market.Spot, []market.Listing{listing}, start); err != nil {
		t.Fatal(err)
	}
	id := compactionInstrument(t, store, listing.Symbol)
	minutes := compactionMinutes(start, 720)
	for index := 10; index < len(minutes); index++ {
		minutes[index].QuoteVolume = "1." + strconv.FormatUint(uint64(index)*306793147%1000000007, 10)
	}
	if err := store.SaveBars(ctx, id, compactionMinute, minutes); err != nil {
		t.Fatal(err)
	}
	archiveCompactionInput(t, store, start)
	from := start.UnixMilli()
	first := market.Bar{OpenAt: from, AvailableAt: from + compactionBucket, Open: "10.000", High: "14", Low: "9", Close: "11", BaseVolume: "0.6250", QuoteVolume: "6.8750", Closed: true}
	second := first
	second.OpenAt, second.AvailableAt, second.Close = first.AvailableAt, first.AvailableAt+compactionBucket, "12"
	if err := store.SaveBars(ctx, id, compactionBucket, []market.Bar{first, second}); err != nil {
		t.Fatal(err)
	}
	result, err := store.compactArchive(ctx, start.AddDate(0, 0, 45), func() error { return nil })
	if err != nil || result.RemovedRows != len(minutes)-5 {
		t.Fatalf("compaction: %+v, %v", result, err)
	}
	fine, err := store.Bars(ctx, id, compactionMinute, from, from+2*compactionBucket)
	if err != nil || len(fine) != 5 || fine[0].OpenAt != second.OpenAt {
		t.Fatalf("conflicting aggregate did not protect its input: %v, %v", fine, err)
	}
	coarse, err := store.BarsAsOf(ctx, id, compactionBucket, from, from+2*compactionBucket, second.AvailableAt)
	if err != nil || len(coarse) != 2 || coarse[0] != first || coarse[1] != second {
		t.Fatalf("existing 5-minute time-point data changed: %v, %v", coarse, err)
	}
}

func TestArchiveRetentionCoarseTiersKeepOldProtectedDataAndPublishOnlyCompleteBuckets(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name string
		tier retentionTier
	}{{"5m-to-15m", archiveRetention[1]}, {"15m-to-1h", archiveRetention[2]}, {"1h-to-4h", archiveRetention[3]}} {
		t.Run(test.name, func(t *testing.T) {
			store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			input := test.tier.input
			output := test.tier.output
			rowsPerDay := int(dayMillis / input)
			symbols := []string{"AAA", "BBB", "CCC"}
			for index := 0; index < 5500/rowsPerDay; index++ {
				symbols = append(symbols, "ZZZ"+strconv.Itoa(index))
			}
			listings := make([]market.Listing, 0, len(symbols))
			for _, symbol := range symbols {
				listings = append(listings, market.Listing{AssetKey: "binance:" + symbol, Ticker: symbol, Symbol: symbol + "USDT", Status: "TRADING", Tick: "0.01", Step: "0.001", Multiplier: "1"})
			}
			if err := store.SaveCatalog(ctx, "binance", market.Spot, listings, start); err != nil {
				t.Fatal(err)
			}
			for _, listing := range listings {
				id := compactionInstrument(t, store, listing.Symbol)
				rows := compactionMinutes(start, rowsPerDay)
				for index := range rows {
					rows[index].OpenAt = start.UnixMilli() + int64(index)*input
					rows[index].AvailableAt = rows[index].OpenAt + input
					rows[index].QuoteVolume = "1." + strconv.FormatUint(uint64(index+1)*306793147*uint64(id)%1000000007, 10)
					if index >= int(output/input) {
						rows[index].BaseVolume = "0." + strconv.FormatUint(uint64(index+1)*822604993*uint64(id)%999999937, 10)
					}
				}
				if listing.Ticker == "AAA" {
					rows = rows[:len(rows)-1]
				}
				if err := store.SaveBars(ctx, id, input, rows); err != nil {
					t.Fatal(err)
				}
			}
			watched := compactionInstrument(t, store, "BBBUSDT")
			pinned := compactionInstrument(t, store, "CCCUSDT")
			if _, err := store.db.Exec(`INSERT INTO watch SELECT asset_id,1,1,? FROM instrument WHERE id=?`, start.UnixMilli(), watched); err != nil {
				t.Fatal(err)
			}
			if _, err := store.db.Exec(`INSERT INTO monitor_demand SELECT asset_id,'manual',2,?,0 FROM instrument WHERE id=?`, start.UnixMilli(), pinned); err != nil {
				t.Fatal(err)
			}
			archiveCompactionInput(t, store, start)
			checkSpace := func() error { return nil }
			now := start.AddDate(0, 0, int(test.tier.standardDays)+1)
			result, err := store.compactArchive(ctx, now.Add(-time.Minute), checkSpace)
			if err != nil || result.RemovedRows != 0 {
				t.Fatalf("premature compaction: %+v %v", result, err)
			}
			result, err = store.compactArchive(ctx, now, checkSpace)
			if err != nil || result.SourceInterval != input || result.TargetInterval != output || result.RemovedRows == 0 || result.SavedBytes <= 0 {
				t.Fatalf("tier compaction: %+v %v", result, err)
			}
			status, err := store.LatestArchiveCompaction(ctx, 0)
			if err != nil || status == nil || status.SourceInterval != input || status.TargetInterval != output || status.PendingCleanup {
				t.Fatalf("status: %+v %v", status, err)
			}
			from, to := start.UnixMilli(), start.Add(24*time.Hour).UnixMilli()
			normal := compactionInstrument(t, store, "AAAUSDT")
			coarse, err := store.BarsAsOf(ctx, normal, output, from, to, now.UnixMilli())
			if err != nil || len(coarse) != int(dayMillis/output)-1 || coarse[0].Open != "10" || coarse[0].High != "14" || coarse[0].Low != "9" || coarse[0].Close != "11" || float64(output/input)*0.125 != volumeForTest(t, coarse[0].BaseVolume) {
				t.Fatalf("coarse group aggregates: count=%d %v", len(coarse), err)
			}
			fine, err := store.Bars(ctx, normal, input, from, to)
			if err != nil || len(fine) != int(output/input)-1 || fine[0].OpenAt != to-output {
				t.Fatalf("incomplete collected group was removed: %+v %v", fine, err)
			}
			for _, id := range []int64{watched, pinned} {
				remaining, err := store.Bars(ctx, id, input, from, to)
				keep := id == pinned || test.tier.focusDays > test.tier.standardDays
				if err != nil || keep && len(remaining) != rowsPerDay || !keep && len(remaining) != 0 {
					t.Fatalf("wrong retention for protected instrument %d: %d %v", id, len(remaining), err)
				}
			}
		})
	}
}

func volumeForTest(t *testing.T, text string) float64 {
	t.Helper()
	result, err := strconv.ParseFloat(text, 64)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func compactionInstrument(t *testing.T, store *Store, symbol string) int64 {
	t.Helper()
	var instrument int64
	if err := store.db.QueryRow(`SELECT id FROM instrument WHERE symbol=?`, symbol).Scan(&instrument); err != nil {
		t.Fatal(err)
	}
	return instrument
}

func compactionMinutes(start time.Time, count int) []market.Bar {
	rows := make([]market.Bar, 0, count)
	for index := 0; index < count; index++ {
		open := start.UnixMilli() + int64(index)*compactionMinute
		rows = append(rows, market.Bar{OpenAt: open, AvailableAt: open + compactionMinute, Closed: true, Open: "10", High: "14", Low: "9", Close: "11", BaseVolume: "0.125", QuoteVolume: "1.375"})
	}
	return rows
}

func archiveCompactionInput(t *testing.T, store *Store, start time.Time) {
	t.Helper()
	if count, err := store.archiveBars(context.Background(), start.Add(24*time.Hour), func() error { return nil }); err != nil || count == 0 {
		t.Fatalf("fixture archive: %d, %v", count, err)
	}
}
