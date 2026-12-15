package ingest

import "testing"

func TestFollowupUsesGoMemoryLimitWithoutCountingReleasedHeap(t *testing.T) {
	if !followupMemoryHeadroom(120, 31, 100) || followupMemoryHeadroom(120, 30, 100) || followupMemoryHeadroom(120, 0, 100) {
		t.Fatal("optional sampling must pause at 90 percent of the Go memory limit")
	}
}
