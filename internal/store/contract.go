package store

import (
	"github.com/jixoai/keel/internal/store/storage"
)

// The store's identity layer already exposed ErrNotFound and ErrConflict before
// the storage contract existed (see identity_errors.go). They are now the same
// values the contract's adapters produce, so a caller has one taxonomy:
// errors.Is(err, store.ErrConflict) also answers for a driver unique violation.
//
// This file is the only place the package re-exports the contract's sentinels;
// no package-level wrapper is added around them (wrapping would break the
// direct errors.Is identity adapters rely on).
var (
	// ErrNotFound reports a missing row for the requested tenant scope.
	ErrNotFound = storage.ErrNotFound
	// ErrConflict reports a uniqueness or reference conflict with stored state.
	ErrConflict = storage.ErrConflict
	// ErrTransient reports a retryable backend failure (serialization, deadlock,
	// lock timeout).
	ErrTransient = storage.ErrTransient
	// ErrUnsupported reports an operation the selected backend cannot perform.
	ErrUnsupported = storage.ErrUnsupported
)

// execer is the package-internal name for the statement seam shared by a pool,
// an open transaction and a checked-out connection.
type execer = storage.Executor
