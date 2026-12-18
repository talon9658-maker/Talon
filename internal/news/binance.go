package news

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

const binanceAnnouncementURL = "https://www.binance.com/bapi/composite/v1/public/cms/article/list/query?type=1&pageNo=1&pageSize=20"

var announcementCode = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

func parseBinanceAnnouncements(body []byte, now time.Time) ([]Article, error) {
	var response struct {
		Code    string `json:"code"`
		Success bool   `json:"success"`
		Data    struct {
			Catalogs []struct {
				ID       int `json:"catalogId"`
				Articles []struct {
					Code        string `json:"code"`
					Title       string `json:"title"`
					ReleaseDate int64  `json:"releaseDate"`
				} `json:"articles"`
			} `json:"catalogs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	if !response.Success || response.Code != "000000" {
		return nil, errors.New("Binance announcement API did not report success")
	}
	// Listings, exchange news, delistings, maintenance and API changes.
	remaining := map[int]bool{48: true, 49: true, 161: true, 157: true, 51: true}
	seen := make(map[string]Article)
	articles := make([]Article, 0, 100)
	for _, catalog := range response.Data.Catalogs {
		if !remaining[catalog.ID] {
			continue
		}
		if catalog.Articles == nil || len(catalog.Articles) > 20 {
			return nil, errors.New("invalid Binance announcement catalog")
		}
		delete(remaining, catalog.ID)
		for _, entry := range catalog.Articles {
			title := strings.Join(strings.Fields(entry.Title), " ")
			if !announcementCode.MatchString(entry.Code) || title == "" || len(title) > 2000 {
				return nil, errors.New("invalid Binance announcement entry")
			}
			id := strings.ToLower(entry.Code)
			published := entry.ReleaseDate
			if published < time.Date(2017, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli() || published > now.Add(30*time.Minute).UnixMilli() {
				published = 0
			}
			article := Article{ExternalID: id, Title: title, URL: "https://www.binance.com/en/support/announcement/detail/" + id, PublishedAt: published}
			if previous, exists := seen[id]; exists {
				if previous != article {
					return nil, errors.New("conflicting Binance announcement entries")
				}
				continue
			}
			seen[id] = article
			articles = append(articles, article)
		}
	}
	if len(remaining) != 0 {
		return nil, errors.New("incomplete Binance announcement catalogs")
	}
	return articles, nil
}
