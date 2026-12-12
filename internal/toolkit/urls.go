package toolkit

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// ParsedURL is one URL the user asked to archive.
type ParsedURL struct {
	Input string // what the user typed
	URL   string // the URL that will be crawled
	Name  string // filesystem-safe name used for the crawl folder
	Err   error
}

// ParseURLs splits text on whitespace and checks each URL. URLs without a
// scheme get https:// added.
func ParseURLs(text string) []ParsedURL {
	var out []ParsedURL
	seen := map[string]bool{}
	for _, field := range strings.Fields(text) {
		p := ParsedURL{Input: field}
		p.URL, p.Err = checkURL(field)
		if p.Err == nil {
			if seen[p.URL] {
				continue
			}
			seen[p.URL] = true
			p.Name = NormalizeURL(p.URL)
		}
		out = append(out, p)
	}
	return out
}

var schemeRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://`)

func checkURL(s string) (string, error) {
	added := !schemeRe.MatchString(s)
	if added {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("isn't a valid URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("must start with http:// or https://")
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("is missing a domain name")
	}
	// Catch typos like "hello" that would otherwise become https://hello.
	host := u.Hostname()
	if added && !strings.Contains(host, ".") && host != "localhost" && !strings.Contains(host, ":") {
		return "", fmt.Errorf("doesn't look like a domain name")
	}
	// Keep the user's URL as typed apart from the scheme, which crawlers expect
	// in lower case.
	return scheme + s[len(u.Scheme):], nil
}

var (
	unsafeChars = strings.NewReplacer("<", "-", ">", "-", ":", "-", `"`, "-", "/", "-", `\`, "-", "|", "-", "?", "-", "*", "-", " ", "-")
	dashes      = regexp.MustCompile(`-+`)
)

// NormalizeURL turns a URL into a name that is safe to use as part of a
// folder name. It matches the previous shell version of the toolkit, so
// "skip existing crawls" recognizes crawls made by either version.
func NormalizeURL(u string) string {
	u = strings.TrimPrefix(u, "http://")
	u = strings.TrimPrefix(u, "https://")
	u = strings.TrimSuffix(u, "/")
	u = unsafeChars.Replace(u)
	u = strings.Map(func(r rune) rune {
		if r < 0x20 {
			return -1
		}
		return r
	}, u)
	u = dashes.ReplaceAllString(u, "-")
	return strings.Trim(u, "-")
}
