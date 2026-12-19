package market

import (
	"errors"
	"math"
	"testing"
)

func standardDepth() DepthSnapshot {
	return DepthSnapshot{Last: 100, Bids: []DepthLevel{{"99", "2"}, {"98", "1"}, {"97", "1"}}, Asks: []DepthLevel{{"101", "4"}, {"102", "1"}, {"103", "1"}}}
}

func TestSpotBookSnapshotBridgeCoverageAndDeletion(t *testing.T) {
	book, err := NewDepthBook(Spot, "1", standardDepth())
	if err != nil {
		t.Fatal(err)
	}
	if book.View(1).Status != "WARMUP" {
		t.Fatal("unbridged snapshot was published")
	}
	if ok, err := book.Apply(DepthUpdate{First: 99, Last: 100, At: 1}); ok || err != nil {
		t.Fatalf("stale delta: %v %v", ok, err)
	}
	if ok, err := book.Apply(DepthUpdate{First: 100, Last: 101, At: 2, Bids: []DepthLevel{{"99", "3"}}}); !ok || err != nil {
		t.Fatalf("bridge: %v %v", ok, err)
	}
	view := book.View(2)
	if view.Status != "OK" || view.Mid != 100 || view.Bands[2].Bid == nil || *view.Bands[2].Bid != 297 || *view.Bands[2].Ask != 404 || view.Bands[4].Covered {
		t.Fatalf("view %+v", view)
	}
	if ok, err := book.Apply(DepthUpdate{First: 102, Last: 102, At: 3, Bids: []DepthLevel{{"99", "0"}, {"96", "1"}}}); !ok || err != nil {
		t.Fatalf("delete: %v %v", ok, err)
	}
	updated := book.View(3)
	if updated.Bid != 98 || len(updated.Bids) != 2 || updated.Bids[0].Price != 98 || updated.Asks[0].Price != 101 || view.Bids[0].Quantity != 3 || view.Bids[0].Price != 99 {
		t.Fatalf("incorrect snapshot before or after cancellation: %+v %+v", view, updated)
	}
	if _, err := book.Apply(DepthUpdate{First: 104, Last: 104, At: 4}); !errors.Is(err, ErrDepthGap) {
		t.Fatalf("gap: %v", err)
	}
}

func TestSpotBookPreservesRestingOrdersBelowCurrentTick(t *testing.T) {
	snapshot := DepthSnapshot{
		Last: 100,
		Bids: []DepthLevel{{"427.83000000", "0.101"}, {"427.82000000", "0.158"}},
		Asks: []DepthLevel{{"427.9", "1"}, {"428.0", "1"}},
	}
	book, err := NewDepthBook(Spot, "0.1", snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := book.Apply(DepthUpdate{First: 101, Last: 101, At: 1, Bids: []DepthLevel{{"427.83", "0"}}}); err != nil {
		t.Fatal(err)
	}
	view := book.View(1)
	if view.Status != "OK" || math.Abs(view.Bid-427.82) > 1e-9 || math.Abs(view.Ask-427.9) > 1e-9 {
		t.Fatalf("wrong prices after cancellation: %+v", view)
	}
}

func TestPerpetualBookUsesPreviousSequenceAndRejectsCross(t *testing.T) {
	book, err := NewDepthBook(Perpetual, "1", standardDepth())
	if err != nil {
		t.Fatal(err)
	}
	if applied, err := book.Apply(DepthUpdate{First: 99, Last: 100, Previous: 98, At: 1}); !applied || err != nil {
		t.Fatalf("perpetual inclusive bridge: %v %v", applied, err)
	}
	if _, err := book.Apply(DepthUpdate{First: 103, Last: 104, Previous: 101, At: 2}); !errors.Is(err, ErrDepthGap) {
		t.Fatalf("incorrect pu: %v", err)
	}
	if _, err := book.Apply(DepthUpdate{First: 103, Last: 104, Previous: 100, At: 2, Bids: []DepthLevel{{"102", "1"}}}); err == nil {
		t.Fatal("crossed depth remained valid")
	}
}

func TestContractMetricsRejectMissingAlignment(t *testing.T) {
	now := int64(900000)
	spot, perp := DepthView{Status: "OK", Mid: 1, ObservedAt: now}, DepthView{Status: "OK", Mid: 1050, ObservedAt: now - 1900}
	if value := ContractBasis(spot, perp, "1000"); value == nil || math.Abs(*value-.05) > 1e-10 {
		t.Fatalf("basis: %v", value)
	}
	if ContractBasis(spot, perp, "") != nil {
		t.Fatal("unknown multiplier was accepted")
	}
	perp.ObservedAt--
	perp.ObservedAt -= 100
	if ContractBasis(spot, perp, "1000") != nil {
		t.Fatal("misaligned sample was accepted")
	}
	rows := []DerivativeSample{{OpenInterest: "1000", ObservedAt: now}, {OpenInterest: "1000", ObservedAt: now - 300000}}
	if value := OpenInterestChange(rows, now); value == nil || *value != 0 {
		t.Fatalf("OI not a quantity: %v", value)
	}
	if AccountDisagreement([]PositionRatio{{Kind: "top_account", Value: "2", ObservedAt: now}, {Kind: "global_account", Value: "1", ObservedAt: now - 300000}}, now) != nil {
		t.Fatal("different ratio periods were aligned")
	}
}
