package slack

import (
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sunset-valley/abbot/server/internal/store"
)

var (
	slackLabeled = regexp.MustCompile(`<((?:https?|mailto):[^|>]+)\|([^>]+)>`)
	slackBare    = regexp.MustCompile(`<((?:https?|mailto):[^>]+)>`)
	slackSpecial = regexp.MustCompile(`<[@#!][^>]*>`)
)

// FromSlack turns Slack message markup into the plain text rooms use. Agent
// mentions are plain "@name" text in both, since agents are not Slack users.
func FromSlack(text string) string {
	text = slackLabeled.ReplaceAllString(text, "$2 ($1)")
	text = slackBare.ReplaceAllString(text, "$1")
	text = slackSpecial.ReplaceAllStringFunc(text, func(s string) string {
		if _, label, ok := strings.Cut(strings.Trim(s, "<>"), "|"); ok {
			return label
		}
		return ""
	})
	text = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(text)
	return strings.TrimSpace(text)
}

var (
	mdLink    = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	mdBold    = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	mdHeading = regexp.MustCompile(`(?m)^#{1,6}\s+(.+)$`)
	mdStrike  = regexp.MustCompile(`~~([^~\n]+)~~`)
)

// ToSlack converts the common Markdown agents write into Slack mrkdwn. Links
// to room files have no URL Slack can open, so they become code-styled paths.
func ToSlack(md string) string {
	text := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(md)
	text = mdLink.ReplaceAllStringFunc(text, func(s string) string {
		m := mdLink.FindStringSubmatch(s)
		label, target := m[1], m[2]
		if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
			return "<" + target + "|" + label + ">"
		}
		return label + " (`" + target + "`)"
	})
	text = mdBold.ReplaceAllString(text, "*$1*")
	text = mdHeading.ReplaceAllString(text, "*$1*")
	text = mdStrike.ReplaceAllString(text, "~$1~")
	return text
}

// Render is a room message as Slack text, including its state.
func Render(m store.Message) string {
	text := ToSlack(m.Body)
	if cards := m.CardsText(); cards != "" {
		// Plain text: sender, subject and summary come from outside mail.
		cards = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(cards)
		text = strings.TrimSpace(text + "\n\n" + cards)
	}
	if m.AuthorKind == "owner" && len(m.Files) > 0 {
		names := make([]string, len(m.Files))
		for i, f := range m.Files {
			names[i] = path.Base(f)
		}
		text = strings.TrimSpace(text + "\n📎 " + strings.Join(names, ", "))
	}
	switch m.Status {
	case store.StatusStreaming:
		if strings.TrimSpace(text) == "" {
			text = "_thinking…_"
		} else {
			text += " …"
		}
	case store.StatusFailed:
		note := "_Failed"
		if m.Error != "" {
			note += ": " + ToSlack(m.Error)
		}
		text = strings.TrimSpace(text + "\n" + note + "_")
	case store.StatusCancelled:
		text = strings.TrimSpace(text + "\n_Stopped_")
	}
	if len(text) > maxText {
		text = Truncate(text, maxText) + "\n_(cut; see the web app for the rest)_"
	}
	return text
}

// Truncate cuts s to at most n bytes without splitting a UTF-8 character.
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
