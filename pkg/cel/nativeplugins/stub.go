//go:build !celplugins || !cgo || (!linux && !darwin && !freebsd)

package nativeplugins

import "errors"

const supported = false

func lookup(string) (any, error) {
	return nil, errors.New("native CEL libraries are disabled")
}
