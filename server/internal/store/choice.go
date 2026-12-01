package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// CardQuestion is one question on a choice card. The owner picks one of its
// options or, last, writes their own answer.
type CardQuestion struct {
	Question string       `json:"question"`
	Options  []CardOption `json:"options"`
}

// CardOption is one answer the owner can pick.
type CardOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// CardAnswer is the owner's answer to one question: the option they picked,
// or their own words (Other). Text is the answer either way: the option's
// label or what they wrote.
type CardAnswer struct {
	Option int    `json:"option"`
	Other  bool   `json:"other,omitempty"`
	Text   string `json:"text"`
}

// ErrCardAnswered means the choice card was answered already.
var ErrCardAnswered = errors.New("card already answered")

func (c Card) choiceText() string {
	var b strings.Builder
	title := c.Title
	if title == "" {
		title = "Questions"
	}
	state := "waiting for the owner's answers"
	if c.AnsweredAt != nil {
		state = "answered"
	}
	fmt.Fprintf(&b, "[%s · %d question(s) · %s]", title, len(c.Questions), state)
	for i, q := range c.Questions {
		fmt.Fprintf(&b, "\n%d. %s", i+1, q.Question)
		for j, o := range q.Options {
			fmt.Fprintf(&b, "\n   %c) %s", 'a'+j, o.Label)
			if o.Description != "" {
				b.WriteString(" — " + o.Description)
			}
		}
		fmt.Fprintf(&b, "\n   %c) Other: in their own words", 'a'+len(q.Options))
		if i < len(c.Answers) {
			b.WriteString("\n   → " + c.Answers[i].Text)
		}
	}
	return b.String()
}

// AnswerCard saves the owner's answers on a message's choice card and
// returns the message. The answers must already be checked against the
// card's questions. It fails with ErrCardAnswered if the card has answers.
func (s *Store) AnswerCard(ctx context.Context, messageID, cardID string, answers []CardAnswer, at time.Time) (Message, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Message{}, err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT cards FROM messages WHERE id = ?`, messageID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, ErrNotFound
	} else if err != nil {
		return Message{}, err
	}
	var cards []Card
	if err := json.Unmarshal([]byte(raw), &cards); err != nil {
		return Message{}, err
	}
	found := false
	for i := range cards {
		if cards[i].ID != cardID || cards[i].Kind != CardChoice {
			continue
		}
		if cards[i].AnsweredAt != nil {
			return Message{}, ErrCardAnswered
		}
		at := at.UTC()
		cards[i].Answers, cards[i].AnsweredAt = answers, &at
		found = true
	}
	if !found {
		return Message{}, ErrNotFound
	}
	b, err := json.Marshal(cards)
	if err != nil {
		return Message{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET cards = ? WHERE id = ?`, string(b), messageID); err != nil {
		return Message{}, err
	}
	if err := tx.Commit(); err != nil {
		return Message{}, err
	}
	return s.GetMessage(ctx, messageID)
}
