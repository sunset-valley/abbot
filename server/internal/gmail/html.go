package gmail

import (
	"regexp"
	"strings"
	"sync"

	"github.com/microcosm-cc/bluemonday"
)

// Inline is an image part an HTML body shows by Content-ID (cid:).
type Inline struct {
	ContentID    string // without the angle brackets
	MimeType     string
	Data         string // base64url, when Gmail sent it inline
	AttachmentID string // otherwise fetch it with Attachment
	Size         int
}

// Content is a message's body parts.
type Content struct {
	Plain       string // the text/plain part, CRLFs made LFs
	HTML        string // the raw text/html part
	Attachments []Attachment
	Inline      []Inline
}

// Content returns the message's text and HTML parts, its attachments and
// the images its HTML shows inline.
func (m *Message) Content() Content {
	var c Content
	var walk func(p *Part)
	walk = func(p *Part) {
		if cid := strings.Trim(p.Header("Content-ID"), "<> "); cid != "" && strings.HasPrefix(p.MimeType, "image/") {
			c.Inline = append(c.Inline, Inline{ContentID: cid, MimeType: p.MimeType, Data: p.Body.Data, AttachmentID: p.Body.AttachmentID, Size: p.Body.Size})
		}
		if p.Filename != "" {
			c.Attachments = append(c.Attachments, Attachment{Filename: p.Filename, MimeType: p.MimeType, Size: p.Body.Size})
			return
		}
		switch {
		case p.MimeType == "text/plain" && c.Plain == "":
			c.Plain = strings.TrimSpace(strings.ReplaceAll(decodeData(p.Body.Data), "\r\n", "\n"))
		case p.MimeType == "text/html" && c.HTML == "":
			c.HTML = decodeData(p.Body.Data)
		}
		for i := range p.Parts {
			walk(&p.Parts[i])
		}
	}
	walk(&m.Payload)
	return c
}

// Text is the content as readable text: the plain part, or the HTML as
// text.
func (c Content) Text() string {
	if strings.TrimSpace(c.Plain) != "" {
		return c.Plain
	}
	return HTMLText(c.HTML)
}

var (
	policyOnce sync.Once
	policy     *bluemonday.Policy
)

// mailPolicy keeps what email layouts use (tables, inline styles, style
// blocks, fonts, images) and drops anything that runs or submits: scripts,
// event handlers, forms, frames, embeds, meta and base tags, and
// javascript: links. The web app also shows the result in a sandboxed
// frame with scripts off, so this is the second layer, not the only one.
func mailPolicy() *bluemonday.Policy {
	policyOnce.Do(func() {
		p := bluemonday.UGCPolicy()
		p.AllowElements("style", "font", "center", "span", "div", "small", "big", "u", "s", "strike", "hr", "caption")
		p.AllowUnsafe(true) // keeps <style> contents; nothing in them can run inside the frame
		p.AllowAttrs("style", "class", "id", "dir", "lang", "title", "align", "valign", "bgcolor", "background",
			"width", "height", "border", "cellpadding", "cellspacing", "color", "face", "size", "colspan", "rowspan").Globally()
		p.AllowAttrs("type", "media").OnElements("style")
		p.AllowAttrs("src", "alt", "width", "height").OnElements("img")
		p.AllowURLSchemes("http", "https", "mailto", "cid", "data")
		p.AllowDataURIImages()
		p.RequireNoFollowOnLinks(false)
		p.RequireNoReferrerOnLinks(true)
		p.AddTargetBlankToFullyQualifiedLinks(true)
		policy = p
	})
	return policy
}

// SanitizeHTML makes an email's HTML safe to show in the web app's mail
// frame.
func SanitizeHTML(s string) string {
	return mailPolicy().Sanitize(s)
}

var reCID = regexp.MustCompile(`(?i)cid:([^"'\s)>]+)`)

// InlineImages replaces cid: references with the data: URLs given by
// Content-ID; unknown ones are left (the frame's CSP blocks them).
func InlineImages(html string, dataURLs map[string]string) string {
	if len(dataURLs) == 0 {
		return html
	}
	return reCID.ReplaceAllStringFunc(html, func(s string) string {
		if u, ok := dataURLs[s[4:]]; ok {
			return u
		}
		return s
	})
}

var reRemote = regexp.MustCompile(`(?i)(src|background)\s*=\s*["']?\s*(https?:)?//|url\(\s*["']?\s*(https?:)?//`)

// HasRemoteImages reports whether the HTML loads anything from the web,
// which the frame blocks until the owner shows images.
func HasRemoteImages(html string) bool {
	return reRemote.MatchString(html)
}
