package store

import (
	"errors"
	"fmt"
)

// Approval card statuses.
const (
	ApprovalPending  = "pending"  // waiting for the owner
	ApprovalRunning  = "running"  // approved; the write is running
	ApprovalDone     = "done"     // approved and written
	ApprovalFailed   = "failed"   // approved, but the write failed
	ApprovalRejected = "rejected" // the owner said no
)

// ErrCardDecided means the approval card was decided already.
var ErrCardDecided = errors.New("card already decided")

func (c Card) approvalText() string {
	s := fmt.Sprintf("[Approval · %s · %s] %s", c.Tool, c.Status, c.Summary)
	if len(c.Args) > 0 {
		s += "\n   arguments: " + string(c.Args)
	}
	switch c.Status {
	case ApprovalDone, ApprovalFailed:
		s += "\n   result: " + c.Result
	case ApprovalRejected:
		if c.Note != "" {
			s += "\n   the owner's reason: " + c.Note
		}
	}
	return s
}
