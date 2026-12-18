package news

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

type Assessment struct {
	Credibility int    `json:"credibility"`
	Importance  *int   `json:"importance"`
	Scope       string `json:"scope"`
	Direction   string `json:"direction"`
	Reason      string `json:"reason"`
	Version     int    `json:"version"`
}

var bitcoin = regexp.MustCompile(`(?i)(\bbitcoin\b|\bBTC/USDT\b|\bBTCUSDT\b|比特币)`)
var ethereum = regexp.MustCompile(`(?i)(\bethereum\b|\bETH/USDT\b|\bETHUSDT\b|以太坊)`)
var globalMacro = regexp.MustCompile(`(?i)\b(federal open market committee|fomc|federal funds rate|consumer price index|employment situation)\b`)
var material = regexp.MustCompile(`(?i)\b(approv\w+|reject\w+|delist\w+|interest rate|federal funds rate|consumer price index|exploit\w+|breach\w+|vulnerabilit\w+)\b`)
var pairToken = regexp.MustCompile(`^[\p{L}\p{N}]{1,44}USDT$`)

func ExplicitPairs(title string) []string {
	var pairs []string
	for word := range strings.FieldsSeq(strings.ToUpper(title)) {
		symbol := strings.ReplaceAll(strings.Trim(word, "()[]:,.?!\"'"), "/", "")
		if pairToken.MatchString(symbol) && !slices.Contains(pairs, symbol) {
			pairs = append(pairs, symbol)
			if len(pairs) == 12 {
				break
			}
		}
	}
	for index, matches := range []bool{bitcoin.MatchString(title), ethereum.MatchString(title)} {
		symbol := [...]string{"BTCUSDT", "ETHUSDT"}[index]
		if matches && !slices.Contains(pairs, symbol) {
			pairs = append(pairs, symbol)
		}
	}
	return pairs
}

func OfficialPolicy(source, category string) bool {
	return source == "fed" && category == "macro" || source == "sec" && category == "regulation"
}

func MatchesAsset(title, ticker, symbol string) bool {
	if symbol != "" {
		full := strings.ToUpper(title)
		for word := range strings.FieldsSeq(full) {
			if strings.Trim(word, "()[]:,.?!\"'") == symbol || strings.ReplaceAll(strings.Trim(word, "()[]:,.?!\"'"), "/", "") == symbol {
				return true
			}
		}
	}
	switch ticker {
	case "BTC":
		return bitcoin.MatchString(title)
	case "ETH":
		return ethereum.MatchString(title)
	default:
		return false
	}
}

func Assess(source, category, title string, published, asOf int64) Assessment {
	return AssessWithAssetMatch(source, category, title, published, asOf, false)
}

func AssessWithAssetMatch(source, category, title string, published, asOf int64, explicitMarketMatch bool) Assessment {
	result := Assessment{Credibility: 20, Scope: "unknown", Direction: "unknown", Version: 1, Reason: "未建立市场相关性"}
	if slices.Contains([]string{"fed", "sec", "un", "cisa", "binance"}, source) {
		result.Credibility = 90
	}
	scope := 0
	if globalMacro.MatchString(title) && category == "macro" {
		scope = 30
		result.Scope = "market"
	}
	if scope == 0 && (explicitMarketMatch || bitcoin.MatchString(title) || ethereum.MatchString(title)) {
		scope = 10
		result.Scope = "asset"
	}
	if scope == 0 {
		return result
	}
	if published <= 0 || published > asOf {
		result.Reason = "缺少该时点有效的发布时间"
		return result
	}
	theme := 25
	if material.MatchString(title) || scope == 30 {
		theme = 40
	}
	timing := 5
	if asOf-published <= int64(24*time.Hour/time.Millisecond) {
		timing = 30
	}
	value := scope + theme + timing
	result.Importance = &value
	result.Reason = "依据标题主题、作用范围及发布时间评估"
	return result
}
