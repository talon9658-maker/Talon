package strategy

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
)

type Truth string

const (
	True    Truth = "TRUE"
	False   Truth = "FALSE"
	Unknown Truth = "UNKNOWN"
)

type Node struct {
	Op        string `json:"op,omitempty"`
	Children  []Node `json:"children,omitempty"`
	Minimum   int    `json:"minimum,omitempty"`
	Indicator string `json:"indicator,omitempty"`
	Market    string `json:"market,omitempty"`
	Window    string `json:"window,omitempty"`
	Unit      string `json:"unit,omitempty"`
	Compare   string `json:"cmp,omitempty"`
	Value     string `json:"value,omitempty"`
}

type Tree struct {
	Schema         int      `json:"schema"`
	Scope          string   `json:"scope"`
	Clock          string   `json:"clock"`
	Mode           string   `json:"mode"`
	SampleGroup    string   `json:"sample_group,omitempty"`
	ConfirmWindows int      `json:"confirm_windows"`
	InstrumentIDs  []string `json:"instrument_ids,omitempty"`
	Root           Node     `json:"root"`
	Final          *Node    `json:"final,omitempty"`
	Escalation     *Node    `json:"escalation,omitempty"`
}

type Observation struct {
	Value        string   `json:"value"`
	Exact        string   `json:"exact,omitempty"`
	ObservedAt   int64    `json:"observed_at"`
	AvailableAt  int64    `json:"available_at"`
	Reason       string   `json:"reason,omitempty"`
	NewsEventIDs []string `json:"news_event_ids,omitempty"`
	Reference    string   `json:"reference,omitempty"`
}

type Evidence struct {
	Truth       Truth        `json:"truth"`
	Node        string       `json:"node"`
	Observation *Observation `json:"observation,omitempty"`
	Children    []Evidence   `json:"children,omitempty"`
}

type Signature struct {
	Unit    string   `json:"unit"`
	Windows []string `json:"windows"`
	Markets []string `json:"markets"`
}

func IndicatorSignatures() map[string]Signature {
	result := make(map[string]Signature, len(signatures))
	for key, value := range signatures {
		result[key] = Signature{Unit: value.Unit, Windows: slices.Clone(value.Windows), Markets: slices.Clone(value.Markets)}
	}
	return result
}

var signatures = map[string]Signature{
	"I01.return":                 {Unit: "ratio", Windows: []string{"1m", "5m", "15m", "1h", "4h", "1d", "7d"}, Markets: []string{"spot", "perpetual"}},
	"I02.range":                  {Unit: "ratio", Windows: []string{"1h", "4h", "1d", "7d"}, Markets: []string{"spot", "perpetual"}},
	"I02.range_rolling":          {Unit: "ratio", Windows: []string{"7d"}, Markets: []string{"spot", "perpetual"}},
	"I02.position":               {Unit: "ratio", Windows: []string{"30d"}, Markets: []string{"spot", "perpetual"}},
	"I09.volume_ratio":           {Unit: "ratio", Windows: []string{"1m", "5m", "1h", "4h"}, Markets: []string{"spot", "perpetual"}},
	"I17.large_net":              {Unit: "USDT", Windows: []string{"5m", "1h", "4h", "24h"}, Markets: []string{"spot", "perpetual"}},
	"I17.large_positive_buckets": {Unit: "count", Windows: []string{"15m"}, Markets: []string{"spot", "perpetual"}},
	"I26":                        {Unit: "ratio", Windows: []string{"5m", "15m", "1h"}, Markets: []string{"perpetual"}},
	"quote_volume":               {Unit: "USDT", Windows: []string{"1m", "5m", "1h", "4h", "24h"}, Markets: []string{"spot", "perpetual"}},
	"quote_volume.rolling":       {Unit: "USDT", Windows: []string{"24h"}, Markets: []string{"spot", "perpetual"}},
	"confirmed_negative_news":    {Unit: "count", Windows: []string{"24h"}, Markets: []string{"asset"}},
	"I10.volume_rank":            {Unit: "ratio", Windows: []string{"4h"}, Markets: []string{"spot", "perpetual"}},
	"I10.volume_q95_met":         {Unit: "count", Windows: []string{"4h"}, Markets: []string{"spot", "perpetual"}},
	"I10.oi_growth_rank":         {Unit: "ratio", Windows: []string{"15m"}, Markets: []string{"perpetual"}},
	"I02.prior_range":            {Unit: "ratio", Windows: []string{"24h"}, Markets: []string{"spot"}},
	"volume_streak":              {Unit: "count", Windows: []string{"1h"}, Markets: []string{"spot"}},
	"cross_prior_high":           {Unit: "count", Windows: []string{"1h"}, Markets: []string{"spot"}},
	"I17.large_share":            {Unit: "ratio", Windows: []string{"5m"}, Markets: []string{"spot", "perpetual"}},
	"I30.balance":                {Unit: "ratio", Windows: []string{"5m"}, Markets: []string{"spot", "perpetual"}},
	"taker_sell_share":           {Unit: "ratio", Windows: []string{"5m"}, Markets: []string{"spot", "perpetual"}},
	"I37.official_policy":        {Unit: "score", Windows: []string{"1m"}, Markets: []string{"asset"}},
	"related_news":               {Unit: "count", Windows: []string{"2h"}, Markets: []string{"asset"}},
}

var decimal = regexp.MustCompile(`^-?[0-9]{1,24}(\.[0-9]{1,24})?$`)
var numericID = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

