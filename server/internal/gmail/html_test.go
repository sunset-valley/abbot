package gmail

import (
	"strings"
	"testing"
)

func TestSanitizeHTML(t *testing.T) {
	in := `<html><head><meta http-equiv="refresh" content="0;url=https://x"><base href="https://evil/">` +
		`<style>.a{color:red}</style><script>alert(1)</script></head><body onload="x()">` +
		`<table bgcolor="#fff" style="width:100%"><tr><td><a href="javascript:alert(1)">j</a> <a href="https://ex.com">ok</a>` +
		`<img src="https://t.example/p.gif" onerror="x()"><form action="https://x"><input name="a"></form>` +
		`<iframe src="https://x"></iframe><object data="x"></object><svg onload="x()"></svg><font color="red">f</font></td></tr></table></body></html>`
	out := SanitizeHTML(in)
	for _, bad := range []string{"<script", "onload", "onerror", "javascript:", "<form", "<input", "<iframe", "<object", "<svg", "<meta", "<base", "refresh"} {
		if strings.Contains(out, bad) {
			t.Errorf("kept %q: %s", bad, out)
		}
	}
	for _, good := range []string{"<style>.a{color:red}</style>", `bgcolor="#fff"`, `style="width:100%"`, `<font color="red">`,
		`href="https://ex.com"`, `target="_blank"`, `src="https://t.example/p.gif"`} {
		if !strings.Contains(out, good) {
			t.Errorf("dropped %q: %s", good, out)
		}
	}
}

func TestInlineImagesAndRemote(t *testing.T) {
	html := `<img src="cid:logo@x"><img src="CID:other">`
	out := InlineImages(html, map[string]string{"logo@x": "data:image/png;base64,AAA="})
	if out != `<img src="data:image/png;base64,AAA="><img src="CID:other">` {
		t.Fatalf("inline: %s", out)
	}
	for html, want := range map[string]bool{
		`<img src="https://t/p.gif">`:              true,
		`<td background='http://x/bg.png'>`:        true,
		`<div style="background:url( //x/a.png)">`: true,
		`<img src="data:image/png;base64,AAA=">`:   false,
		`<a href="https://ex.com">link</a>`:        false,
	} {
		if HasRemoteImages(html) != want {
			t.Errorf("HasRemoteImages(%s) = %v", html, !want)
		}
	}
}

func TestContent(t *testing.T) {
	m := Message{Payload: Part{MimeType: "multipart/mixed", Parts: []Part{
		{MimeType: "multipart/alternative", Parts: []Part{
			{MimeType: "text/plain", Body: struct {
				Size         int    `json:"size"`
				Data         string `json:"data"`
				AttachmentID string `json:"attachmentId"`
			}{Data: "aGkNCnRoZXJl"}},
			{MimeType: "text/html", Body: struct {
				Size         int    `json:"size"`
				Data         string `json:"data"`
				AttachmentID string `json:"attachmentId"`
			}{Data: "PGI-aGk8L2I-"}},
		}},
		{MimeType: "image/png", Filename: "a.png", Headers: []Header{{Name: "Content-ID", Value: "<a@x>"}}},
	}}}
	c := m.Content()
	if c.Plain != "hi\nthere" || c.HTML != "<b>hi</b>" || len(c.Attachments) != 1 || len(c.Inline) != 1 || c.Inline[0].ContentID != "a@x" {
		t.Fatalf("content %+v", c)
	}
}
