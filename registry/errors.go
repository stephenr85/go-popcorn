package registry

import (
	"errors"
	"fmt"
	"strings"
)

// The sentinel errors. Check them with errors.Is; the typed errors below wrap them and carry the detail.
var (
	// ErrInvalidKey: a string is not a legal key.
	ErrInvalidKey = errors.New("popcorn: invalid registry key")
	// ErrNotFound: no entry answers the key. A miss, which TryResolve answers with false.
	ErrNotFound = errors.New("popcorn: no registry entry")
	// ErrAmbiguousKey: several entries answer the key and none of them is the answer: an Admit duplicate at the
	// key, or a key naming a branch with entries under it. Never a miss, so TryResolve still returns it.
	ErrAmbiguousKey = errors.New("popcorn: ambiguous registry key")
	// ErrDuplicateKey: a registry declared Reject was given a key it already holds.
	ErrDuplicateKey = errors.New("popcorn: duplicate registry key")
)

// InvalidKeyError says why a string is not a key. It wraps ErrInvalidKey.
type InvalidKeyError struct {
	Input  string
	Reason string
}

func (e *InvalidKeyError) Error() string {
	return fmt.Sprintf("popcorn: %q is not a legal registry key: %s "+
		"(expected dot-separated lowercase segments, e.g. \"beam.realm.overlays\")", e.Input, e.Reason)
}

func (e *InvalidKeyError) Unwrap() error { return ErrInvalidKey }

// NotFoundError names the key that missed. It wraps ErrNotFound.
type NotFoundError struct {
	Key Key
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("popcorn: no registry entry at %q", e.Key.String())
}

func (e *NotFoundError) Unwrap() error { return ErrNotFound }

// AmbiguousKeyError names the key and the keys of the entries that answered it, in registration order; under
// Admit a key appears once per entry. Branch reports a key with no entry of its own and entries under it. It wraps
// ErrAmbiguousKey.
type AmbiguousKeyError struct {
	Key        Key
	Candidates []Key
	Branch     bool
}

func (e *AmbiguousKeyError) Error() string {
	names := make([]string, len(e.Candidates))
	for i, k := range e.Candidates {
		names[i] = k.String()
	}

	what := "entries"
	if e.Branch {
		what = "entries under the branch"
	}

	return fmt.Sprintf("popcorn: %q is ambiguous: %d %s answer it (%s)",
		e.Key.String(), len(e.Candidates), what, strings.Join(names, ", "))
}

func (e *AmbiguousKeyError) Unwrap() error { return ErrAmbiguousKey }

// DuplicateKeyError names the key a Reject registry already holds. It wraps ErrDuplicateKey.
type DuplicateKeyError struct {
	Key Key
}

func (e *DuplicateKeyError) Error() string {
	return fmt.Sprintf("popcorn: %q is already registered, and this registry rejects a duplicate key", e.Key.String())
}

func (e *DuplicateKeyError) Unwrap() error { return ErrDuplicateKey }
