package binance

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"talon/internal/market"
)

var ErrTradeArchiveMissing = errors.New("trade archive missing")
var ErrTradeArchiveInvalid = errors.New("trade archive validation failed")

// TradeArchive streams one verified UTC day without retaining the original trades.
type TradeArchive struct {
	HTTP      *http.Client
	BaseURL   string
	TempDir   string
	CheckSize func(context.Context, int64) error
}

func (archive TradeArchive) Read(ctx context.Context, symbol string, day time.Time, replay func() error, receive func(market.Trade) error) error {
	if !token.MatchString(symbol) {
		return ErrTradeArchiveInvalid
	}
	name := symbol + "-aggTrades-" + day.UTC().Format(time.DateOnly)
	base := archive.BaseURL
	if base == "" {
		base = "https://data.binance.vision"
	}
	address := base + "/data/spot/daily/aggTrades/" + symbol + "/" + name + ".zip"
	checksum, err := archive.get(ctx, address+".CHECKSUM")
	if err != nil {
		return err
	}
	contents, err := io.ReadAll(io.LimitReader(checksum, 512))
	checksum.Close()
	if err != nil {
		return err
	}
	fields := strings.Fields(string(contents))
	if len(fields) != 2 || fields[1] != name+".zip" {
		return ErrTradeArchiveInvalid
	}
	digest, err := hex.DecodeString(fields[0])
	if err != nil || len(digest) != sha256.Size {
		return ErrTradeArchiveInvalid
	}
	response, err := archive.request(ctx, address)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	const limit = 2 << 30
	if response.ContentLength > limit {
		return ErrTradeArchiveInvalid
	}
	if archive.CheckSize != nil {
		size := response.ContentLength
		if size < 0 {
			size = limit
		}
		if err := archive.CheckSize(ctx, size); err != nil {
			return err
		}
	}
	file, err := os.CreateTemp(archive.TempDir, "talon-aggtrades-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, limit+1))
	if err != nil {
		return err
	}
	if size > limit || !strings.EqualFold(fields[0], hex.EncodeToString(hash.Sum(nil))) {
		return ErrTradeArchiveInvalid
	}
	data, err := zip.NewReader(file, size)
	if err != nil || len(data.File) != 1 || data.File[0].Name != name+".csv" || data.File[0].UncompressedSize64 > 8<<30 {
		return ErrTradeArchiveInvalid
	}
	if err := replay(); err != nil {
		return err
	}
	csvFile, err := data.File[0].Open()
	if err != nil {
		return ErrTradeArchiveInvalid
	}
	defer csvFile.Close()
	return readSpotTradeCSV(ctx, csvFile, symbol, day, receive)
}

func (archive TradeArchive) get(ctx context.Context, address string) (io.ReadCloser, error) {
	response, err := archive.request(ctx, address)
	if err != nil {
		return nil, err
	}
	return response.Body, nil
}

func (archive TradeArchive) request(ctx context.Context, address string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	response, err := archive.HTTP.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusOK {
		return response, nil
	}
	response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, ErrTradeArchiveMissing
	}
	return nil, fmt.Errorf("trade archive HTTP %d", response.StatusCode)
}

func readSpotTradeCSV(ctx context.Context, source io.Reader, symbol string, day time.Time, receive func(market.Trade) error) error {
	reader := csv.NewReader(source)
	reader.FieldsPerRecord, reader.ReuseRecord = 8, true
	from, to := day.UnixMilli(), day.Add(24*time.Hour).UnixMilli()
	var lastID, lastAt int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		columns, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ErrTradeArchiveInvalid
		}
		if lastID == 0 && columns[0] == "agg_trade_id" {
			continue
		}
		id, idErr := strconv.ParseInt(columns[0], 10, 64)
		at, atErr := strconv.ParseInt(columns[5], 10, 64)
		maker, makerErr := strconv.ParseBool(columns[6])
		if at >= 1_000_000_000_000_000 {
			at /= 1000
		}
		if idErr != nil || atErr != nil || makerErr != nil || id <= lastID || at < from || at >= to || at < lastAt {
			return ErrTradeArchiveInvalid
		}
		if err := receive(market.Trade{Symbol: symbol, ID: id, ObservedAt: at, Price: columns[1], Quantity: columns[2], BuyerMaker: maker}); err != nil {
			return err
		}
		lastID, lastAt = id, at
	}
	if lastID == 0 {
		return ErrTradeArchiveMissing
	}
	return nil
}
