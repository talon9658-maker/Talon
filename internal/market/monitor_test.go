package market

import (
	"strconv"
	"testing"
)

func TestMonitorAllocationMergesSourcesAndEnforcesCapacity(t *testing.T) {
	demands := make([]MonitorDemand, 0, 83)
	for index := range 82 {
		demands = append(demands, MonitorDemand{AssetID: strconv.Itoa(index), Level: 4, Source: "anomaly", RequestedAt: int64(index)})
	}
	demands = append(demands, MonitorDemand{AssetID: "81", Level: 3, Source: "manual", RequestedAt: 99})
	result := AllocateMonitors(demands)
	if len(result) != 82 || result[0].AssetID != "81" || !result[0].Locked || result[0].Requested != 4 || len(result[0].Sources) != 2 {
		t.Fatalf("wrong priority or identity: %+v", result[0])
	}
	var count [5]int
	for _, entry := range result {
		for level := 1; level <= entry.Assigned; level++ {
			count[level]++
		}
	}
	if count[2] != 80 || count[3] != 20 || count[4] != 5 {
		t.Fatalf("capacity mismatch: %v", count)
	}
}
