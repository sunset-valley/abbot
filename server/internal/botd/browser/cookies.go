package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The owner's everyday Chrome cannot be the agents' browser: Chrome refuses
// --remote-debugging-port on its default profile, and its in-browser switch
// (chrome://inspect/#remote-debugging) asks the owner to approve every new
// connection. Some sites (X) also refuse to sign in inside the agent Chrome.
// So the owner copies a site's login over instead: one approved connection
// reads the site's cookies from their Chrome and writes them into the agent
// profile.

const errDebuggingOff = "remote debugging is off in your Chrome: open chrome://inspect/#remote-debugging there and turn it on"

// ownerChromeDir is the owner's own Chrome user data directory.
func ownerChromeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library/Application Support/Google/Chrome"), nil
	}
	return filepath.Join(home, ".config/google-chrome"), nil
}

// ownerChromeEndpoint returns the browser WebSocket URL the owner's Chrome
// serves once remote debugging is switched on. That mode serves no HTTP
// /json endpoints, so the URL comes from DevToolsActivePort alone.
func ownerChromeEndpoint() (string, error) {
	dir, err := ownerChromeDir()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
	if err != nil {
		return "", errors.New(errDebuggingOff)
	}
	return parseActivePort(string(data))
}

func parseActivePort(data string) (string, error) {
	port, path, _ := strings.Cut(strings.TrimSpace(data), "\n")
	port, path = strings.TrimSpace(port), strings.TrimSpace(path)
	if port == "" || !strings.HasPrefix(path, "/devtools/browser/") {
		return "", errors.New("your Chrome's DevToolsActivePort is not readable")
	}
	return "ws://127.0.0.1:" + port + path, nil
}

// cookie is a Network.Cookie as Storage.getCookies returns it. Unknown
// fields are kept so they reach Storage.setCookies unchanged.
type cookie map[string]any

// matchesDomain reports whether a cookie belongs to one of the domains or
// their subdomains: x.com matches "x.com", ".x.com" and "api.x.com".
func matchesDomain(c cookie, domains []string) bool {
	d, _ := c["domain"].(string)
	d = strings.ToLower(strings.TrimPrefix(d, "."))
	for _, want := range domains {
		if d == want || strings.HasSuffix(d, "."+want) {
			return true
		}
	}
	return false
}

// cookieParam turns a returned cookie into a Network.CookieParam: the
// read-only fields go, and session cookies carry no expiry.
func cookieParam(c cookie) cookie {
	p := cookie{}
	for k, v := range c {
		switch k {
		case "size", "session", "sameParty", "partitionKeyOpaque":
			continue
		case "expires":
			if f, ok := v.(float64); !ok || f <= 0 {
				continue
			}
		}
		p[k] = v
	}
	return p
}

// missingCookies names the wanted cookies (by domain, path and name) that
// have is missing or holds with another value.
func missingCookies(want, have []cookie) []string {
	key := func(c cookie) string { return fmt.Sprint(c["domain"], c["path"], "|", c["name"]) }
	got := map[string]any{}
	for _, c := range have {
		got[key(c)] = c["value"]
	}
	var missing []string
	for _, c := range want {
		if v, ok := got[key(c)]; !ok || v != c["value"] {
			missing = append(missing, fmt.Sprint(c["name"], " (", c["domain"], ")"))
		}
	}
	return missing
}

// NormalizeDomains lowercases the domains and drops schemes, paths and
// leading dots, so "https://x.com/home" becomes "x.com".
func NormalizeDomains(args []string) ([]string, error) {
	var out []string
	for _, a := range args {
		a = strings.ToLower(strings.TrimSpace(a))
		if i := strings.Index(a, "://"); i >= 0 {
			a = a[i+3:]
		}
		a, _, _ = strings.Cut(a, "/")
		a = strings.Trim(a, ".")
		if a == "" || !strings.Contains(a, ".") {
			return nil, fmt.Errorf("%q is not a domain", a)
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, errors.New("name at least one domain, such as x.com")
	}
	return out, nil
}

// ImportCookies copies the cookies of the domains from the owner's Chrome
// into the agent profile and returns how many it copied. Chrome asks the
// owner to allow the connection, so ctx should allow time for that, and
// this must run in the logged-in desktop session (Chrome refuses
// connections from SSH).
func ImportCookies(ctx context.Context, chrome Chrome, domains []string) (int, error) {
	endpoint, err := ownerChromeEndpoint()
	if err != nil {
		return 0, err
	}
	owner, err := dialCDP(ctx, endpoint)
	if err != nil {
		if strings.Contains(err.Error(), "connection refused") {
			return 0, errors.New(errDebuggingOff)
		}
		if strings.Contains(err.Error(), "403") {
			return 0, errors.New("your Chrome refused the connection: run this in Terminal on this computer's own screen (not over SSH), and click Allow when Chrome asks")
		}
		return 0, fmt.Errorf("your Chrome: %w", err)
	}
	var got struct {
		Cookies []cookie `json:"cookies"`
	}
	err = owner.call(ctx, "", "Storage.getCookies", nil, &got)
	owner.close()
	if err != nil {
		return 0, fmt.Errorf("read your Chrome's cookies: %w", err)
	}
	var params []cookie
	for _, c := range got.Cookies {
		if matchesDomain(c, domains) {
			params = append(params, cookieParam(c))
		}
	}
	if len(params) == 0 {
		return 0, fmt.Errorf("your Chrome has no cookies for %s; sign in there first", strings.Join(domains, ", "))
	}

	agentEndpoint, err := chrome.Ensure(ctx)
	if err != nil {
		return 0, err
	}
	agent, err := dialCDP(ctx, agentEndpoint)
	if err != nil {
		return 0, err
	}
	defer agent.close()
	if err := agent.call(ctx, "", "Storage.setCookies", map[string]any{"cookies": params}, nil); err != nil {
		return 0, fmt.Errorf("write the agent browser's cookies: %w", err)
	}
	// Chrome drops cookies it rejects without an error, so read them back.
	var back struct {
		Cookies []cookie `json:"cookies"`
	}
	if err := agent.call(ctx, "", "Storage.getCookies", nil, &back); err != nil {
		return 0, fmt.Errorf("check the agent browser's cookies: %w", err)
	}
	if missing := missingCookies(params, back.Cookies); len(missing) > 0 {
		return 0, fmt.Errorf("the agent browser did not keep %d of %d cookies: %s", len(missing), len(params), strings.Join(missing, ", "))
	}
	return len(params), nil
}

// ImportTimeout is how long ImportCookies waits, mostly for the owner to
// click Allow in Chrome.
const ImportTimeout = 2 * time.Minute
