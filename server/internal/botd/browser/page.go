package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ErrNoWindow means the agent has not opened the browser yet (or its window
// was closed).
var ErrNoWindow = errors.New("this agent has no browser window yet")

var safeAgentID = regexp.MustCompile(`^[a-z]+_[0-9a-f]{32}$`)

// Page is an agent's window, attached for the duration of one action.
type Page struct {
	c       *cdp
	chrome  Chrome
	agentID string
	target  string
	session string
	unlock  func()
}

type targetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	URL      string `json:"url"`
	OpenerID string `json:"openerId"`
}

// OpenPage attaches to the agent's window. With create it starts Chrome and
// opens a window when needed; without it, it returns ErrNoWindow instead.
// The agent's lock is held until Close, so two turns of one agent (in two
// rooms) take turns with the window instead of fighting over it.
func OpenPage(ctx context.Context, chrome Chrome, agentID string, create bool) (*Page, error) {
	if !safeAgentID.MatchString(agentID) {
		return nil, fmt.Errorf("invalid agent id %q", agentID)
	}
	var endpoint string
	var err error
	if create {
		endpoint, err = chrome.Ensure(ctx)
	} else {
		endpoint, err = chrome.Endpoint(ctx)
		if err != nil {
			err = ErrNoWindow
		}
	}
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(chrome.stateDir(), 0o700); err != nil {
		return nil, err
	}
	lockCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	unlock, err := lockFile(lockCtx, filepath.Join(chrome.stateDir(), "agent-"+agentID+".lock"))
	if err != nil {
		return nil, err
	}
	c, err := dialCDP(ctx, endpoint)
	if err != nil {
		unlock()
		return nil, err
	}
	p := &Page{c: c, chrome: chrome, agentID: agentID, unlock: unlock}
	if err := p.attach(ctx, create); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// Close detaches and releases the agent's lock. The window stays open, so
// the agent finds its tabs where it left them on the next turn.
func (p *Page) Close() {
	p.c.close()
	p.unlock()
}

func (p *Page) targets(ctx context.Context) ([]targetInfo, error) {
	var r struct {
		TargetInfos []targetInfo `json:"targetInfos"`
	}
	err := p.c.call(ctx, "", "Target.getTargets", nil, &r)
	return r.TargetInfos, err
}

func (p *Page) attach(ctx context.Context, create bool) error {
	saved := loadWindows(p.chrome)[p.agentID]
	targets, err := p.targets(ctx)
	if err != nil {
		return err
	}
	for _, t := range targets {
		if t.TargetID == saved && t.Type == "page" {
			p.target = saved
		}
	}
	if p.target == "" {
		if !create {
			return ErrNoWindow
		}
		var r struct {
			TargetID string `json:"targetId"`
		}
		// A new window in the default context shares the profile's cookies.
		if err := p.c.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank", "newWindow": true, "width": 1280, "height": 900}, &r); err != nil {
			return err
		}
		p.target = r.TargetID
		if err := saveWindow(p.chrome, p.agentID, p.target); err != nil {
			return err
		}
	}
	return p.attachTo(ctx, p.target)
}

func (p *Page) attachTo(ctx context.Context, target string) error {
	var r struct {
		SessionID string `json:"sessionId"`
	}
	if err := p.c.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target, "flatten": true}, &r); err != nil {
		return err
	}
	p.session = r.SessionID
	return nil
}

// eval runs JavaScript in the page and decodes its JSON-able value.
func (p *Page) eval(ctx context.Context, expr string, out any) error {
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err := p.c.call(ctx, p.session, "Runtime.evaluate", map[string]any{
		"expression": expr, "returnByValue": true, "awaitPromise": true,
	}, &r)
	if err != nil {
		return err
	}
	if e := r.ExceptionDetails; e != nil {
		msg := e.Text
		if e.Exception != nil && e.Exception.Description != "" {
			msg = e.Exception.Description
		}
		return errors.New(strings.SplitN(msg, "\n", 2)[0])
	}
	if out != nil && len(r.Result.Value) > 0 {
		return json.Unmarshal(r.Result.Value, out)
	}
	return nil
}

