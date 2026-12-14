package news

import (
	"testing"
	"time"
)

func TestNewYorkScheduleHandlesSummerAndWinter(t *testing.T) {
	for _, example := range []struct{ date, clock, want string }{
		{"2027-01-27", "14:00", "2027-01-27T19:00:00Z"},
		{"2027-07-28", "14:00", "2027-07-28T18:00:00Z"},
	} {
		stamp, err := LocalSchedule(example.date, example.clock, "America/New_York")
		if err != nil || time.UnixMilli(stamp).UTC().Format(time.RFC3339) != example.want {
			t.Fatalf("%s: %d %v", example.date, stamp, err)
		}
	}
	for _, example := range []struct{ date, clock string }{{"2027-03-14", "02:30"}, {"2027-11-07", "01:30"}} {
		if _, err := LocalSchedule(example.date, example.clock, "America/New_York"); err == nil {
			t.Fatalf("accepted ambiguous or nonexistent time: %v", example)
		}
	}
}

func TestFOMCParsingDoesNotFabricateTime(t *testing.T) {
	const page = `<h4><a>2027 FOMC Meetings</a></h4>
	<div class="fomc-meeting__month"><strong>Apr/May</strong></div><div class="fomc-meeting__date">30-1*</div>
	<div class="fomc-meeting__month"><strong>June</strong></div><div class="fomc-meeting__date">8-9</div>`
	entries, err := ParseFOMC(page, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC))
	if err != nil || len(entries) != 2 || entries[0].LocalDate != "2027-05-01" || entries[0].ScheduledAt != 0 || entries[1].LocalDate != "2027-06-09" {
		t.Fatalf("calendar: %+v %v", entries, err)
	}
	for _, entry := range entries {
		if err := entry.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}
