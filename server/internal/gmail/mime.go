package gmail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"mime"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

// Outgoing is a plain-text email to send or save as a draft.
type Outgoing struct {
	From       string
	To, Cc     string // comma-separated addresses
	Bcc        string
	Subject    string
	Body       string
	InReplyTo  string // the Message-ID replied to
	References string
}

// addressList checks a header's addresses and formats them, encoding
// non-ASCII names.
func addressList(field, s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	list, err := mail.ParseAddressList(s)
	if err != nil {
		return "", fmt.Errorf("%s: %v", field, err)
	}
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = a.String()
	}
	return strings.Join(out, ", "), nil
}

func noBreaks(field, s string) error {
	if strings.ContainsAny(s, "\r\n") {
		return fmt.Errorf("%s must be one line", field)
	}
	return nil
}

// Build formats the message as RFC 5322 with a UTF-8 text body.
func (o Outgoing) Build() ([]byte, error) {
	for field, v := range map[string]string{"subject": o.Subject, "in_reply_to": o.InReplyTo, "references": o.References} {
		if err := noBreaks(field, v); err != nil {
			return nil, err
		}
	}
	var h bytes.Buffer
	add := func(name, value string) {
		if value != "" {
			h.WriteString(name + ": " + value + "\r\n")
		}
	}
	from, err := addressList("from", o.From)
	if err != nil {
		return nil, err
	}
	to, err := addressList("to", o.To)
	if err != nil {
		return nil, err
	}
	cc, err := addressList("cc", o.Cc)
	if err != nil {
		return nil, err
	}
	bcc, err := addressList("bcc", o.Bcc)
	if err != nil {
		return nil, err
	}
	if to == "" && cc == "" && bcc == "" {
		return nil, errors.New("give at least one recipient")
	}
	add("From", from)
	add("To", to)
	add("Cc", cc)
	add("Bcc", bcc)
	add("Subject", mime.BEncoding.Encode("UTF-8", o.Subject))
	add("Date", time.Now().Format(time.RFC1123Z))
	add("In-Reply-To", o.InReplyTo)
	add("References", o.References)
	add("MIME-Version", "1.0")
	add("Content-Type", `text/plain; charset="UTF-8"`)
	add("Content-Transfer-Encoding", "base64")
	h.WriteString("\r\n")
	body := strings.ReplaceAll(strings.ReplaceAll(o.Body, "\r\n", "\n"), "\n", "\r\n")
	enc := base64.StdEncoding.EncodeToString([]byte(body))
	for len(enc) > 76 {
		h.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	h.WriteString(enc + "\r\n")
	return h.Bytes(), nil
}

// ReplyAddress makes a From or Reply-To header usable as a recipient: as it
// is when it parses, else the bare addresses in angle brackets.
func ReplyAddress(h string) string {
	h = DecodeHeader(h)
	if _, err := mail.ParseAddressList(h); err == nil {
		return h
	}
	var out []string
	for _, m := range reAngle.FindAllStringSubmatch(h, -1) {
		out = append(out, m[1])
	}
	if len(out) == 0 {
		return strings.TrimSpace(h)
	}
	return strings.Join(out, ", ")
}

var reAngle = regexp.MustCompile(`<([^<>\s]+@[^<>\s]+)>`)

// ReplySubject prefixes "Re: " unless the subject already has it.
func ReplySubject(s string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), "re:") {
		return s
	}
	return "Re: " + s
}

func decodeData(s string) string {
	b, err := base64.URLEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
		if err != nil {
			return ""
		}
	}
	return string(b)
}

// Attachment names a file attached to a message.
type Attachment struct {
	Filename string
	MimeType string
	Size     int
}

// Body returns the message's text (the text/plain part, or the HTML part
// as text) and its attachments.
func (m *Message) Body() (string, []Attachment) {
	var plain, htmlText string
	var atts []Attachment
	var walk func(p *Part)
	walk = func(p *Part) {
		if p.Filename != "" {
			atts = append(atts, Attachment{Filename: p.Filename, MimeType: p.MimeType, Size: p.Body.Size})
			return
		}
		switch {
		case p.MimeType == "text/plain" && plain == "":
			plain = decodeData(p.Body.Data)
		case p.MimeType == "text/html" && htmlText == "":
			htmlText = decodeData(p.Body.Data)
		}
		for i := range p.Parts {
			walk(&p.Parts[i])
		}
	}
	walk(&m.Payload)
	if strings.TrimSpace(plain) != "" {
		return strings.TrimSpace(strings.ReplaceAll(plain, "\r\n", "\n")), atts
	}
	return HTMLText(htmlText), atts
}

var (
	reDrop   = regexp.MustCompile(`(?is)<(script|style|head)\b.*?</(script|style|head)>`)
	reBreak  = regexp.MustCompile(`(?i)<(br|/p|/div|/tr|/h[1-6]|/li)\b[^>]*>`)
	reTag    = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpaces = regexp.MustCompile(`[ \t\x{00a0}]+`)
	reBlank  = regexp.MustCompile(`\n\s*\n+`)
)

// HTMLText turns an HTML email into readable text.
func HTMLText(s string) string {
	s = reDrop.ReplaceAllString(s, "")
	s = reBreak.ReplaceAllString(s, "\n")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reSpaces.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.TrimSpace(reBlank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// DecodeHeader decodes RFC 2047 words in a header value.
func DecodeHeader(s string) string {
	d, err := new(mime.WordDecoder).DecodeHeader(s)
	if err != nil {
		return s
	}
	return d
}
