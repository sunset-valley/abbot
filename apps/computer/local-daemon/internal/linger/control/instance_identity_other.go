//go:build !linux && !darwin

package control

import (
	"context"
	"errors"
)

func currentProcessIdentity(context.Context) (processIdentity, error) {
	return processIdentity{}, errors.New("Daemon process identity is unsupported on this platform")
}
