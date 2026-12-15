package market

import (
	"cmp"
	"slices"
)

const MaxMonitorAssets = 80
const DefaultCollectorLimit = 20

type MonitorDemand struct {
	AssetID     string `json:"asset_id"`
	Ticker      string `json:"ticker"`
	Source      string `json:"source"`
	Level       int    `json:"level"`
	RequestedAt int64  `json:"requested_at"`
	ExpiresAt   int64  `json:"expires_at"`
}

type MonitorAllocation struct {
	AssetID     string   `json:"asset_id"`
	Ticker      string   `json:"ticker"`
	Requested   int      `json:"requested"`
	Assigned    int      `json:"assigned"`
	Locked      bool     `json:"locked"`
	ManualLevel int      `json:"manual_level"`
	Sources     []string `json:"sources"`
}

func AllocateMonitors(demands []MonitorDemand) []MonitorAllocation {
	type request struct {
		allocation  MonitorAllocation
		requestedAt int64
	}
	byAsset := make(map[string]*request)
	for _, demand := range demands {
		entry, ok := byAsset[demand.AssetID]
		if !ok {
			entry = &request{allocation: MonitorAllocation{AssetID: demand.AssetID, Ticker: demand.Ticker, Assigned: 1}, requestedAt: demand.RequestedAt}
			byAsset[demand.AssetID] = entry
		}
		entry.allocation.Requested = max(entry.allocation.Requested, demand.Level)
		if demand.Source == "manual" {
			entry.allocation.Locked = true
			entry.allocation.ManualLevel = demand.Level
		}
		if !slices.Contains(entry.allocation.Sources, demand.Source) {
			entry.allocation.Sources = append(entry.allocation.Sources, demand.Source)
		}
		entry.requestedAt = min(entry.requestedAt, demand.RequestedAt)
	}
	ordered := make([]*request, 0, len(byAsset))
	for _, entry := range byAsset {
		ordered = append(ordered, entry)
	}
	slices.SortFunc(ordered, func(left, right *request) int {
		if left.allocation.Locked != right.allocation.Locked {
			if left.allocation.Locked {
				return -1
			}
			return 1
		}
		if diff := cmp.Compare(right.allocation.Requested, left.allocation.Requested); diff != 0 {
			return diff
		}
		if diff := cmp.Compare(left.requestedAt, right.requestedAt); diff != 0 {
			return diff
		}
		return cmp.Compare(left.allocation.AssetID, right.allocation.AssetID)
	})
	capacities := [5]int{0, 0, MaxMonitorAssets, 20, 5}
	result := make([]MonitorAllocation, 0, len(ordered))
	for _, entry := range ordered {
		for level := 2; level <= min(entry.allocation.Requested, 4); level++ {
			if capacities[level] == 0 {
				break
			}
			capacities[level]--
			entry.allocation.Assigned = level
		}
		slices.Sort(entry.allocation.Sources)
		result = append(result, entry.allocation)
	}
	return result
}
