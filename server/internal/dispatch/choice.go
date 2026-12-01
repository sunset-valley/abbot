package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sunset-valley/abbot/server/internal/hub"
	"github.com/sunset-valley/abbot/server/internal/ids"
	"github.com/sunset-valley/abbot/server/internal/store"
)

// Limits on a choice card.
const (
	choiceMaxQuestions = 4
	choiceMinOptions   = 2
	choiceMaxOptions   = 6
	choiceMaxQuestion  = 300
	choiceMaxLabel     = 80
	choiceMaxDesc      = 200
	choiceMaxOther     = 2000
)

var askTool = Tool{
	Name: "ask_owner",
	Description: "Ask the owner one or more questions on a card in your reply, each answered by picking one option; " +
		"the card adds a last option where the owner writes their own answer, so don't add an \"Other\" option yourself. " +
		fmt.Sprintf("With several questions (at most %d) the owner answers them one step at a time and sends all the answers together. ", choiceMaxQuestions) +
		"Use it when you need the owner to decide between clear alternatives before you go on, not for open questions or to confirm what they already said. " +
		"After calling it, end your turn: the answers arrive as the owner's next message. One card per reply.",
	InputSchema: schema(map[string]any{
		"title": strProp("a short title for the card, such as \"Trip details\"; leave out for one question"),
		"questions": map[string]any{
			"type": "array", "description": "the questions, in the order to ask them",
			"items": schema(map[string]any{
				"question": strProp(fmt.Sprintf("the question, at most %d characters", choiceMaxQuestion)),
				"options": map[string]any{
					"type": "array", "description": fmt.Sprintf("%d to %d answers to pick from, the recommended one first", choiceMinOptions, choiceMaxOptions),
					"items": schema(map[string]any{
						"label":       strProp(fmt.Sprintf("the answer, a few words, at most %d characters", choiceMaxLabel)),
						"description": strProp(fmt.Sprintf("optional: one line on what it means, at most %d characters", choiceMaxDesc)),
					}, "label"),
				},
			}, "question", "options"),
		},
	}, "questions"),
}

type askArgs struct {
	Title     string               `json:"title"`
	Questions []store.CardQuestion `json:"questions"`
}

// oneLine collapses whitespace.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (d *Dispatcher) askOwner(ctx context.Context, t *turn, args json.RawMessage) (string, error) {
	var a askArgs
	if json.Unmarshal(args, &a) != nil {
		return "", errors.New("invalid arguments")
	}
	if t.messageID == "" {
		return "", errors.New("this turn has no message to show a card in")
	}
	if len(a.Questions) == 0 || len(a.Questions) > choiceMaxQuestions {
		return "", fmt.Errorf("give 1 to %d questions", choiceMaxQuestions)
	}
	card := store.Card{ID: ids.New("card"), Kind: store.CardChoice, Title: truncateRunes(oneLine(a.Title), 80)}
	for i, q := range a.Questions {
		text := strings.TrimSpace(q.Question)
		if text == "" || len([]rune(text)) > choiceMaxQuestion {
			return "", fmt.Errorf("question %d must be 1 to %d characters", i+1, choiceMaxQuestion)
		}
		out := store.CardQuestion{Question: text}
		seen := map[string]bool{}
		for _, o := range q.Options {
			label := oneLine(o.Label)
			if label == "" || seen[strings.ToLower(label)] {
				continue
			}
			if len([]rune(label)) > choiceMaxLabel {
				return "", fmt.Errorf("option %q of question %d is longer than %d characters", label, i+1, choiceMaxLabel)
			}
			seen[strings.ToLower(label)] = true
			out.Options = append(out.Options, store.CardOption{Label: label, Description: truncateRunes(oneLine(o.Description), choiceMaxDesc)})
		}
		if len(out.Options) < choiceMinOptions || len(out.Options) > choiceMaxOptions {
			return "", fmt.Errorf("question %d needs %d to %d distinct options; the card adds the owner's own answer itself", i+1, choiceMinOptions, choiceMaxOptions)
		}
		card.Questions = append(card.Questions, out)
	}
	msg, err := d.store.GetMessage(ctx, t.messageID)
	if err != nil {
		return "", err
	}
	if msg.HasCard(store.CardChoice) {
		return "", errors.New("you already asked the owner in this reply; end your turn and wait for their answers")
	}
	msg, err = d.store.AddMessageCard(ctx, t.messageID, card)
	if err != nil {
		return "", err
	}
	d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: msg})
	return fmt.Sprintf("Showed the owner a card with %d question(s). Don't repeat the questions or options in your reply; "+
		"end your turn now, with at most a short line. Their answers arrive as their next message.", len(card.Questions)), nil
}

// Errors of AnswerCard the API reports to the owner.
var (
	ErrNotChoiceCard = errors.New("no such question card")
	ErrBadAnswers    = errors.New("invalid answers")
)

// AnswerCard saves the owner's answers to a choice card and posts them as the
// owner's message, waking the agent that asked. It returns the owner's
// message.
func (d *Dispatcher) AnswerCard(ctx context.Context, messageID, cardID string, answers []store.CardAnswer) (store.Message, error) {
	msg, err := d.store.GetMessage(ctx, messageID)
	if err != nil {
		return store.Message{}, err
	}
	var card *store.Card
	for i := range msg.Cards {
		if msg.Cards[i].ID == cardID && msg.Cards[i].Kind == store.CardChoice {
			card = &msg.Cards[i]
		}
	}
	if card == nil {
		return store.Message{}, ErrNotChoiceCard
	}
	if card.AnsweredAt != nil {
		return store.Message{}, store.ErrCardAnswered
	}
	if len(answers) != len(card.Questions) {
		return store.Message{}, fmt.Errorf("%w: answer each of the %d questions", ErrBadAnswers, len(card.Questions))
	}
	clean := make([]store.CardAnswer, len(answers))
	for i, a := range answers {
		q := card.Questions[i]
		if a.Other {
			text := strings.TrimSpace(a.Text)
			if text == "" || len([]rune(text)) > choiceMaxOther {
				return store.Message{}, fmt.Errorf("%w: your own answer to question %d must be 1 to %d characters", ErrBadAnswers, i+1, choiceMaxOther)
			}
			clean[i] = store.CardAnswer{Option: len(q.Options), Other: true, Text: text}
			continue
		}
		if a.Option < 0 || a.Option >= len(q.Options) {
			return store.Message{}, fmt.Errorf("%w: question %d has no option %d", ErrBadAnswers, i+1, a.Option)
		}
		clean[i] = store.CardAnswer{Option: a.Option, Text: q.Options[a.Option].Label}
	}
	updated, err := d.store.AnswerCard(ctx, messageID, cardID, clean, time.Now())
	if err != nil {
		return store.Message{}, err
	}
	d.hub.Publish(hub.Event{Type: EventMessageUpdated, Data: updated})
	return d.postOwner(ctx, store.Message{RoomID: msg.RoomID, Body: AnswersText(card.Questions, clean)}, msg.AgentID, false)
}

// AnswersText is the owner's answers as their message: each question quoted,
// then its answer.
func AnswersText(qs []store.CardQuestion, answers []store.CardAnswer) string {
	var parts []string
	for i, q := range qs {
		if i >= len(answers) {
			break
		}
		quoted := "> " + strings.ReplaceAll(q.Question, "\n", "\n> ")
		parts = append(parts, quoted+"\n\n"+answers[i].Text)
	}
	return strings.Join(parts, "\n\n")
}
