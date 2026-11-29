package document

import (
	"math"
	"strings"
	"testing"
)

func TestReadPositionUpdateValid(t *testing.T) {
	anchor := func(value string) *string { return &value }
	base := ReadPositionUpdate{AccountID: "account", DocumentID: "document", Progress: 0.5}
	cases := []struct {
		name   string
		change func(*ReadPositionUpdate)
		want   bool
	}{
		{"progress only", func(*ReadPositionUpdate) {}, true},
		{"anchor and offset", func(u *ReadPositionUpdate) { u.Anchor, u.AnchorOffset = anchor("block-1"), 0.25 }, true},
		{"bounds are inclusive", func(u *ReadPositionUpdate) { u.Progress, u.AnchorOffset = 1, 0 }, true},
		{"missing account", func(u *ReadPositionUpdate) { u.AccountID = "" }, false},
		{"missing document", func(u *ReadPositionUpdate) { u.DocumentID = "" }, false},
		{"progress above one", func(u *ReadPositionUpdate) { u.Progress = 1.01 }, false},
		{"negative offset", func(u *ReadPositionUpdate) { u.AnchorOffset = -0.1 }, false},
		{"NaN progress", func(u *ReadPositionUpdate) { u.Progress = math.NaN() }, false},
		{"empty anchor", func(u *ReadPositionUpdate) { u.Anchor = anchor("") }, false},
		{"anchor at limit", func(u *ReadPositionUpdate) {
			u.Anchor = anchor(strings.Repeat("a", MaxReadPositionAnchorLength))
		}, true},
		{"anchor too long", func(u *ReadPositionUpdate) {
			u.Anchor = anchor(strings.Repeat("a", MaxReadPositionAnchorLength+1))
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := base
			tc.change(&input)
			if got := input.valid(); got != tc.want {
				t.Fatalf("valid() = %v, want %v", got, tc.want)
			}
		})
	}
}
