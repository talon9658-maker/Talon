package market

type Kind string

const (
	Spot      Kind = "SPOT"
	Perpetual Kind = "USDT_PERP"
)

type Listing struct {
	AssetKey   string
	Ticker     string
	Symbol     string
	Status     string
	Tick       string
	Step       string
	Multiplier string
}

type Asset struct {
	LogoSHA256    string `json:"logo_sha256,omitempty"`
	ID            string `json:"id"`
	Key           string `json:"asset_key"`
	Ticker        string `json:"ticker"`
	Watched       bool   `json:"watched"`
	WatchRevision int    `json:"watch_revision"`
}

type Instrument struct {
	LogoSHA256    string `json:"logo_sha256,omitempty"`
	ID            string `json:"id"`
	AssetID       string `json:"asset_id"`
	Kind          Kind   `json:"kind"`
	Symbol        string `json:"symbol"`
	Ticker        string `json:"ticker"`
	Status        string `json:"status"`
	Tick          string `json:"tick"`
	Step          string `json:"step"`
	Multiplier    string `json:"multiplier"`
	RuleVersion   int    `json:"rule_version"`
	Watched       bool   `json:"watched"`
	WatchRevision int    `json:"watch_revision"`
}

type Watch struct {
	Watched  bool `json:"watched"`
	Revision int  `json:"revision"`
}
