//go:build !linux && !darwin

package hoststats

import "errors"

func Disk(string) (Usage, error) {
	return Usage{}, errors.ErrUnsupported
}
