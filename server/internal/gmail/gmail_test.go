package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"strings"
	"testing"
)

func TestBuildEncodesHeadersAndBody(t *testing.T) {
	raw, err := Outgoing{
		From: "me@example.com", To: "王小明 <wang@example.com>, b@example.com",
		Subject: "周报 weekly", Body: "你好\nline two", InReplyTo: "<a@x>", References: "<a@x>",
	}.Build()
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if got := DecodeHeader(msg.Header.Get("Subject")); got != "周报 weekly" {
		t.Fatalf("subject %q", got)
	}
	to, err := msg.Header.AddressList("To")
	if err != nil || len(to) != 2 || to[0].Name != "王小明" {
		t.Fatalf("to %v %v", to, err)
	}
	if msg.Header.Get("In-Reply-To") != "<a@x>" {
		t.Fatal("missing In-Reply-To")
	}
	b, _ := io.ReadAll(msg.Body)
	body, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(b), "\r\n", ""))
	if err != nil || string(body) != "你好\r\nline two" {
		t.Fatalf("body %q %v", body, err)
	}
}

func TestBuildRejectsHeaderInjection(t *testing.T) {
	if _, err := (Outgoing{To: "a@example.com", Subject: "hi\r\nBcc: evil@example.com"}).Build(); err == nil {
		t.Fatal("expected an error for a subject with a line break")
	}
	if _, err := (Outgoing{To: "not an address"}).Build(); err == nil {
		t.Fatal("expected an error for a bad address")
	}
	if _, err := (Outgoing{Subject: "x"}).Build(); err == nil {
		t.Fatal("expected an error without recipients")
	}
}

func TestBodyPrefersPlainTextAndListsAttachments(t *testing.T) {
	enc := func(s string) string { return base64.URLEncoding.EncodeToString([]byte(s)) }
	var m Message
	m.Payload.MimeType = "multipart/mixed"
	alt := Part{MimeType: "multipart/alternative"}
	html := Part{MimeType: "text/html"}
	html.Body.Data = enc("<p>Hello <b>there</b></p><p>Bye &amp; thanks</p>")
	alt.Parts = []Part{html}
	att := Part{MimeType: "application/pdf", Filename: "a.pdf"}
	att.Body.Size = 1234
	m.Payload.Parts = []Part{alt, att}
	text, atts := m.Body()
	if text != "Hello there\nBye & thanks" {
		t.Fatalf("html text %q", text)
	}
	if len(atts) != 1 || atts[0].Filename != "a.pdf" {
		t.Fatalf("attachments %+v", atts)
	}
	plain := Part{MimeType: "text/plain"}
	plain.Body.Data = enc("plain body")
	m.Payload.Parts[0].Parts = append(m.Payload.Parts[0].Parts, plain)
	if text, _ := m.Body(); text != "plain body" {
		t.Fatalf("plain text %q", text)
	}
}

func TestTokenExchangeAndRevokedRefresh(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("client_secret") != "secret" {
			t.Errorf("client secret %q", r.Form.Get("client_secret"))
		}
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "refresh_token": "rt", "expires_in": 3600, "scope": Scope})
		default:
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
		}
	}))
	defer srv.Close()
	c := &Client{ClientID: "id", ClientSecret: "secret", TokenURL: srv.URL, AuthURL: "https://auth.example/x"}
	tok, err := c.Exchange(context.Background(), "code", "https://bot/cb")
	if err != nil || tok.RefreshToken != "rt" || !tok.HasScope(Scope) || tok.Expiry.IsZero() {
		t.Fatalf("exchange %+v %v", tok, err)
	}
	if _, err := c.Refresh(context.Background(), "rt"); !errors.Is(err, ErrRevoked) {
		t.Fatalf("refresh error %v", err)
	}
	u, _ := url.Parse(c.AuthCodeURL("st", "https://bot/cb", ""))
	q := u.Query()
	if q.Get("access_type") != "offline" || q.Get("prompt") != "consent" || q.Get("state") != "st" || q.Get("scope") != Scope {
		t.Fatalf("auth url %s", u)
	}
}

func TestAPIUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"emailAddress": "me@example.com"})
	}))
	defer srv.Close()
	c := &Client{APIURL: srv.URL + "/"}
	if _, err := c.Profile(context.Background(), "bad"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("got %v", err)
	}
	if email, err := c.Profile(context.Background(), "good"); err != nil || email != "me@example.com" {
		t.Fatalf("profile %q %v", email, err)
	}
}

func TestReplyAddress(t *testing.T) {
	for in, want := range map[string]string{
		"Ann <ann@example.com>":                          "Ann <ann@example.com>",
		"Smith, John <john@example.com>":                 "john@example.com",
		"=?UTF-8?B?546L?= <wang@example.com>":            "王 <wang@example.com>",
		"broken \"name <a@example.com>, <b@example.com>": "a@example.com, b@example.com",
	} {
		if got := ReplyAddress(in); got != want {
			t.Errorf("ReplyAddress(%q) = %q, want %q", in, got, want)
		}
	}
}
