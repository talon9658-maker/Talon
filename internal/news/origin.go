package news

import (
	"net/url"
	"strings"
)

func PrimaryPublisher(source, address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" && parsed.Port() != "443" {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	switch source {
	case "fed":
		if host == "federalreserve.gov" || host == "www.federalreserve.gov" {
			return "federal_reserve"
		}
	case "sec":
		if host == "sec.gov" || host == "www.sec.gov" {
			return "sec"
		}
	case "un":
		if host == "news.un.org" || host == "www.un.org" || host == "un.org" {
			return "un"
		}
	case "cisa":
		if host == "cisa.gov" || host == "www.cisa.gov" {
			return "cisa"
		}
	case "binance":
		if host == "www.binance.com" || host == "binance.com" {
			return "binance"
		}
	}
	return ""
}
