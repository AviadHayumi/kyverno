//go:build celplugins && cgo && (linux || darwin || freebsd)

package nativeplugins

import "plugin"

const supported = true

func lookup(path string) (any, error) {
	p, err := plugin.Open(path)
	if err != nil {
		return nil, err
	}
	return p.Lookup("KyvernoCEL")
}
