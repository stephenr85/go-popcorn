package registry

import (
	"context"
	"fmt"
)

// Registry is a typed registry: entries of T under keys.
//
// Reads see live, visible entries only. A superseded entry is history and never returned. Order is registration
// order, the order in which each key was first registered; it is the only ordering a registry has.
//
// Which read to call depends on where the key came from. A key the program chose is a Resolve: a miss is a wiring
// bug. A key from outside is a TryResolve, gated by TryParseKey first: a miss is the caller's own "not found".
type Registry[T any] interface {
	// Register stores entry at key. What happens when key is taken is the registry's OnKeyDuplicate.
	Register(ctx context.Context, key Key, entry T) error

	// Has reports whether a visible entry lives at exactly key.
	Has(ctx context.Context, key Key) bool

	// Resolve returns the one entry at key. It returns an error wrapping ErrNotFound when no entry answers, and
	// one wrapping ErrAmbiguousKey when several do: an Admit duplicate at key, or entries under a key that has
	// none of its own.
	Resolve(ctx context.Context, key Key) (T, error)

	// TryResolve is Resolve with a miss answered by false and a nil error. Ambiguity is still an error: a key with
	// several answers is a duplicate registration, not a miss.
	TryResolve(ctx context.Context, key Key) (T, bool, error)

	// Matches returns every live, visible entry at or under key, segment-wise ("beam.realms" is not under
	// "beam.realm"), in registration order. It is never ambiguous.
	Matches(ctx context.Context, key Key) []T

	// Keys returns every visible key holding a live entry, once each, in registration order.
	Keys(ctx context.Context) []Key

	// Unfiltered returns the same registry with no visibility filter: the privileged view, for audits and tools
	// that must see every entry. It shares the registry's entries; it is not a copy. Calling it is the explicit
	// step; nothing reads unfiltered by default.
	Unfiltered() Registry[T]
}

// OnKeyDuplicate is what Register does when the key is already taken. Each registry declares one at construction;
// a call site never chooses.
type OnKeyDuplicate int

const (
	// Supersede: last write wins. The new entry takes the displaced entry's place in registration order, and the
	// displaced entry is kept as superseded (BasicRegistry.Superseded), never returned by a read. The default.
	Supersede OnKeyDuplicate = iota
	// Reject: a duplicate is a collision bug, and Register returns an error wrapping ErrDuplicateKey.
	Reject
	// Admit: both entries live under the key, each in its own place in registration order. Resolve at that key
	// then returns ErrAmbiguousKey; Matches returns both.
	Admit
)

func (d OnKeyDuplicate) String() string {
	switch d {
	case Supersede:
		return "supersede"
	case Reject:
		return "reject"
	case Admit:
		return "admit"
	default:
		return fmt.Sprintf("OnKeyDuplicate(%d)", int(d))
	}
}
