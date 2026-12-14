package news

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestFeedMetadataAndConditionalFetch(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/limited":
			writer.Header().Set("Retry-After", "120")
			writer.WriteHeader(429)
		case "/redirect":
			http.Redirect(writer, request, "https://outside.example/feed", 302)
		case "/too-large":
			writer.Write([]byte(strings.Repeat("x", (2<<20)+1)))
		default:
			if request.Header.Get("If-None-Match") == `"first"` {
				writer.WriteHeader(304)
				return
			}
			writer.Header().Set("ETag", `"first"`)
			writer.Write([]byte(`<rss version="2.0"><channel><item><title> Fed  decision </title><link>/article?utm_source=test&amp;id=4#body</link><pubDate>Mon, 14 Dec 2020 05:00:00 -0500</pubDate></item></channel></rss>`))
		}
	}))
	defer server.Close()
	ctx := context.Background()
	source := Source{URL: server.URL + "/feed"}
	result, err := Fetch(ctx, server.Client().Transport, source)
	if err != nil || len(result.Articles) != 1 || result.ETag != `"first"` {
		t.Fatalf("feed: %+v %v", result, err)
	}
	article := result.Articles[0]
	if article.Title != "Fed decision" || article.URL != server.URL+"/article?id=4" || article.ExternalID != article.URL || article.PublishedAt != time.Date(2020, 12, 14, 10, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("article: %+v", article)
	}
	source.ETag = result.ETag
	result, err = Fetch(ctx, server.Client().Transport, source)
	if err != nil || len(result.Articles) != 0 || result.ETag != source.ETag {
		t.Fatalf("conditional read: %+v %v", result, err)
	}
	result, err = Fetch(ctx, server.Client().Transport, Source{URL: server.URL + "/limited"})
	if err == nil || time.Until(result.RetryAt) < 119*time.Second {
		t.Fatalf("retry scheduling: %+v %v", result, err)
	}
	for _, path := range []string{"/redirect", "/too-large"} {
		if _, err := Fetch(ctx, server.Client().Transport, Source{URL: server.URL + path}); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
}

func TestAtomUnknownDateIsNotFabricated(t *testing.T) {
	base, _ := url.Parse("https://example.com/feed")
	items, err := Parse([]byte(`<feed xmlns="http://www.w3.org/2005/Atom"><entry><id>item-1</id><title>Release</title><updated>Mon, 14 Dec 2020 05:00:00 XYZ</updated><link rel="alternate" href="/release"/></entry></feed>`), base, time.Now())
	if err != nil || len(items) != 1 || items[0].PublishedAt != 0 || items[0].ExternalID != "item-1" {
		t.Fatalf("atom: %+v %v", items, err)
	}
}
