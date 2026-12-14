package news

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

const FOMCURL = "https://www.federalreserve.gov/monetarypolicy/fomccalendars.htm"

type CalendarEntry struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Category    string `json:"category"`
	Source      string `json:"source"`
	URL         string `json:"url"`
	TimeZone    string `json:"time_zone"`
	LocalDate   string `json:"local_date"`
	ScheduledAt int64  `json:"scheduled_at"`
	Prior       string `json:"prior"`
	Forecast    string `json:"forecast"`
	Actual      string `json:"actual"`
	Importance  int    `json:"importance"`
	AssetID     string `json:"asset_id"`
	Cancelled   bool   `json:"cancelled"`
}

var calendarKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)
var allowedCategory = map[string]bool{"macro": true, "regulation": true, "world": true, "exchange": true, "security": true, "project": true}

func ValidCategory(category string) bool { return allowedCategory[category] }

func LocalSchedule(date, clock, zone string) (int64, error) {
	if zone == "" || zone == "Local" {
		return 0, errors.New("需要 IANA 时区")
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return 0, errors.New("无效的 IANA 时区")
	}
	if clock == "" {
		return 0, nil
	}
	const layout = "2006-01-02 15:04"
	local := date + " " + clock
	stamp, err := time.ParseInLocation(layout, local, location)
	if err != nil || stamp.Format(layout) != local {
		return 0, errors.New("本地时间无效或落在夏令时跳过区间")
	}
	for offset := -3 * time.Hour; offset <= 3*time.Hour; offset += 15 * time.Minute {
		if offset != 0 && stamp.Add(offset).In(location).Format(layout) == local {
			return 0, errors.New("该本地时间在夏令时切换日重复，请选择无歧义时间")
		}
	}
	return stamp.UnixMilli(), nil
}

func (entry CalendarEntry) Validate() error {
	if !calendarKey.MatchString(entry.Key) || strings.TrimSpace(entry.Title) == "" || len(entry.Title) > 256 || !ValidCategory(entry.Category) || entry.Importance < 1 || entry.Importance > 3 {
		return errors.New("无效的日历标识、标题、分类或重要度")
	}
	if entry.Source != "manual" && entry.Source != "fomc" {
		return errors.New("无效的日历来源")
	}
	if len(entry.Prior) > 80 || len(entry.Forecast) > 80 || len(entry.Actual) > 80 {
		return errors.New("指标值过长")
	}
	if entry.URL != "" {
		address, err := url.Parse(entry.URL)
		if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil || len(entry.URL) > 1500 {
			return errors.New("来源应为 HTTPS 链接")
		}
	}
	location, err := time.LoadLocation(entry.TimeZone)
	if err != nil || entry.TimeZone == "" || entry.TimeZone == "Local" {
		return errors.New("需要有效的 IANA 时区，例如 America/New_York")
	}
	day, err := time.Parse("2006-01-02", entry.LocalDate)
	if err != nil || day.Year() < 2000 || day.Year() > 2100 {
		return errors.New("需要有效的本地日期")
	}
	if entry.ScheduledAt < 0 || entry.ScheduledAt > 4133980799999 || entry.ScheduledAt != 0 && time.UnixMilli(entry.ScheduledAt).In(location).Format("2006-01-02") != entry.LocalDate {
		return errors.New("计划时间与来源地区日期不一致")
	}
	if entry.AssetID != "" {
		id, err := strconv.ParseInt(entry.AssetID, 10, 64)
		if err != nil || id <= 0 {
			return errors.New("资产标识无效")
		}
	}
	return nil
}

func FetchFOMC(ctx context.Context, source Source) ([]CalendarEntry, Result, error) {
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, FOMCURL, nil)
	if err != nil {
		return nil, Result{}, err
	}
	request.Header.Set("User-Agent", "TALON/0.3 local calendar reader")
	if source.ETag != "" {
		request.Header.Set("If-None-Match", source.ETag)
	}
	if source.LastModified != "" {
		request.Header.Set("If-Modified-Since", source.LastModified)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, Result{}, err
	}
	defer response.Body.Close()
	result := Result{ETag: response.Header.Get("ETag"), LastModified: response.Header.Get("Last-Modified"), RetryAt: retryAfter(response.Header.Get("Retry-After"), time.Now())}
	if response.StatusCode == http.StatusNotModified {
		return nil, Result{ETag: source.ETag, LastModified: source.LastModified, RetryAt: result.RetryAt}, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, result, fmt.Errorf("calendar HTTP %d", response.StatusCode)
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, result, err
	}
	if len(body) > limit {
		return nil, result, errors.New("calendar page too large")
	}
	entries, err := ParseFOMC(string(body), time.Now())
	return entries, result, err
}

var yearHeader = regexp.MustCompile(`(?i)>\s*(20\d\d)\s+FOMC Meetings\s*<`)
var fomcRow = regexp.MustCompile(`(?is)class="[^"<>]*\bfomc-meeting__month\b[^"<>]*">\s*<strong>\s*([a-z]+(?:\s*/\s*[a-z]+)?)\s*</strong>\s*</div>\s*<div\s+class="[^"<>]*\bfomc-meeting__date\b[^"<>]*">\s*([0-9]{1,2})(?:\s*[-–]\s*([0-9]{1,2}))?\s*\*?\s*</div>`)

func ParseFOMC(page string, now time.Time) ([]CalendarEntry, error) {
	headers := yearHeader.FindAllStringSubmatchIndex(page, -1)
	result := make([]CalendarEntry, 0)
	currentYear := now.UTC().Year()
	seen := map[string]bool{}
	for index, header := range headers {
		year, _ := strconv.Atoi(page[header[2]:header[3]])
		if year < currentYear || year > currentYear+2 {
			continue
		}
		end := len(page)
		if index+1 < len(headers) {
			end = headers[index+1][0]
		}
		match := fomcRow.FindAllStringSubmatch(page[header[1]:end], -1)
		monthOccurrences := map[time.Month]int{}
		for _, row := range match {
			months := strings.Split(row[1], "/")
			if len(months) > 1 && row[3] == "" {
				continue
			}
			monthName := strings.TrimSpace(months[len(months)-1])
			month, err := time.Parse("January", monthName)
			if err != nil {
				month, err = time.Parse("Jan", monthName)
			}
			if err != nil {
				continue
			}
			dayText := row[2]
			if row[3] != "" {
				dayText = row[3]
			}
			day, _ := strconv.Atoi(dayText)
			date := time.Date(year, month.Month(), day, 0, 0, 0, 0, time.UTC)
			if date.Day() != day || date.Month() != month.Month() {
				continue
			}
			monthOccurrences[month.Month()]++
			key := fmt.Sprintf("fomc-%d-%02d-%d", year, month.Month(), monthOccurrences[month.Month()])
			if seen[key] {
				continue
			}
			seen[key] = true
			result = append(result, CalendarEntry{Key: key, Title: "FOMC 会议结束日", Category: "macro", Source: "fomc", URL: FOMCURL, TimeZone: "America/New_York", LocalDate: date.Format("2006-01-02"), Importance: 3})
		}
	}
	if len(result) == 0 {
		return nil, errors.New("no recognized FOMC calendar dates")
	}
	return result, nil
}
