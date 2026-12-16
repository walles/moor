package textstyles

import (
	"testing"

	"github.com/walles/twin"
	"gotest.tools/v3/assert"
)

func isManPageHeading(s string) bool {
	return parseManPageHeading(s, func(_ CellWithMetadata) {})
}

func TestIsManPageHeading(t *testing.T) {
	assert.Assert(t, !isManPageHeading(""))
	assert.Assert(t, !isManPageHeading("A"), "Incomplete sequence")
	assert.Assert(t, !isManPageHeading("A\b"), "Incomplete sequence")

	assert.Assert(t, isManPageHeading("A\bA"))
	assert.Assert(t, isManPageHeading("A\bA B\bB"), "Whitespace can be not-bold")

	assert.Assert(t, !isManPageHeading("A\bC"), "Different first and last char")
	assert.Assert(t, isManPageHeading("a\ba"), "Lowercase")
	assert.Assert(t, isManPageHeading("N\bNa\bam\bme\be"), "Mixed case")

	assert.Assert(t, !isManPageHeading("A\bAX"), "Incomplete sequence")

	assert.Assert(t, !isManPageHeading(" \b "), "Headings do not start with space")
}

// Headings from translated man pages, in scripts without upper and lower case.
// Byte sequences taken from GROFF_NO_SGR=1 renderings of apropos(1).
func TestIsManPageHeading_Caseless(t *testing.T) {
	assert.Assert(t, isManPageHeading("名\b名前\b前"), "Japanese")
	assert.Assert(t, isManPageHeading("名\b名称\b称"), "Chinese")
	assert.Assert(t, isManPageHeading("이\b이름\b름"), "Korean")
	assert.Assert(t, isManPageHeading("І\bІМ\bМʼ\bʼЯ\bЯ"), "Ukrainian, with a modifier letter apostrophe")

	assert.Assert(t, isManPageHeading("І\bІм\bм"), "Mixed case")
}

func TestManPageHeadingFromString_NotBoldSpace(t *testing.T) {
	// Set a marker style we can recognize and test for
	ManPageHeading = twin.StyleDefault.WithForeground(twin.NewColor16(2))

	result := manPageHeadingFromString("A\bA B\bB")

	assert.Assert(t, result != nil)
	assert.Equal(t, len(result.StyledRunes), 3)
	assert.Equal(t, result.StyledRunes[0], CellWithMetadata{Rune: 'A', Style: ManPageHeading})
	assert.Equal(t, result.StyledRunes[1], CellWithMetadata{Rune: ' ', Style: ManPageHeading})
	assert.Equal(t, result.StyledRunes[2], CellWithMetadata{Rune: 'B', Style: ManPageHeading})
}

func TestManPageHeadingFromString_WithBoldSpace(t *testing.T) {
	// Set a marker style we can recognize and test for
	ManPageHeading = twin.StyleDefault.WithForeground(twin.NewColor16(2))

	result := manPageHeadingFromString("A\bA \b B\bB")

	assert.Assert(t, result != nil)
	assert.Equal(t, len(result.StyledRunes), 3)
	assert.Equal(t, result.StyledRunes[0], CellWithMetadata{Rune: 'A', Style: ManPageHeading})
	assert.Equal(t, result.StyledRunes[1], CellWithMetadata{Rune: ' ', Style: ManPageHeading})
	assert.Equal(t, result.StyledRunes[2], CellWithMetadata{Rune: 'B', Style: ManPageHeading})
}
