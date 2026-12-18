package news

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Source struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	URL          string `json:"url"`
	ETag         string `json:"-"`
	LastModified string `json:"-"`
	Status       string `json:"status"`
	CheckedAt    int64  `json:"checked_at"`
	SuccessAt    int64  `json:"success_at"`
	NextAt       int64  `json:"next_at"`
	Error        string `json:"error,omitempty"`
}

func Sources() []Source {
	return []Source{
		{Key: "fed", Name: "美联储", Category: "macro", URL: "https://www.federalreserve.gov/feeds/press_all.xml"},
		{Key: "sec", Name: "美国证券交易委员会", Category: "regulation", URL: "https://www.sec.gov/news/pressreleases.rss"},
		{Key: "un", Name: "联合国新闻", Category: "world", URL: "https://news.un.org/feed/subscribe/en/news/all/rss.xml"},
		{Key: "cisa", Name: "美国网络安全和基础设施安全局", Category: "security", URL: "https://www.cisa.gov/cybersecurity-advisories/all.xml"},
		{Key: "binance", Name: "Binance 官方公告", Category: "exchange", URL: binanceAnnouncementURL},
	}
}

type Article struct {
	ExternalID  string
	Title       string
	URL         string
	PublishedAt int64
}

type Result struct {
	Articles           []Article
	ETag, LastModified string
	RetryAt            time.Time
	SuccessAt          int64
}

func Fetch(ctx context.Context, transport http.RoundTripper, source Source) (Result, error) {
	base, err := url.Parse(source.URL)
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return Result{}, errors.New("invalid HTTPS source")
	}
	client := &http.Client{Timeout: 12 * time.Second, Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != base.Host || req.URL.User != nil || len(via) > 3 {
			return errors.New("feed redirect leaves approved origin")
		}
		return nil
	}}
	if source.Key == "binance" {
		return fetchBinanceAnnouncements(ctx, client, base, source)
	}
	result, body, err := fetchFeedPage(ctx, client, base.String(), "application/rss+xml, application/atom+xml, application/xml, text/xml", source.ETag, source.LastModified)
	if err == nil && body != nil {
		result.Articles, err = Parse(body, base, time.Now())
	}
	return result, err
}

func fetchFeedPage(ctx context.Context, client *http.Client, address, accept, etag, lastModified string) (Result, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Result{}, nil, err
	}
	request.Header.Set("User-Agent", "TALON/0.3 local news reader")
	request.Header.Set("Accept", accept)
	if etag != "" {
		request.Header.Set("If-None-Match", etag)
	}
	if lastModified != "" {
		request.Header.Set("If-Modified-Since", lastModified)
	}
	response, err := client.Do(request)
	if err != nil {
		return Result{}, nil, err
	}
	defer response.Body.Close()
	result := Result{ETag: response.Header.Get("ETag"), LastModified: response.Header.Get("Last-Modified"), RetryAt: retryAfter(response.Header.Get("Retry-After"), time.Now())}
	if response.StatusCode == http.StatusNotModified {
		if etag == "" && lastModified == "" {
			return result, nil, errors.New("unexpected feed HTTP 304")
		}
		if result.ETag == "" {
			result.ETag = etag
		}
		if result.LastModified == "" {
			result.LastModified = lastModified
		}
		return result, nil, nil
	}
	if response.StatusCode != http.StatusOK {
		return result, nil, fmt.Errorf("feed HTTP %d", response.StatusCode)
	}
	const maxFeed = 2 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxFeed+1))
	if err != nil {
		return result, nil, err
	}
	if len(body) > maxFeed {
		return result, nil, errors.New("feed response exceeds 2 MiB")
	}
	return result, body, nil
}

func retryAfter(value string, now time.Time) time.Time {
	if duration, err := time.ParseDuration(value + "s"); err == nil && duration >= 0 {
		return now.Add(duration)
	}
	date, _ := http.ParseTime(value)
	return date
}

type feedEntry struct {
	ID        string `xml:"id"`
	GUID      string `xml:"guid"`
	Title     string `xml:"title"`
	Published string `xml:"published"`
	Updated   string `xml:"updated"`
	Date      string `xml:"pubDate"`
	Links     []struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
		Text string `xml:",chardata"`
	} `xml:"link"`
}

func Parse(body []byte, base *url.URL, now time.Time) ([]Article, error) {
	var feed struct {
		XMLName xml.Name
		Channel *struct {
			Items []feedEntry `xml:"item"`
		} `xml:"channel"`
		Entries []feedEntry `xml:"entry"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}
	entries := feed.Entries
	switch feed.XMLName.Local {
	case "rss":
		if feed.Channel == nil {
			return nil, errors.New("RSS channel missing")
		}
		entries = feed.Channel.Items
	case "feed":
	default:
		return nil, errors.New("expected RSS or Atom")
	}
	articles := make([]Article, 0, min(len(entries), 100))
	seen := map[string]bool{}
	for _, entry := range entries {
		if len(articles) == 100 {
			break
		}
		title := strings.Join(strings.Fields(entry.Title), " ")
		if title == "" || len(title) > 2000 {
			continue
		}
		var address string
		for _, link := range entry.Links {
			if link.Rel != "" && link.Rel != "alternate" {
				continue
			}
			value := link.Href
			if value == "" {
				value = link.Text
			}
			address = CanonicalURL(base, strings.TrimSpace(value))
			if address != "" {
				break
			}
		}
		if address == "" {
			continue
		}
		id := strings.TrimSpace(entry.GUID)
		if id == "" {
			id = strings.TrimSpace(entry.ID)
		}
		if id == "" || len(id) > 2048 {
			id = address
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		date := parseDate(entry.Published, entry.Date, entry.Updated)
		if date > now.Add(30*time.Minute).UnixMilli() {
			date = 0
		}
		articles = append(articles, Article{ExternalID: id, Title: title, URL: address, PublishedAt: date})
	}
	if len(entries) > 0 && len(articles) == 0 {
		return nil, errors.New("no usable entries in feed")
	}
	return articles, nil
}

func CanonicalURL(base *url.URL, raw string) string {
	if raw == "" || len(raw) > 2048 {
		return ""
	}
	address, err := base.Parse(raw)
	if err != nil || address.Host == "" || address.User != nil || (address.Scheme != "http" && address.Scheme != "https") {
		return ""
	}
	address.Host = strings.ToLower(address.Host)
	address.Fragment = ""
	query := address.Query()
	for key := range query {
		if strings.HasPrefix(strings.ToLower(key), "utm_") || key == "fbclid" || key == "gclid" {
			query.Del(key)
		}
	}
	address.RawQuery = query.Encode()
	return address.String()
}

func parseDate(values ...string) int64 {
	for _, value := range values {
		value = strings.TrimSpace(value)
		for _, layout := range []string{time.RFC3339, time.RFC1123Z, time.RFC822Z, time.RFC850, time.RFC1123, time.RFC822, "Mon, 2 Jan 2006 15:04:05 -0700", "02 Jan 2006 15:04:05 -0700"} {
			stamp, err := time.Parse(layout, value)
			if err != nil {
				continue
			}
			zone, offset := stamp.Zone()
			if offset == 0 && zone != "UTC" && zone != "GMT" && zone != "" && zone != "Z" {
				continue
			}
			if stamp.UnixMilli() > 0 {
				return stamp.UnixMilli()
			}
		}
	}
	return 0
}
