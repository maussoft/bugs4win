//go:build !windows

package token

import "errors"

// Outside Windows there is no DPAPI; this is only for the tests, which
// pass their own functions.
var (
	protect   = func([]byte) ([]byte, error) { return nil, errors.New("token: no DPAPI") }
	unprotect = func([]byte) ([]byte, error) { return nil, errors.New("token: no DPAPI") }
)
