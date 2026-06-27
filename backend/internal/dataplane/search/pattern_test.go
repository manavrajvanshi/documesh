package search

import "testing"

func TestWordBoundaryPattern(t *testing.T) {
	pattern := wordBoundaryPattern("Rent")
	if pattern != `\mRent\M` {
		t.Fatalf("expected whole-word pattern, got %q", pattern)
	}
}

func TestWordBoundaryPatternMultipleTerms(t *testing.T) {
	pattern := wordBoundaryPattern("monthly rent")
	if pattern != `\mmonthly\M|\mrent\M` {
		t.Fatalf("unexpected pattern: %q", pattern)
	}
}

func TestEscapeRegexLiteral(t *testing.T) {
	got := escapeRegexLiteral("a.b(c)")
	if got != `a\.b\(c\)` {
		t.Fatalf("unexpected escaped literal: %q", got)
	}
}
