// Package registry holds popcorn's registry kernel: keys, typed registries and what a duplicate key means.
package registry

import (
	"fmt"
	"strings"
)

// Separator is the only character that separates a key's segments.
const Separator = "."

// Key is a registry key: dot-separated lowercase segments, such as "beam.realm.overlays".
//
// A segment is one or more groups of lowercase ASCII letters and digits, joined by '-', '_' or ':'. A joiner never
// leads, trails or doubles, so "_foo", "foo:" and "a::b" are refused. ':' is not a second separator: "beam:realm" is
// one segment.
//
// A key is validated and never normalized: no case folding, no trimming, no separator unification. A string is a
// key as written or it is not a key.
//
// Keys are comparable: two keys are equal with == exactly when their segments are equal. The zero Key is the root,
// which has no segments; ParseKey never returns it, and a registry refuses to store an entry at it.
//
// The dotted form is a tree for enumeration and routing (IsUnder, Parent), and flat for resolution: resolving
// "beam.realm.overlays" never falls back to "beam.realm".
type Key struct {
	s string
}

// ParseKey parses s as a key. A string that is not a key returns an *InvalidKeyError that wraps ErrInvalidKey and
// names the reason.
func ParseKey(s string) (Key, error) {
	if reason := checkKey(s); reason != "" {
		return Key{}, &InvalidKeyError{Input: s, Reason: reason}
	}

	return Key{s: s}, nil
}

// TryParseKey parses s as a key, answering false when s is not one. It is the gate for a key that came from outside
// the program (a URL segment, a request field), where "not a key" and "no such key" are the same answer.
func TryParseKey(s string) (Key, bool) {
	if checkKey(s) != "" {
		return Key{}, false
	}

	return Key{s: s}, true
}

// MustParseKey parses s as a key and panics when it is not one. It is for keys the program spells as literals.
func MustParseKey(s string) Key {
	k, err := ParseKey(s)
	if err != nil {
		panic(err)
	}

	return k
}

// KeyFromSegments joins segments into a key, validating the result as ParseKey does. No segments is not a key.
func KeyFromSegments(segments ...string) (Key, error) {
	return ParseKey(strings.Join(segments, Separator))
}

// String returns the key as written; the root returns "".
func (k Key) String() string {
	return k.s
}

// IsRoot reports whether k is the root, the key with no segments.
func (k Key) IsRoot() bool {
	return k.s == ""
}

// Segments returns k's segments; the root has none.
func (k Key) Segments() []string {
	if k.s == "" {
		return nil
	}

	return strings.Split(k.s, Separator)
}

// Len returns the number of k's segments.
func (k Key) Len() int {
	if k.s == "" {
		return 0
	}

	return strings.Count(k.s, Separator) + 1
}

// Parent returns k without its last segment. A one-segment key and the root have no parent and answer false.
func (k Key) Parent() (Key, bool) {
	i := strings.LastIndex(k.s, Separator)
	if i < 0 {
		return Key{}, false
	}

	return Key{s: k.s[:i]}, true
}

// IsUnder reports whether k lies strictly below other, segment by segment: "beam.realm.overlays" is under
// "beam.realm", "beam.realms" is not, and no key is under itself. Every key but the root is under the root.
func (k Key) IsUnder(other Key) bool {
	if other.s == "" {
		return k.s != ""
	}

	return len(k.s) > len(other.s) && strings.HasPrefix(k.s, other.s) && k.s[len(other.s)] == '.'
}

// isAtOrUnder reports whether k is other or lies below it.
func (k Key) isAtOrUnder(other Key) bool {
	return k == other || k.IsUnder(other)
}

// checkKey returns why s is not a key, or "" when it is one. It is a scanner rather than a regular expression so
// that no end anchor can be ported wrongly: php-popcorn's pattern ends in \z because PHP's $ accepts a trailing
// newline, and the conformance corpus pins that case.
func checkKey(s string) string {
	if s == "" {
		return "a key is not empty"
	}

	segment := 0
	start := 0

	for i := 0; i <= len(s); i++ {
		if i < len(s) && s[i] != '.' {
			continue
		}

		segment++

		if reason := checkSegment(s[start:i]); reason != "" {
			return fmt.Sprintf("segment %d %s", segment, reason)
		}

		start = i + 1
	}

	return ""
}

// checkSegment returns why seg is not a segment, or "" when it is one.
func checkSegment(seg string) string {
	if seg == "" {
		return "is empty: '.' separates segments and never leads, trails or doubles"
	}

	previousJoiner := true // a joiner may not lead

	for i := 0; i < len(seg); i++ {
		c := seg[i]

		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			previousJoiner = false
		case c == '-', c == '_', c == ':':
			if previousJoiner {
				if i == 0 {
					return fmt.Sprintf("%q leads with the joiner %q", seg, c)
				}

				return fmt.Sprintf("%q doubles a joiner at %q", seg, c)
			}

			previousJoiner = true
		case c >= 'A' && c <= 'Z':
			return fmt.Sprintf("%q has the uppercase %q: keys are lowercase and never folded", seg, c)
		case c >= 0x80:
			return fmt.Sprintf("%q has a character outside ASCII: keys are lowercase ASCII and never folded", seg)
		default:
			return fmt.Sprintf("%q has %q, which is not a key character (lowercase a-z, 0-9, and '-', '_' or ':' between them)", seg, rune(c))
		}
	}

	if previousJoiner {
		return fmt.Sprintf("%q trails with the joiner %q", seg, seg[len(seg)-1])
	}

	return ""
}
