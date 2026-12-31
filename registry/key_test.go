package registry

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
)

// corpus is php-popcorn's key conformance corpus (testdata/conformance/README.md names its commit).
type corpus struct {
	Grammar []struct {
		Input    string   `json:"input"`
		Segments []string `json:"segments"`
		Why      string   `json:"why"`
	} `json:"grammar"`
	Equality []struct {
		A     string `json:"a"`
		B     string `json:"b"`
		Equal bool   `json:"equal"`
	} `json:"equality"`
	Hierarchy []struct {
		Key     string  `json:"key"`
		Parent  *string `json:"parent"`
		Under   *string `json:"under"`
		IsUnder *bool   `json:"isUnder"`
	} `json:"hierarchy"`
}

func loadCorpus(t *testing.T) corpus {
	t.Helper()

	raw, err := os.ReadFile("testdata/conformance/registry-key.json")
	if err != nil {
		t.Fatal(err)
	}

	var c corpus
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}

	if len(c.Grammar) == 0 || len(c.Equality) == 0 || len(c.Hierarchy) == 0 {
		t.Fatal("the corpus has an empty section; it was not read as written")
	}

	return c
}

func TestKeyCorpusGrammar(t *testing.T) {
	for _, tc := range loadCorpus(t).Grammar {
		t.Run(tc.Input, func(t *testing.T) {
			k, err := ParseKey(tc.Input)
			tk, ok := TryParseKey(tc.Input)

			if tc.Segments == nil {
				if err == nil || !errors.Is(err, ErrInvalidKey) {
					t.Fatalf("ParseKey(%q) = %v, %v; want ErrInvalidKey (%s)", tc.Input, k, err, tc.Why)
				}

				var invalid *InvalidKeyError
				if !errors.As(err, &invalid) || invalid.Reason == "" || invalid.Input != tc.Input {
					t.Fatalf("ParseKey(%q) error %#v names no reason", tc.Input, err)
				}

				if ok {
					t.Fatalf("TryParseKey(%q) = true; want false", tc.Input)
				}

				return
			}

			if err != nil {
				t.Fatalf("ParseKey(%q): %v (%s)", tc.Input, err, tc.Why)
			}

			if !ok || tk != k {
				t.Fatalf("TryParseKey(%q) = %v, %v; want %v, true", tc.Input, tk, ok, k)
			}

			if got := k.Segments(); !slices.Equal(got, tc.Segments) {
				t.Fatalf("Segments() = %q; want %q", got, tc.Segments)
			}

			if k.Len() != len(tc.Segments) || k.String() != tc.Input {
				t.Fatalf("Len() = %d, String() = %q; want %d, %q", k.Len(), k.String(), len(tc.Segments), tc.Input)
			}

			// Never normalized: rebuilt from its segments it is the same key.
			if back, err := KeyFromSegments(tc.Segments...); err != nil || back != k {
				t.Fatalf("KeyFromSegments(%q) = %v, %v; want %v", tc.Segments, back, err, k)
			}
		})
	}
}

func TestKeyCorpusEquality(t *testing.T) {
	for _, tc := range loadCorpus(t).Equality {
		a, b := MustParseKey(tc.A), MustParseKey(tc.B)
		if (a == b) != tc.Equal {
			t.Errorf("%q == %q is %v; want %v", tc.A, tc.B, a == b, tc.Equal)
		}
	}
}

func TestKeyCorpusHierarchy(t *testing.T) {
	for _, tc := range loadCorpus(t).Hierarchy {
		k := MustParseKey(tc.Key)

		if tc.Under != nil {
			if got := k.IsUnder(MustParseKey(*tc.Under)); got != *tc.IsUnder {
				t.Errorf("%q.IsUnder(%q) = %v; want %v", tc.Key, *tc.Under, got, *tc.IsUnder)
			}

			continue
		}

		parent, ok := k.Parent()
		switch {
		case tc.Parent == nil && ok:
			t.Errorf("%q.Parent() = %q; want none", tc.Key, parent)
		case tc.Parent != nil && (!ok || parent != MustParseKey(*tc.Parent)):
			t.Errorf("%q.Parent() = %q, %v; want %q", tc.Key, parent, ok, *tc.Parent)
		}
	}
}

// The cases the ticket names, pinned here too so a corpus change cannot drop them unseen.
func TestKeyJoiners(t *testing.T) {
	legal := []string{"beam:realm", "beam.operations.invoices:show", "beam_realm", "a-b_c:d"}
	for _, s := range legal {
		if _, err := ParseKey(s); err != nil {
			t.Errorf("ParseKey(%q): %v", s, err)
		}
	}

	misplaced := []string{":beam", "beam:", "beam::realm", "-beam", "beam-", "beam--realm", "_beam", "beam_",
		"beam-_realm", "beam.:realm", "beam.realm\n", "beam/realm"}
	for _, s := range misplaced {
		if _, ok := TryParseKey(s); ok {
			t.Errorf("TryParseKey(%q) = true; want false", s)
		}
	}
}

func TestKeyRoot(t *testing.T) {
	var root Key

	if !root.IsRoot() || root.Len() != 0 || root.Segments() != nil {
		t.Fatalf("zero Key is not the root: %#v", root)
	}

	if _, ok := root.Parent(); ok {
		t.Fatal("the root has a parent")
	}

	if !MustParseKey("beam").IsUnder(root) || root.IsUnder(root) {
		t.Fatal("IsUnder(root) is wrong")
	}

	if _, err := KeyFromSegments(); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("KeyFromSegments() = %v; want ErrInvalidKey", err)
	}
}
