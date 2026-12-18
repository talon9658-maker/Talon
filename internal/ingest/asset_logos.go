package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"talon/internal/storage"
)

const assetDirectory = "https://www.binance.com/bapi/asset/v2/public/asset/asset/get-all-asset"

type logoCollector struct {
	store     *storage.Store
	assets    fs.FS
	client    *http.Client
	urls      map[string]string
	refreshAt time.Time
	retryAt   time.Time
}

func RunAssetLogos(ctx context.Context, store *storage.Store, assets fs.FS, logger *slog.Logger) {
	collector := logoCollector{store: store, assets: assets, client: &http.Client{
		Timeout:       6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	var checkAt time.Time
	for ctx.Err() == nil {
		if time.Now().After(checkAt) {
			if err := store.CheckLogoCache(ctx); err != nil && ctx.Err() == nil {
				logger.Warn("校验币种图标缓存失败", "error", err)
			}
			checkAt = time.Now().Add(time.Hour)
		}
		delay := 30 * time.Second
		targets, err := store.DueLogos(ctx, time.Now())
		if err == nil && len(targets) > 0 {
			if time.Now().After(collector.refreshAt) {
				if err := collector.directory(ctx); err != nil && ctx.Err() == nil {
					logger.Warn("币种图标目录暂不可用，使用内置图标", "error", err)
				}
			}
			for _, target := range targets {
				if err = collector.sync(ctx, target); err != nil {
					break
				}
			}
			if err == nil {
				delay = time.Second
			}
		}
		if err != nil && ctx.Err() == nil {
			logger.Warn("币种图标同步失败", "error", err)
		}
		if !wait(ctx, delay) {
			return
		}
	}
}

func (c *logoCollector) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.retryAt = time.Now().Add(time.Minute)
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == 429 || resp.StatusCode == 418 || resp.StatusCode == 403 || resp.StatusCode == 451 {
			c.retryAt = time.Now().Add(time.Hour)
		}
		return nil, fmt.Errorf("logo source HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("logo response too large")
	}
	return data, err
}

func (c *logoCollector) directory(ctx context.Context) error {
	c.refreshAt = time.Now().Add(time.Hour)
	raw, err := c.get(ctx, assetDirectory, 8<<20)
	if err != nil {
		return err
	}
	var response struct {
		Data []struct {
			AssetCode string
			LogoURL   string
		}
	}
	if err = json.Unmarshal(raw, &response); err != nil {
		return err
	}
	urls := make(map[string]string)
	for _, row := range response.Data {
		u, err := url.Parse(row.LogoURL)
		if err != nil || u.Scheme != "https" || u.User != nil {
			continue
		}
		switch u.Host {
		case "bin.bnbstatic.com", "public.bnbstatic.com", "static.binance.com", "www.binance.com":
			urls[strings.ToUpper(row.AssetCode)] = u.String()
		}
	}
	if len(urls) == 0 {
		return errors.New("empty Binance logo directory")
	}
	c.urls = urls
	return nil
}

func (c *logoCollector) sync(ctx context.Context, target storage.LogoTarget) error {
	now := time.Now()
	address := c.urls[strings.ToUpper(target.Ticker)]
	if address != "" && now.After(c.retryAt) {
		if !wait(ctx, 250*time.Millisecond) {
			return ctx.Err()
		}
		raw, err := c.get(ctx, address, 512<<10)
		if err == nil && validLogo(raw) {
			return c.store.SaveLogo(ctx, target, "binance", address, raw, now)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if target.Source != "binance" {
		for _, source := range []string{"web3icons", "cryptocurrency-icons"} {
			path := "asset-logos/" + source + "-" + strings.ToLower(target.Ticker) + ".png"
			if !fs.ValidPath(path) {
				continue
			}
			data, err := fs.ReadFile(c.assets, path)
			if err == nil {
				return c.store.SaveLogo(ctx, target, source, "/"+path, data, now)
			}
		}
	}
	return c.store.RetryLogo(ctx, target.ID, now.Add(time.Hour))
}

func validLogo(data []byte) bool {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 1024 || cfg.Height > 1024 {
		return false
	}
	_, err = png.Decode(bytes.NewReader(data))
	return err == nil
}
