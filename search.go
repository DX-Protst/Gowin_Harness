package main

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// searchEndpoint and its fallback are overridable in tests.
var searchEndpoint = "https://html.duckduckgo.com/html/"
var searchFallbackEndpoint = "https://lite.duckduckgo.com/lite/"

var ddgLinkRe = regexp.MustCompile(`(?s)<a[^>]*class="result__a"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
var ddgSnippetRe = regexp.MustCompile(`(?s)<a[^>]*class="result__snippet"[^>]*>(.*?)</a>`)
var liteLinkRe = regexp.MustCompile(`(?s)<a[^>]*class="result-link"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
var liteSnippetRe = regexp.MustCompile(`(?s)<td[^>]*class="result-snippet"[^>]*>(.*?)</td>`)
var tagRe = regexp.MustCompile(`<[^>]*>`)

type searchResult struct {
	title   string
	link    string
	snippet string
}

func stripTags(s string) string {
	return strings.TrimSpace(tagRe.ReplaceAllString(s, ""))
}

// resolveDDGLink unwraps DuckDuckGo's redirect (uddg= parameter) to the real URL.
func resolveDDGLink(href string) string {
	href = html.UnescapeString(strings.TrimSpace(href))
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	if strings.Contains(href, "uddg=") {
		if u, err := url.Parse(href); err == nil {
			if t := u.Query().Get("uddg"); t != "" {
				return t
			}
		}
	}
	if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
		return href
	}
	return ""
}

// parseDDGHTML extracts up to 8 results from DuckDuckGo's HTML page.
func parseDDGHTML(body string) []searchResult {
	out := []searchResult{}
	blocks := strings.Split(body, "result__body")
	for _, block := range blocks[1:] {
		lm := ddgLinkRe.FindStringSubmatch(block)
		if lm == nil {
			continue
		}
		title := stripTags(html.UnescapeString(lm[2]))
		link := resolveDDGLink(lm[1])
		if title == "" || link == "" {
			continue
		}
		snippet := ""
		if sm := ddgSnippetRe.FindStringSubmatch(block); sm != nil {
			snippet = stripTags(html.UnescapeString(sm[1]))
		}
		out = append(out, searchResult{title: title, link: link, snippet: snippet})
		if len(out) >= 8 {
			break
		}
	}
	return out
}

// parseDDGLite pairs links and snippets from the lite endpoint by order.
func parseDDGLite(body string) []searchResult {
	links := liteLinkRe.FindAllStringSubmatch(body, -1)
	snips := liteSnippetRe.FindAllStringSubmatch(body, -1)
	out := []searchResult{}
	for i, lm := range links {
		title := stripTags(html.UnescapeString(lm[2]))
		link := resolveDDGLink(lm[1])
		if title == "" || link == "" {
			continue
		}
		snippet := ""
		if i < len(snips) {
			snippet = stripTags(html.UnescapeString(snips[i][1]))
		}
		out = append(out, searchResult{title: title, link: link, snippet: snippet})
		if len(out) >= 8 {
			break
		}
	}
	return out
}

// fetchFrom queries one endpoint and parses both HTML formats.
func fetchFrom(endpoint, query string) ([]searchResult, error) {
	if !strings.HasSuffix(endpoint, "/") {
		endpoint += "/"
	}
	// POST form avoids some bot challenges on the html endpoint.
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader("q="+url.QueryEscape(query)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36 Gowin/1.0")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	results := parseDDGHTML(string(body))
	if len(results) == 0 {
		results = parseDDGLite(string(body))
	}
	return results, nil
}

func fetchSearchResults(query string) ([]searchResult, error) {
	results, err := fetchFrom(searchEndpoint, query)
	if err == nil && len(results) > 0 {
		return results, nil
	}
	results2, err2 := fetchFrom(searchFallbackEndpoint, query)
	if err2 == nil && len(results2) > 0 {
		return results2, nil
	}
	if err2 == nil && len(results2) == 0 {
		err2 = fmt.Errorf("no results")
	}
	if err != nil && err2 != nil {
		return nil, fmt.Errorf("%v (fallback: %v)", err, err2)
	}
	if err2 != nil {
		return nil, err2
	}
	return nil, err
}

// searchWeb searches the web and formats the top results as plain text.
func searchWeb(query string) string {
	query = strings.TrimSpace(query)
	if query == "" {
		return "error: empty query"
	}
	results, err := fetchSearchResults(query)
	if err != nil {
		return "error: " + err.Error()
	}
	if len(results) == 0 {
		return "no results found for: " + query
	}
	var b strings.Builder
	for i, r := range results {
		fmt.Fprintf(&b, "%d. %s\n   %s\n   %s\n", i+1, r.title, r.link, r.snippet)
	}
	return truncate(b.String())
}