func Validate(tree Tree) error {
	if tree.Schema != 1 || !slices.Contains([]string{"all", "spot", "perpetual", "watch", "matched_usdt_spot_perpetual", "static"}, tree.Scope) ||
		!slices.Contains([]string{"close:1m", "close:5m", "close:15m", "close:1h", "close:4h"}, tree.Clock) || !slices.Contains([]string{"strict", "observation"}, tree.Mode) ||
		tree.ConfirmWindows < 1 || tree.ConfirmWindows > 20 {
		return errors.New("策略版本、范围、时钟、模式或确认窗口无效")
	}
	if tree.SampleGroup != "" && !ValidSampleGroup(tree.SampleGroup) {
		return errors.New("策略样本分类无效")
	}
	if len(tree.InstrumentIDs) > 100 || (tree.Scope == "static") != (len(tree.InstrumentIDs) > 0) {
		return errors.New("静态范围需指定 1–100 个交易对")
	}
	seen := map[string]bool{}
	for _, id := range tree.InstrumentIDs {
		if _, err := strconv.ParseInt(id, 10, 64); !numericID.MatchString(id) || seen[id] || err != nil {
			return errors.New("静态范围交易对标识无效或重复")
		}
		seen[id] = true
	}
	count := 0
	if err := validateNode(tree.Root, 1, &count); err != nil {
		return err
	}
	if tree.Final != nil {
		if err := validateNode(*tree.Final, 1, &count); err != nil {
			return err
		}
	}
	if tree.Escalation != nil {
		return validateNode(*tree.Escalation, 1, &count)
	}
	return nil
}

func ValidSampleGroup(group string) bool {
	switch group {
	case "opportunity", "risk", "news", "unclassified":
		return true
	default:
		return false
	}
}

func validateNode(node Node, depth int, count *int) error {
	*count++
	if depth > 8 || *count > 100 {
		return errors.New("策略最多支持 8 层、100 个节点")
	}
	if node.Op != "" {
		if node.Indicator != "" || node.Compare != "" || node.Value != "" || node.Market != "" || node.Window != "" || node.Unit != "" {
			return errors.New("逻辑节点不能同时是指标节点")
		}
		if len(node.Children) == 0 || !slices.Contains([]string{"AND", "OR", "NOT", "K_OF_N"}, node.Op) || node.Op == "NOT" && len(node.Children) != 1 || node.Op == "K_OF_N" && (node.Minimum < 1 || node.Minimum > len(node.Children)) || node.Op != "K_OF_N" && node.Minimum != 0 {
			return errors.New("条件组无效")
		}
		for _, child := range node.Children {
			if err := validateNode(child, depth+1, count); err != nil {
				return err
			}
		}
		return nil
	}
	signature, ok := signatures[node.Indicator]
	if !ok || len(node.Children) != 0 || node.Minimum != 0 || signature.Unit != node.Unit || !slices.Contains(signature.Windows, node.Window) || !slices.Contains(signature.Markets, node.Market) || !decimal.MatchString(node.Value) ||
		!slices.Contains([]string{"lt", "lte", "gt", "gte", "eq", "ne"}, node.Compare) {
		return fmt.Errorf("无效的指标、比较符、单位、市场或窗口：%s", node.Indicator)
	}
	return nil
}

func Evaluate(root Node, asOf int64, observe func(Node) Observation) Evidence {
	if root.Op == "" {
		observation := observe(root)
		result := Evidence{Truth: Unknown, Node: root.Indicator, Observation: &observation}
		if observation.Reason != "" {
			return result
		}
		if observation.ObservedAt <= 0 || observation.ObservedAt > asOf || observation.AvailableAt < observation.ObservedAt || observation.AvailableAt > asOf {
			observation.Reason = "当时不可见"
			return result
		}
		value := observation.Value
		if observation.Exact != "" {
			value = observation.Exact
		}
		input, ok := new(big.Rat).SetString(value)
		threshold, valid := new(big.Rat).SetString(root.Value)
		if !ok || !valid {
			observation.Reason = "无有效数值"
			return result
		}
		comparison := input.Cmp(threshold)
		hit := root.Compare == "lt" && comparison < 0 || root.Compare == "lte" && comparison <= 0 || root.Compare == "gt" && comparison > 0 || root.Compare == "gte" && comparison >= 0 || root.Compare == "eq" && comparison == 0 || root.Compare == "ne" && comparison != 0
		if hit {
			result.Truth = True
		} else {
			result.Truth = False
		}
		return result
	}
	result := Evidence{Truth: Unknown, Node: root.Op, Children: make([]Evidence, 0, len(root.Children))}
	trueCount, unknownCount := 0, 0
	for _, child := range root.Children {
		evidence := Evaluate(child, asOf, observe)
		result.Children = append(result.Children, evidence)
		switch evidence.Truth {
		case True:
			trueCount++
		case Unknown:
			unknownCount++
		}
	}
	if root.Op == "NOT" {
		if unknownCount == 0 {
			if trueCount == 1 {
				result.Truth = False
			} else {
				result.Truth = True
			}
		}
		return result
	}
	minimum := root.Minimum
	if root.Op == "AND" {
		minimum = len(root.Children)
	} else if root.Op == "OR" {
		minimum = 1
	}
	if trueCount >= minimum {
		result.Truth = True
	} else if trueCount+unknownCount < minimum {
		result.Truth = False
	}
	return result
}
