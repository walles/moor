package search

import (
	"testing"

	"gotest.tools/v3/assert"
)

// https://github.com/walles/moor/issues/467

func TestInverseMatches(t *testing.T) {
	assert.Assert(t, For("!foo").Matches("bar"))
	assert.Assert(t, !For("!foo").Matches("a foo b"))

	// Lines without the pattern include empty lines
	assert.Assert(t, For("!foo").Matches(""))
}

func TestInverseMatchesCaseSensitivity(t *testing.T) {
	// Lower case pattern, case insensitive
	assert.Assert(t, !For("!foo").Matches("FOO"))

	// Upper case in the pattern, case sensitive
	assert.Assert(t, For("!Foo").Matches("foo"))
	assert.Assert(t, !For("!Foo").Matches("Foo"))
}

func TestInverseMatchesRegexp(t *testing.T) {
	assert.Assert(t, !For("!fo+").Matches("fooo"))
	assert.Assert(t, For("!fo+").Matches("f"))
}

func TestInverseDoubleBang(t *testing.T) {
	// "!!foo" is an inverse search for "!foo"
	assert.Assert(t, !For("!!foo").Matches("a !foo b"))
	assert.Assert(t, For("!!foo").Matches("a foo b"))
}

func TestEscapedLeadingBang(t *testing.T) {
	// "\!" searches for a literal "!"
	assert.Assert(t, For(`\!foo`).Matches("a !foo b"))
	assert.Assert(t, !For(`\!foo`).Matches("a foo b"))
}

func TestEscapedLeadingBangWithoutRegexp(t *testing.T) {
	// "\!" works even if the rest is not a valid regexp
	assert.Assert(t, For(`\![`).Matches("a ![ b"))
	assert.Assert(t, For(`\!foo(`).Matches("a !foo( b"))
	assert.Assert(t, !For(`\!foo(`).Matches("a foo( b"))
}

func TestEscapedLoneBang(t *testing.T) {
	bang := For(`\!`)
	assert.Assert(t, bang.Active())
	assert.Assert(t, bang.Matches("a ! b"))
	assert.Assert(t, !bang.Matches("ab"))
	assert.Equal(t, bang.String(), `\!`)
}

func TestLoneBangIsInactive(t *testing.T) {
	// A lone "!" is an inverse search still waiting for its pattern
	lone := For("!")
	assert.Assert(t, lone.Inactive())
	assert.Assert(t, !lone.Active())
	assert.Assert(t, !lone.Matches("a ! b"))
	assert.Assert(t, !lone.Matches("ab"))
	assert.Assert(t, lone.GetMatchRanges("a ! b", 0) == nil)
}

func TestInverseEquals(t *testing.T) {
	assert.Assert(t, For("!foo").Equals(For("!foo")))
	assert.Assert(t, !For("!foo").Equals(For("foo")))
	assert.Equal(t, For("!foo").String(), "!foo")
}

func TestInverseMatchRangesCoverWholeLine(t *testing.T) {
	matchRanges := For("!foo").GetMatchRanges("bar", 0)
	assert.DeepEqual(t, matchRanges.Matches, [][2]int{{0, 3}})
}

func TestInverseMatchRangesCountRunesNotBytes(t *testing.T) {
	matchRanges := For("!foo").GetMatchRanges("äöå", 0)
	assert.DeepEqual(t, matchRanges.Matches, [][2]int{{0, 3}})
}

func TestInverseMatchRangesNoHit(t *testing.T) {
	// Lines containing the pattern are not hits, and nothing in them should
	// be highlighted
	assert.Assert(t, For("!foo").GetMatchRanges("a foo b", 0).Empty())
	assert.Assert(t, For("!fo+").GetMatchRanges("a fooo b", 0).Empty())
}

func TestInverseMatchRangesMaxRuneCount(t *testing.T) {
	// Callers ask for no more than maxRuneCount runes, so the range can stop
	// there
	matchRanges := For("!foo").GetMatchRanges("abcdef", 2)
	assert.DeepEqual(t, matchRanges.Matches, [][2]int{{0, 2}})
}

func TestInverseMatchRangesMaxRuneCountStillChecksWholeLine(t *testing.T) {
	// The "foo" is past maxRuneCount, but still makes this line a non-hit
	assert.Assert(t, For("!foo").GetMatchRanges("abcdef foo", 2).Empty())
}
