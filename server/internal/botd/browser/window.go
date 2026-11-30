package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// ErrNoPage means the agent Chrome is not running or has no web page open.
var ErrNoPage = errors.New("the agent browser has no page open")

type pageInfo struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

// OpenWindow starts Chrome if needed and shows a new window, so the owner
// can sign in to sites in the agents' shared profile.
func OpenWindow(ctx context.Context, chrome Chrome) error {
	endpoint, err := chrome.Ensure(ctx)
	if err != nil {
		return err
	}
	c, err := dialCDP(ctx, endpoint)
	if err != nil {
		return err
	}
	defer c.close()
	var r struct {
		TargetID string `json:"targetId"`
	}
	if err := c.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank", "newWindow": true, "width": 1280, "height": 900}, &r); err != nil {
		return err
	}
	return c.call(ctx, "", "Target.activateTarget", map[string]any{"targetId": r.TargetID}, nil)
}

// frontPage returns the web page used most recently in the agent Chrome.
// Chrome lists targets most recently active first. It never starts Chrome.
func frontPage(ctx context.Context, chrome Chrome) (string, pageInfo, error) {
	port, endpoint, err := chrome.running(ctx)
	if err != nil {
		return "", pageInfo{}, ErrNoPage
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/json/list", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", pageInfo{}, ErrNoPage
	}
	defer res.Body.Close()
	var pages []pageInfo
	if err := json.NewDecoder(res.Body).Decode(&pages); err != nil {
		return "", pageInfo{}, err
	}
	if p, ok := pickFront(pages); ok {
		return endpoint, p, nil
	}
	return "", pageInfo{}, ErrNoPage
}

// pickFront chooses the first web page, skipping blank tabs and Chrome's
// own pages.
func pickFront(pages []pageInfo) (pageInfo, bool) {
	for _, p := range pages {
		if p.Type == "page" && (strings.HasPrefix(p.URL, "http://") || strings.HasPrefix(p.URL, "https://")) {
			return p, true
		}
	}
	return pageInfo{}, false
}

// HasPage reports whether the agent Chrome has a web page open. It never
// starts Chrome, so it is cheap to ask while agents are working.
func HasPage(ctx context.Context, chrome Chrome) bool {
	_, _, err := frontPage(ctx, chrome)
	return err == nil
}

// CaptureFront returns a JPEG of the agent Chrome's most recently used web
// page for the owner's live view. It never starts Chrome or opens a page,
// and it does not bring the page to the front.
func CaptureFront(ctx context.Context, chrome Chrome) ([]byte, error) {
	endpoint, page, err := frontPage(ctx, chrome)
	if err != nil {
		return nil, err
	}
	c, err := dialCDP(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	defer c.close()
	var att struct {
		SessionID string `json:"sessionId"`
	}
	if err := c.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": page.ID, "flatten": true}, &att); err != nil {
		return nil, err
	}
	defer c.call(context.Background(), "", "Target.detachFromTarget", map[string]any{"sessionId": att.SessionID}, nil)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var r struct {
		Data string `json:"data"`
	}
	if err := c.call(ctx, att.SessionID, "Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": 60}, &r); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(r.Data)
}
