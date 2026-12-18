package news

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const binanceAnnouncementURL = "https://www.binance.com/bapi/composite/v1/public/cms/article/list/query?type=1&pageNo=1&pageSize=20"
const binancePageSize = 20
const binanceMaxPages = 20

var announcementCode = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

func binanceCatalogs() map[int]map[string]bool {
	// Listings, exchange news, delistings, maintenance and API changes.
	return map[int]map[string]bool{48: {}, 49: {}, 161: {}, 157: {}, 51: {}}
}

func fetchBinanceAnnouncements(ctx context.Context, client *http.Client, base *url.URL, source Source) (Result, error) {
	// Use the start of this scan as the next watermark. Releases that arrive
	// while later pages are loading must still be in scope on the next scan.
	now := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var result Result
	var articles []Article
	seen := make(map[string]Article)
	remaining := binanceCatalogs()
	etag, modified := source.ETag, source.LastModified
	if source.SuccessAt > 0 && (source.Status != "ready" || now.UnixMilli()-source.SuccessAt > (7*time.Minute).Milliseconds()) {
		// A validator for the first page cannot establish coverage of older pages.
		etag, modified = "", ""
	}
	address := *base
	query := address.Query()
	query.Set("pageSize", strconv.Itoa(binancePageSize))
	for page := 1; page <= binanceMaxPages; page++ {
		query.Set("pageNo", strconv.Itoa(page))
		address.RawQuery = query.Encode()
		metadata, body, err := fetchFeedPage(ctx, client, address.String(), "application/json", etag, modified)
		if page == 1 {
			result = metadata
		} else if metadata.RetryAt.After(result.RetryAt) {
			result.RetryAt = metadata.RetryAt
		}
		if err != nil {
			return result, fmt.Errorf("Binance announcement page %d: %w", page, err)
		}
		if body == nil {
			result.SuccessAt = now.UnixMilli()
			return result, nil
		}
		etag, modified = "", ""
		finished, err := parseBinancePage(body, page, now, source.SuccessAt, remaining, seen, &articles)
		if err != nil {
			return result, fmt.Errorf("Binance announcement page %d: %w", page, err)
		}
		if finished {
			result.Articles = articles
			result.SuccessAt = now.UnixMilli()
			return result, nil
		}
	}
	return result, errors.New("Binance announcement page limit reached before previous watermark")
}

func parseBinancePage(body []byte, page int, now time.Time, watermark int64, remaining map[int]map[string]bool, seen map[string]Article, articles *[]Article) (bool, error) {
	var response struct {
		Code    string `json:"code"`
		Success bool   `json:"success"`
		Data    struct {
			Catalogs []struct {
				ID       int  `json:"catalogId"`
				Total    *int `json:"total"`
				Articles []struct {
					Code        string `json:"code"`
					Title       string `json:"title"`
					ReleaseDate int64  `json:"releaseDate"`
				} `json:"articles"`
			} `json:"catalogs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return false, err
	}
	if !response.Success || response.Code != "000000" {
		return false, errors.New("Binance announcement API did not report success")
	}
	found := make(map[int]bool, len(remaining))
	earliestValid := time.Date(2017, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	latestValid := now.Add(30 * time.Minute).UnixMilli()
	for _, catalog := range response.Data.Catalogs {
		catalogIDs, active := remaining[catalog.ID]
		if !active {
			continue
		}
		count := len(catalog.Articles)
		if found[catalog.ID] || catalog.Articles == nil || count > binancePageSize {
			return false, fmt.Errorf("invalid Binance announcement catalog %d", catalog.ID)
		}
		found[catalog.ID] = true
		lastPage := count < binancePageSize
		if catalog.Total != nil {
			if *catalog.Total < 0 || count != min(binancePageSize, max(0, *catalog.Total-(page-1)*binancePageSize)) {
				return false, fmt.Errorf("inconsistent Binance announcement total for catalog %d", catalog.ID)
			}
			lastPage = page*binancePageSize >= *catalog.Total
		}
		var oldest int64
		ordered := true
		previousCount := len(catalogIDs)
		for _, entry := range catalog.Articles {
			title := strings.Join(strings.Fields(entry.Title), " ")
			if !announcementCode.MatchString(entry.Code) || title == "" || len(title) > 2000 {
				return false, errors.New("invalid Binance announcement entry")
			}
			id := strings.ToLower(entry.Code)
			published := entry.ReleaseDate
			if published < earliestValid || published > latestValid {
				published = 0
			} else {
				if oldest > 0 && published > oldest {
					ordered = false
				}
				oldest = published
			}
			catalogIDs[id] = true
			article := Article{ExternalID: id, Title: title, URL: "https://www.binance.com/en/support/announcement/detail/" + id, PublishedAt: published}
			if previous, exists := seen[id]; exists {
				if previous != article {
					return false, errors.New("conflicting Binance announcement entries")
				}
				continue
			}
			seen[id] = article
			*articles = append(*articles, article)
		}
		if count > 0 && len(catalogIDs) == previousCount {
			return false, fmt.Errorf("Binance announcement pagination did not advance for catalog %d", catalog.ID)
		}
		if lastPage || (ordered && oldest > 0 && oldest < watermark) {
			delete(remaining, catalog.ID)
		}
	}
	for id := range remaining {
		if !found[id] {
			return false, fmt.Errorf("missing Binance announcement catalog %d", id)
		}
	}
	return watermark == 0 || len(remaining) == 0, nil
}
