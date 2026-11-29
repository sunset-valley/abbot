//go:build !darwin && !linux

package privatefs

import "errors"

func publishExclusive(source, destination string) error {
	return errors.ErrUnsupported
}
