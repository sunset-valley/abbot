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
	return s.EditCard(ctx, messageID, cardID, func(c *Card) error {
		if c.Kind != CardChoice {
			return ErrNotFound
		}
		if c.AnsweredAt != nil {
			return ErrCardAnswered
		}
		at := at.UTC()
		c.Answers, c.AnsweredAt = answers, &at
		return nil
	})
}

// EditCard changes one card of a message in a transaction, so concurrent
// edits of the message's cards don't overwrite each other, and returns the
// message. An error from edit leaves the card as it was.
func (s *Store) EditCard(ctx context.Context, messageID, cardID string, edit func(*Card) error) (Message, error) {
	return s.editCards(ctx, messageID, func(cards []Card) ([]Card, error) {
		for i := range cards {
			if cards[i].ID == cardID {
				return cards, edit(&cards[i])
			}
		}
		return nil, ErrNotFound
	})
}

func (s *Store) editCards(ctx context.Context, messageID string, edit func([]Card) ([]Card, error)) (Message, error) {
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
	cards, err = edit(cards)
	if err != nil {
		return Message{}, err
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