// waitLoad waits for the document to finish loading, up to timeout. Errors
// while a navigation swaps documents are expected and ignored.
func (p *Page) waitLoad(ctx context.Context, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		var state string
		if p.eval(ctx, "document.readyState", &state) == nil && state == "complete" {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Info is where the page is.
type Info struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

func (p *Page) Info(ctx context.Context) Info {
	var i Info
	p.eval(ctx, "({title: document.title, url: location.href})", &i)
	return i
}

// Navigate opens an http(s) URL in the agent's tab.
func (p *Page) Navigate(ctx context.Context, raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("only http and https URLs can be opened")
	}
	var r struct {
		ErrorText string `json:"errorText"`
	}
	if err := p.c.call(ctx, p.session, "Page.navigate", map[string]any{"url": u.String()}, &r); err != nil {
		return err
	}
	if r.ErrorText != "" {
		return errors.New("could not open the page: " + r.ErrorText)
	}
	p.waitLoad(ctx, 20*time.Second)
	return nil
}

// Snapshot is a text view of the page: its interactive elements, numbered so
// actions can refer to them, and its visible text.
type Snapshot struct {
	Title    string   `json:"title"`
	URL      string   `json:"url"`
	Scroll   string   `json:"scroll"`
	Elements []string `json:"elements"`
	Text     string   `json:"text"`
}

// snapshotJS tags interactive elements with data-bot-ref. Refs stay stable
// for an element across snapshots while the document lives. Password values
// are never read.
const snapshotJS = `(() => {
  const sel = 'a[href],button,input,select,textarea,summary,[role=button],[role=link],[role=checkbox],[role=radio],[role=tab],[role=menuitem],[role=option],[role=combobox],[role=textbox],[role=switch],[contenteditable=""],[contenteditable=true],[onclick]';
  let n = window.__botRef || 0;
  const out = [];
  for (const el of document.querySelectorAll(sel)) {
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) continue;
    const st = getComputedStyle(el);
    if (st.visibility === 'hidden' || st.display === 'none') continue;
    let ref = el.getAttribute('data-bot-ref');
    if (!ref) { ref = String(++n); el.setAttribute('data-bot-ref', ref); }
    const tag = el.tagName.toLowerCase();
    let kind = el.getAttribute('role') || (tag === 'a' ? 'link' : tag);
    if (tag === 'input') kind = 'input:' + (el.type || 'text');
    const name = (el.getAttribute('aria-label') || el.innerText || el.placeholder || el.title || el.alt || el.name || '')
      .trim().replace(/\s+/g, ' ').slice(0, 80);
    let extra = '';
    if (tag === 'a') extra += ' -> ' + (el.getAttribute('href') || '').slice(0, 100);
    if (el.type === 'checkbox' || el.type === 'radio') extra += el.checked ? ' [checked]' : ' [unchecked]';
    if ((tag === 'input' || tag === 'textarea' || tag === 'select') && el.type !== 'password' && el.value)
      extra += ' value="' + String(el.value).slice(0, 60) + '"';
    if (el.disabled) extra += ' [disabled]';
    if (r.bottom < 0 || r.top > innerHeight) extra += ' (offscreen)';
    out.push('[' + ref + '] ' + kind + ' "' + name + '"' + extra);
    if (out.length >= 300) break;
  }
  window.__botRef = n;
  const text = (document.body ? document.body.innerText : '').replace(/\n\s*\n\s*\n+/g, '\n\n').slice(0, 8000);
  const max = Math.max(0, document.documentElement.scrollHeight - innerHeight);
  return {title: document.title, url: location.href, scroll: Math.round(scrollY) + ' of ' + Math.round(max) + ' px', elements: out, text};
})()`

func (p *Page) Snapshot(ctx context.Context) (Snapshot, error) {
	var s Snapshot
	err := p.eval(ctx, snapshotJS, &s)
	return s, err
}

// Format renders a snapshot for an agent.
func (s Snapshot) Format() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Page: %s\nURL: %s\nScrolled: %s\n\nInteractive elements (use the number as ref):\n", s.Title, s.URL, s.Scroll)
	if len(s.Elements) == 0 {
		b.WriteString("(none)\n")
	}
	for _, e := range s.Elements {
		b.WriteString(e + "\n")
	}
	b.WriteString("\nVisible text:\n" + s.Text)
	return b.String()
}

