package storage

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"talon/internal/news"
)

func TestNewsCorroborationRejectsCopiesAndPreservesAsOfEvidence(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "talon.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	base := time.Now().Add(-time.Hour).UnixMilli()
	primary := news.Article{ExternalID: "sec-release", Title: "SEC publishes Bitcoin decision", URL: "https://www.sec.gov/news/decision", PublishedAt: base - 100}
	secondary := news.Article{ExternalID: "fed-release", Title: "Federal Reserve supervisor announces related custody decision", URL: "https://www.federalreserve.gov/newsevents/custody.htm", PublishedAt: base - 20}
	save := func(source, category string, at int64, article news.Article) {
		t.Helper()
		if err := store.SaveNews(ctx, news.Source{Key: source, Category: category, CheckedAt: at}, []news.Article{article}); err != nil {
			t.Fatal(err)
		}
	}
	save("sec", "regulation", base, primary)
	save("fed", "macro", base+1, secondary)
	save("sec", "regulation", base+2, news.Article{ExternalID: "same-agency", Title: "Regulator summary of the custody statement", URL: "https://sec.gov/news/summary", PublishedAt: base - 2})
	save("manual", "regulation", base+3, news.Article{ExternalID: "manual-citation", Title: "Manual citation of a filing", URL: "https://www.cisa.gov/news/other", PublishedAt: base - 1})
	save("un", "world", base+4, news.Article{ExternalID: "different-url", Title: secondary.Title, URL: "https://news.un.org/en/copied-story", PublishedAt: base - 2})
	save("cisa", "security", base+5, news.Article{ExternalID: "mismatched-host", Title: "Rewritten notice", URL: "https://www.cisa.gov.example.com/not-primary", PublishedAt: base - 2})
	check := func(compared, revision int64, verdict string, expected int64, stamp int64, want error) NewsCorroborationReview {
		t.Helper()
		result, err := store.ReviewNewsCorroboration(ctx, NewsCorroborationInput{EventID: 1, RevisionID: revision, ComparedID: compared, ExpectedReviewID: expected, Verdict: verdict, Note: "对照已采集原文与发布时间。"}, base+stamp)
		if !errors.Is(err, want) {
			t.Fatalf("comparison %d/%d %s, expected %v: %+v %v", revision, compared, verdict, want, result, err)
		}
		return result
	}
	check(1, 1, "independent", 0, 8, ErrInvalidNewsCorroboration)
	for _, id := range []int64{3, 4, 6} {
		check(id, 1, "independent", 0, 8, ErrNewsNotIndependent)
	}
	if result := check(3, 1, "syndicated", 0, 8, nil); result.Bonus != 0 {
		t.Fatalf("syndication increased credibility: %+v", result)
	}
	if result := check(2, 1, "independent", 1, 10, nil); result.ComparedRevisionID != "2" || result.Bonus != 10 {
		t.Fatalf("valid primary sources were not independently reviewed: %+v", result)
	}
	check(2, 1, "unknown", 1, 11, ErrConflict)
	read := func(at int64, credibility int, verdict string, superseded bool) NewsEvent {
		t.Helper()
		result, err := store.NewsEvent(ctx, 1, base+at)
		if err != nil || result.Assessment.Credibility != credibility || (result.Corroboration == nil) != (verdict == "") {
			t.Fatalf("as_of %d: %+v %v", at, result, err)
		}
		if result.Corroboration != nil && (result.Corroboration.Verdict != verdict || result.Corroboration.Superseded != superseded) {
			t.Fatalf("as_of %d: %+v", at, result.Corroboration)
		}
		return result
	}
	read(7, 90, "", false)
	read(9, 90, "syndicated", false)
	checked := read(10, 100, "independent", false)
	if checked.DirectionReview != nil || checked.Articles[0].RevisionID != "1" || checked.Assessment.Direction != "unknown" {
		t.Fatalf("credibility changed unrelated evidence: %+v", checked)
	}
	events, err := store.NewsEvents(ctx, "regulation", base+10, 10)
	if err != nil || len(events) < 1 || events[len(events)-1].Assessment.Credibility != 100 {
		t.Fatalf("list and detail differ: %+v %v", events, err)
	}
	secondary.Title = "Federal Reserve amends custody decision"
	save("fed", "macro", base+12, secondary)
	read(11, 100, "independent", false)
	read(12, 90, "independent", true)
	check(2, 1, "independent", 2, 13, ErrConflict)
	primary.Title = "SEC withdraws the previous Bitcoin notice"
	save("sec", "regulation", base+14, primary)
	read(14, 90, "", false)
	read(10, 100, "independent", false)
}

func TestNewsIndependenceRequiresDifferentOriginalPublishedAccounts(t *testing.T) {
	anchor := newsReference{source: "sec", url: "https://www.sec.gov/actions/1", externalID: "sec-1", normalized: "bitcoin custody released", published: 100}
	other := newsReference{source: "fed", url: "https://www.federalreserve.gov/releases/1", externalID: "fed-1", normalized: "custody rule notice", published: 101}
	if !independentReferences(anchor, other, 200) {
		t.Fatal("valid candidate rejected")
	}
	for _, example := range []newsReference{
		{source: "fed", url: other.url, externalID: "new", normalized: anchor.normalized, published: 101},
		{source: "fed", url: other.url, externalID: anchor.externalID, normalized: "different", published: 101},
		{source: "fed", url: other.url, externalID: "new", normalized: "undated", published: 0},
		{source: "fed", url: other.url, externalID: "new", normalized: "future", published: 201},
	} {
		if independentReferences(anchor, example, 200) {
			t.Fatalf("ineligible pair granted credibility: %+v", example)
		}
	}
}
