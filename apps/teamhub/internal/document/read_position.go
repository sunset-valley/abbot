package document

import (
	"context"
	"errors"
	"math"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// MaxReadPositionAnchorLength bounds the opaque client anchor, in characters.
const MaxReadPositionAnchorLength = 256

// ReadPosition is where one Human last stopped reading a Document (Abbot).
type ReadPosition struct {
	DocumentID   string
	Anchor       *string
	AnchorOffset float64
	Progress     float64
	UpdatedAt    time.Time
}

// ReadPositionUpdate is a reader's new position. Last write wins.
type ReadPositionUpdate struct {
	AccountID    string
	DocumentID   string
	Anchor       *string
	AnchorOffset float64
	Progress     float64
}

func validFraction(value float64) bool {
	return !math.IsNaN(value) && value >= 0 && value <= 1
}

func (input ReadPositionUpdate) valid() bool {
	if input.AccountID == "" || input.DocumentID == "" {
		return false
	}
	if !validFraction(input.AnchorOffset) || !validFraction(input.Progress) {
		return false
	}
	if input.Anchor != nil {
		length := utf8.RuneCountInString(*input.Anchor)
		if length < 1 || length > MaxReadPositionAnchorLength {
			return false
		}
	}
	return true
}

// readerActorID resolves the caller's Human Actor for a Document they can read.
// It only checks access: no locks on the Document and no recent-open record,
// because clients save positions repeatedly while scrolling.
func readerActorID(ctx context.Context, tx pgx.Tx, accountID, documentID string) (string, error) {
	value, err := get(ctx, tx, accountID, documentID)
	if err != nil {
		return "", err
	}
	if value.currentActorID == "" {
		return "", ErrNotFound
	}
	return value.currentActorID, nil
}

// GetReadPosition returns the caller's saved position, or nil when none exists.
func (s *Service) GetReadPosition(ctx context.Context, accountID, documentID string) (*ReadPosition, error) {
	if accountID == "" || documentID == "" {
		return nil, ErrInvalidInput
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	actorID, err := readerActorID(ctx, tx, accountID, documentID)
	if err != nil {
		return nil, err
	}
	position := ReadPosition{DocumentID: documentID}
	err = tx.QueryRow(ctx, `
SELECT anchor,anchor_offset,progress,updated_at
FROM abbot_document_read_positions
WHERE document_id=$1 AND actor_id=$2`, documentID, actorID).Scan(
		&position.Anchor, &position.AnchorOffset, &position.Progress, &position.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &position, nil
}

// UpdateReadPosition saves the caller's position in a Document they can read.
func (s *Service) UpdateReadPosition(ctx context.Context, input ReadPositionUpdate) (ReadPosition, error) {
	if !input.valid() {
		return ReadPosition{}, ErrInvalidInput
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return ReadPosition{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	actorID, err := readerActorID(ctx, tx, input.AccountID, input.DocumentID)
	if err != nil {
		return ReadPosition{}, err
	}
	position := ReadPosition{DocumentID: input.DocumentID}
	err = tx.QueryRow(ctx, `
INSERT INTO abbot_document_read_positions(document_id,actor_id,anchor,anchor_offset,progress)
VALUES($1,$2,$3,$4,$5)
ON CONFLICT (document_id,actor_id) DO UPDATE
SET anchor=excluded.anchor,
    anchor_offset=excluded.anchor_offset,
    progress=excluded.progress,
    updated_at=clock_timestamp()
RETURNING anchor,anchor_offset,progress,updated_at`,
		input.DocumentID, actorID, input.Anchor, input.AnchorOffset, input.Progress,
	).Scan(&position.Anchor, &position.AnchorOffset, &position.Progress, &position.UpdatedAt)
	if err != nil {
		return ReadPosition{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ReadPosition{}, err
	}
	return position, nil
}
