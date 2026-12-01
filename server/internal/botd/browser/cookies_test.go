package browser

import (
	"reflect"
	"testing"
)

func TestNormalizeDomains(t *testing.T) {
	got, err := NormalizeDomains([]string{"https://X.com/home", ".twitter.com"})
	if err != nil || !reflect.DeepEqual(got, []string{"x.com", "twitter.com"}) {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range [][]string{nil, {"localhost"}, {"https://"}} {
		if _, err := NormalizeDomains(bad); err == nil {
			t.Fatalf("%v: want error", bad)
		}
	}
}

func TestMatchesDomain(t *testing.T) {
	domains := []string{"x.com"}
	for d, want := range map[string]bool{"x.com": true, ".x.com": true, "api.x.com": true, "box.com": false, "x.com.evil": false} {
		if got := matchesDomain(cookie{"domain": d}, domains); got != want {
			t.Errorf("%s: got %v", d, got)
		}
	}
}

func TestCookieParam(t *testing.T) {
	session := cookieParam(cookie{"name": "a", "value": "1", "domain": ".x.com", "expires": -1.0, "session": true, "size": 2.0})
	if !reflect.DeepEqual(session, cookie{"name": "a", "value": "1", "domain": ".x.com"}) {
		t.Fatalf("session: %v", session)
	}
	persistent := cookieParam(cookie{"name": "b", "expires": 1.9e9, "httpOnly": true, "partitionKey": map[string]any{"topLevelSite": "https://x.com"}})
	if persistent["expires"] != 1.9e9 || persistent["httpOnly"] != true || persistent["partitionKey"] == nil {
		t.Fatalf("persistent: %v", persistent)
	}
}

func TestParseActivePort(t *testing.T) {
	if u, err := parseActivePort("9222\n/devtools/browser/abc\n"); err != nil || u != "ws://127.0.0.1:9222/devtools/browser/abc" {
		t.Fatalf("%q %v", u, err)
	}
	if _, err := parseActivePort("9222\n"); err == nil {
		t.Fatal("want error")
	}
}

func TestMissingCookies(t *testing.T) {
	want := []cookie{{"name": "auth_token", "domain": ".x.com", "path": "/", "value": "a"}, {"name": "ct0", "domain": ".x.com", "path": "/", "value": "b"}}
	have := []cookie{{"name": "ct0", "domain": ".x.com", "path": "/", "value": "b"}, {"name": "auth_token", "domain": ".x.com", "path": "/", "value": "old"}}
	if got := missingCookies(want, have); !reflect.DeepEqual(got, []string{"auth_token (.x.com)"}) {
		t.Fatalf("%v", got)
	}
	if got := missingCookies(want, want); got != nil {
		t.Fatalf("%v", got)
	}
}
