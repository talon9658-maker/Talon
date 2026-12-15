package binance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"talon/internal/market"
)

type Endpoint struct {
	REST     string
	Stream   string
	Combined string
}

func PublicEndpoint(kind market.Kind) Endpoint {
	if kind == market.Perpetual {
		return Endpoint{"https://fapi.binance.com/fapi/v1", "wss://fstream.binance.com/market/ws/!ticker@arr", "wss://fstream.binance.com/market/stream"}
	}
	return Endpoint{"https://data-api.binance.vision/api/v3", "wss://data-stream.binance.vision/ws/!miniTicker@arr", "wss://data-stream.binance.vision/stream"}
}

type Catalog struct {
	Listings []market.Listing
	Excluded map[string]string
	Pending  map[string]string
}

type Client struct {
	HTTP     *http.Client
	Endpoint Endpoint
}

type HTTPError struct {
	Status  int
	RetryAt time.Time
}

func (failure *HTTPError) Error() string { return fmt.Sprintf("Binance HTTP %d", failure.Status) }

func (client Client) get(ctx context.Context, path string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, client.Endpoint.REST+path, nil)
	if err != nil {
		return err
	}
	response, err := client.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return responseError(response)
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 16<<20))
	if err := decoder.Decode(result); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("unexpected Binance response trailer")
	}
	return nil
}

func responseError(response *http.Response) error {
	failure := &HTTPError{Status: response.StatusCode}
	if seconds, err := time.ParseDuration(response.Header.Get("Retry-After") + "s"); err == nil && seconds > 0 {
		failure.RetryAt = time.Now().Add(seconds)
	} else if date, err := http.ParseTime(response.Header.Get("Retry-After")); err == nil {
		failure.RetryAt = date
	}
	return failure
}

type symbol struct {
	Symbol      string `json:"symbol"`
	Base        string `json:"baseAsset"`
	Quote       string `json:"quoteAsset"`
	Margin      string `json:"marginAsset"`
	Contract    string `json:"contractType"`
	Status      string `json:"status"`
	SpotAllowed *bool  `json:"isSpotTradingAllowed"`
	Filters     []struct {
		Type string `json:"filterType"`
		Tick string `json:"tickSize"`
		Step string `json:"stepSize"`
	} `json:"filters"`
}

var (
	stablecoins = map[string]bool{"USDC": true, "FDUSD": true, "TUSD": true, "USDP": true, "DAI": true, "BUSD": true, "USDS": true, "USDE": true, "USD1": true, "PYUSD": true, "USDT": true}
	leveraged   = regexp.MustCompile(`^(BTC|ETH|BNB|XRP|ADA|DOT|LINK|TRX|EOS|LTC|XLM|SUSHI|UNI|XTZ|YFI|FIL|AAVE|BCH|SXP|1INCH)(UP|DOWN|BULL|BEAR)$`)
	bundled     = regexp.MustCompile(`^[1-9][0-9]{2,}[A-Z]`)
	token       = regexp.MustCompile(`^[\p{L}\p{N}]{1,48}$`)
	decimal     = regexp.MustCompile(`^[0-9]{1,24}(\.[0-9]{1,24})?$`)
)

func (client Client) Catalog(ctx context.Context, kind market.Kind) (Catalog, error) {
	var payload struct {
		Symbols []symbol `json:"symbols"`
	}
	path := "/exchangeInfo"
	if kind == market.Spot {
		path += "?showPermissionSets=false"
	}
	if err := client.get(ctx, path, &payload); err != nil {
		return Catalog{}, err
	}
	return normalize(payload.Symbols, kind)
}

func normalize(symbols []symbol, kind market.Kind) (Catalog, error) {
	if len(symbols) == 0 {
		return Catalog{}, errors.New("Binance returned an empty exchangeInfo directory")
	}
	catalog := Catalog{Excluded: map[string]string{}, Pending: map[string]string{}}
	seen := make(map[string]bool, len(symbols))
	for _, item := range symbols {
		if item.Symbol == "" || seen[item.Symbol] {
			return Catalog{}, fmt.Errorf("invalid or duplicate Binance symbol %q", item.Symbol)
		}
		seen[item.Symbol] = true
		switch {
		case item.Quote != "USDT":
			catalog.Excluded[item.Symbol] = "quote_not_usdt"
		case kind == market.Perpetual && (item.Contract != "PERPETUAL" || item.Margin != "USDT"):
			catalog.Excluded[item.Symbol] = "not_linear_usdt_perpetual"
		case stablecoins[item.Base]:
			catalog.Excluded[item.Symbol] = "stablecoin_pair"
		case kind == market.Spot && leveraged.MatchString(item.Base):
			catalog.Excluded[item.Symbol] = "leveraged_token"
		case kind == market.Perpetual && bundled.MatchString(item.Base):
			catalog.Pending[item.Symbol] = "unverified_contract_multiplier"
		case !token.MatchString(item.Base) || item.Symbol != item.Base+item.Quote:
			catalog.Pending[item.Symbol] = "unverified_asset_mapping"
		default:
			listing := market.Listing{AssetKey: "binance:" + item.Base, Ticker: item.Base, Symbol: item.Symbol, Status: listingStatus(item.Status), Multiplier: "1"}
			for _, filter := range item.Filters {
				if filter.Type == "PRICE_FILTER" {
					listing.Tick = positiveDecimal(filter.Tick)
				}
				if filter.Type == "LOT_SIZE" {
					listing.Step = positiveDecimal(filter.Step)
				}
			}
			if kind == market.Spot && item.SpotAllowed != nil && !*item.SpotAllowed && listing.Status == "TRADING" {
				listing.Status = "HALTED"
			}
			if listing.Tick == "" || listing.Step == "" {
				catalog.Pending[item.Symbol] = "invalid_trading_filters"
				continue
			}
			catalog.Listings = append(catalog.Listings, listing)
		}
	}
	if len(catalog.Listings) == 0 {
		return catalog, errors.New("Binance directory has no eligible markets")
	}
	return catalog, nil
}

func positiveDecimal(value string) string {
	if !decimal.MatchString(value) || strings.Trim(value, "0.") == "" {
		return ""
	}
	return normalizeDecimal(value)
}

func normalizeDecimal(value string) string {
	integer, fraction, _ := strings.Cut(value, ".")
	integer = strings.TrimLeft(integer, "0")
	if integer == "" {
		integer = "0"
	}
	fraction = strings.TrimRight(fraction, "0")
	if fraction != "" {
		return integer + "." + fraction
	}
	return integer
}

func listingStatus(value string) string {
	switch value {
	case "TRADING":
		return "TRADING"
	case "PENDING_TRADING", "PRE_TRADING":
		return "PENDING"
	case "HALT", "BREAK", "AUCTION_MATCH", "PRE_SETTLE":
		return "HALTED"
	case "DELIVERING", "SETTLING":
		return "DELISTING"
	case "DELISTED", "DELIVERED", "CLOSE":
		return "DELISTED"
	default:
		return "UNKNOWN"
	}
}
