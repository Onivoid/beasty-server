// SPDX-License-Identifier: AGPL-3.0-or-later

// Package stats is the counter store. It accepts an opaque key and a
// numeric delta. A name, an image, a provider id, or a token cannot be
// passed through this signature.
package stats

import "errors"

var ErrClosed = errors.New("stats_closed")

type Store interface {
	Add(key []byte, counter string, delta int64) error
	Get(key []byte) (map[string]int64, error)
}