// point scrolls an element into view and returns its center.
func (p *Page) point(ctx context.Context, ref string) (float64, float64, error) {
	if !regexp.MustCompile(`^\d+$`).MatchString(ref) {
		return 0, 0, errors.New("ref must be a number from browser_snapshot")
	}
	var r *struct{ X, Y float64 }
	err := p.eval(ctx, `(() => {
  const el = document.querySelector('[data-bot-ref="`+ref+`"]');
  if (!el) return null;
  el.scrollIntoView({block: 'center', inline: 'center'});
  const r = el.getBoundingClientRect();
  return {X: r.left + r.width / 2, Y: r.top + r.height / 2};
})()`, &r)
	if err != nil {
		return 0, 0, err
	}
	if r == nil {
		return 0, 0, fmt.Errorf("no element with ref %s; take a new browser_snapshot", ref)
	}
	return r.X, r.Y, nil
}

// Click clicks an element like a person would. If the click opens a new tab,
// the agent continues in that tab.
func (p *Page) Click(ctx context.Context, ref string) error {
	x, y, err := p.point(ctx, ref)
	if err != nil {
		return err
	}
	before, _ := p.targets(ctx)
	for _, typ := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		ev := map[string]any{"type": typ, "x": x, "y": y, "button": "left", "clickCount": 1}
		if typ == "mouseMoved" {
			ev["button"] = "none"
		}
		if err := p.c.call(ctx, p.session, "Input.dispatchMouseEvent", ev, nil); err != nil {
			return err
		}
	}
	time.Sleep(400 * time.Millisecond)
	p.followNewTab(ctx, before)
	p.waitLoad(ctx, 10*time.Second)
	return nil
}

func (p *Page) followNewTab(ctx context.Context, before []targetInfo) {
	seen := map[string]bool{}
	for _, t := range before {
		seen[t.TargetID] = true
	}
	after, err := p.targets(ctx)
	if err != nil {
		return
	}
	for _, t := range after {
		if t.Type == "page" && !seen[t.TargetID] && t.OpenerID == p.target {
			if p.attachTo(ctx, t.TargetID) == nil {
				p.target = t.TargetID
				saveWindow(p.chrome, p.agentID, t.TargetID)
			}
			return
		}
	}
}

// Type focuses an element and types text into it, replacing what is there
// unless appending. With submit it presses Enter afterwards.
func (p *Page) Type(ctx context.Context, ref, text string, submit, appendText bool) error {
	if _, _, err := p.point(ctx, ref); err != nil {
		return err
	}
	clear := "true"
	if appendText {
		clear = "false"
	}
	var ok bool
	if err := p.eval(ctx, `(() => {
  const el = document.querySelector('[data-bot-ref="`+ref+`"]');
  if (!el) return false;
  el.focus();
  if (`+clear+`) {
    if (typeof el.select === 'function') el.select();
    else document.execCommand('selectAll');
  }
  return true;
})()`, &ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no element with ref %s; take a new browser_snapshot", ref)
	}
	if err := p.c.call(ctx, p.session, "Input.insertText", map[string]any{"text": text}, nil); err != nil {
		return err
	}
	if submit {
		return p.Press(ctx, "Enter")
	}
	return nil
}

var keys = map[string]struct {
	code string
	vk   int
	text string
}{
	"Enter": {"Enter", 13, "\r"}, "Tab": {"Tab", 9, ""}, "Escape": {"Escape", 27, ""},
	"Backspace": {"Backspace", 8, ""}, "Delete": {"Delete", 46, ""}, "Space": {"Space", 32, " "},
	"ArrowUp": {"ArrowUp", 38, ""}, "ArrowDown": {"ArrowDown", 40, ""},
	"ArrowLeft": {"ArrowLeft", 37, ""}, "ArrowRight": {"ArrowRight", 39, ""},
	"PageUp": {"PageUp", 33, ""}, "PageDown": {"PageDown", 34, ""}, "Home": {"Home", 36, ""}, "End": {"End", 35, ""},
}

// KeyNames lists the keys Press accepts.
func KeyNames() []string {
	return []string{"Enter", "Tab", "Escape", "Backspace", "Delete", "Space", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "PageUp", "PageDown", "Home", "End"}
}

// Press presses one key in the focused element.
func (p *Page) Press(ctx context.Context, key string) error {
	k, ok := keys[key]
	if !ok {
		return fmt.Errorf("unknown key %q; use one of %s", key, strings.Join(KeyNames(), ", "))
	}
	name := key
	if key == "Space" {
		name = " "
	}
	down := map[string]any{"type": "keyDown", "key": name, "code": k.code, "windowsVirtualKeyCode": k.vk}
	if k.text != "" {
		down["text"] = k.text
	}
	if err := p.c.call(ctx, p.session, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	if err := p.c.call(ctx, p.session, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": name, "code": k.code, "windowsVirtualKeyCode": k.vk}, nil); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	p.waitLoad(ctx, 10*time.Second)
	return nil
}

// Scroll scrolls the page (or the scrollable area under its center) by most
// of a screen.
func (p *Page) Scroll(ctx context.Context, down bool) error {
	var v struct{ W, H float64 }
	if err := p.eval(ctx, "({W: innerWidth, H: innerHeight})", &v); err != nil {
		return err
	}
	dy := v.H * 0.8
	if !down {
		dy = -dy
	}
	err := p.c.call(ctx, p.session, "Input.dispatchMouseEvent", map[string]any{
		"type": "mouseWheel", "x": v.W / 2, "y": v.H / 2, "deltaX": 0, "deltaY": dy,
	}, nil)
	time.Sleep(300 * time.Millisecond)
	return err
}

// Back goes back in the tab's history.
func (p *Page) Back(ctx context.Context) error {
	if err := p.eval(ctx, "history.back()", nil); err != nil {
		return err
	}
	time.Sleep(400 * time.Millisecond)
	p.waitLoad(ctx, 10*time.Second)
	return nil
}

// Screenshot captures the visible part of the page. JPEG is smaller for the
// owner's live view; PNG keeps detail for files.
func (p *Page) Screenshot(ctx context.Context, jpeg bool) ([]byte, error) {
	params := map[string]any{"format": "png"}
	if jpeg {
		params = map[string]any{"format": "jpeg", "quality": 60}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var r struct {
		Data string `json:"data"`
	}
	if err := p.c.call(ctx, p.session, "Page.captureScreenshot", params, &r); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(r.Data)
}

// BringToFront shows the agent's tab and focuses its window.
func (p *Page) BringToFront(ctx context.Context) error {
	return p.c.call(ctx, p.session, "Page.bringToFront", nil, nil)
}

// windows.json maps agent ID to the target ID of its tab.
func windowsPath(c Chrome) string { return filepath.Join(c.stateDir(), "windows.json") }

func loadWindows(c Chrome) map[string]string {
	m := map[string]string{}
	if data, err := os.ReadFile(windowsPath(c)); err == nil {
		json.Unmarshal(data, &m)
	}
	return m
}

func saveWindow(c Chrome, agentID, target string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	unlock, err := lockFile(ctx, filepath.Join(c.stateDir(), "windows.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	m := loadWindows(c)
	m[agentID] = target
	data, _ := json.MarshalIndent(m, "", "  ")
	tmp := windowsPath(c) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, windowsPath(c))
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

// HasWindow reports whether the agent's window is open. It never starts
// Chrome, opens a window, or waits for the agent's lock, so it is cheap to
// ask while the agent is working.
func HasWindow(ctx context.Context, chrome Chrome, agentID string) (bool, error) {
	saved := loadWindows(chrome)[agentID]
	if saved == "" {
		return false, nil
	}
	endpoint, err := chrome.Endpoint(ctx)
	if err != nil {
		return false, nil // Chrome is not running
	}
	c, err := dialCDP(ctx, endpoint)
	if err != nil {
		return false, err
	}
	defer c.close()
	var r struct {
		TargetInfos []targetInfo `json:"targetInfos"`
	}
	if err := c.call(ctx, "", "Target.getTargets", nil, &r); err != nil {
		return false, err
	}
	for _, t := range r.TargetInfos {
		if t.TargetID == saved && t.Type == "page" {
			return true, nil
		}
	}
	return false, nil
}

// CaptureAgent returns a JPEG of an agent's window for the owner's live
// view. It never starts Chrome or opens a window.
func CaptureAgent(ctx context.Context, chrome Chrome, agentID string) ([]byte, error) {
	p, err := OpenPage(ctx, chrome, agentID, false)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	return p.Screenshot(ctx, true)
}
