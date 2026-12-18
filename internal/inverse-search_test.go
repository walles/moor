package internal

import (
	"fmt"
	"testing"

	"github.com/walles/moor/v2/internal/reader"
	"github.com/walles/moor/v2/internal/search"
	"github.com/walles/twin"
	"gotest.tools/v3/assert"
)

// Tests for inverse search: https://github.com/walles/moor/issues/467

// Render an inverse search for "xxx" to a 10x3 screen. An empty filter means
// no filtering.
func renderInverseSearch(t *testing.T, input string, wrap bool, filter string) renderedScreen {
	r := reader.NewFromTextForTesting("test", input)
	pager := Pager{
		screen:         twin.NewFakeScreen(10, 3),
		views:          []readerView{{reader: r}},
		scrollPosition: newScrollPosition(t.Name()),
		WrapLongLines:  wrap,
	}
	pager.filteringReader = FilteringReader{
		BackingReader: pager.views[pager.currentView].reader,
		Filter:        &pager.filter,
	}
	pager.search = search.For("!xxx")
	pager.filter = search.For(filter)
	pager.ShowStatusBar = false
	pager.mode = PagerModeViewing{&pager}
	pager.showLineNumbers = false
	assert.NilError(t, r.Wait())

	return pager.renderLines()
}

// Check that every cell of a rendered line has this style
func assertLineStyle(t *testing.T, line renderedLine, style twin.Style) {
	t.Helper()
	assert.Assert(t, len(line.cells) > 0)
	for i, cell := range line.cells {
		assert.Equal(t, cell.Style, style, "cell %d, rune %q", i, cell.Rune)
	}
}

// Inverse hits get the hit line background, but no hit cell style
func TestInverseSearch_LineBackgroundOnly(t *testing.T) {
	isolateStyles(t)
	theme.searchHitLineBackground = &red

	rendered := renderInverseSearch(t, "1xxx\n2miss\n3xxx", false, "")

	assert.Equal(t, len(rendered.lines), 3)
	assertLineStyle(t, rendered.lines[1], twin.StyleDefault.WithBackground(red))

	// No highlighting of "xxx" on the other lines
	assertLineStyle(t, rendered.lines[0], twin.StyleDefault)
	assertLineStyle(t, rendered.lines[2], twin.StyleDefault)
}

// Without a hit line background, inverse hits fall back to the hit cell style
func TestInverseSearch_NoLineBackgroundFallback(t *testing.T) {
	isolateStyles(t)
	theme.searchHitLineBackground = nil

	rendered := renderInverseSearch(t, "1xxx\n2miss\n3xxx", false, "")

	assert.Equal(t, len(rendered.lines), 3)
	assertLineStyle(t, rendered.lines[0], twin.StyleDefault)
	assert.Equal(t, renderedToString(rendered.lines[1].cells), "2miss")
	for _, cell := range rendered.lines[1].cells[:5] {
		assert.Equal(t, cell.Style, theme.searchHit)
	}
	assertLineStyle(t, rendered.lines[2], twin.StyleDefault)
}

// With only hits on screen, they are all highlighted. Normal searches don't
// highlight lines then, because their hits are highlighted anyway:
// https://github.com/walles/moor/issues/335
func TestInverseSearch_AllLinesHitsHighlighted(t *testing.T) {
	isolateStyles(t)
	theme.searchHitLineBackground = &red

	rendered := renderInverseSearch(t, "1miss\n2miss", false, "")

	assert.Equal(t, len(rendered.lines), 2)
	assertLineStyle(t, rendered.lines[0], twin.StyleDefault.WithBackground(red))
	assertLineStyle(t, rendered.lines[1], twin.StyleDefault.WithBackground(red))
}

// When filtering for the search, every line is a hit, so highlighting them
// shows nothing
func TestInverseSearch_FilteringForSearchNoHighlight(t *testing.T) {
	for _, lineBackground := range []*twin.Color{&red, nil} {
		isolateStyles(t)
		theme.searchHitLineBackground = lineBackground

		rendered := renderInverseSearch(t, "1miss\n2miss", false, "!xxx")

		assert.Equal(t, len(rendered.lines), 2)
		assertLineStyle(t, rendered.lines[0], twin.StyleDefault)
		assertLineStyle(t, rendered.lines[1], twin.StyleDefault)
	}
}

// Searching a filtered view for something else still highlights hits
func TestInverseSearch_FilteringForSomethingElseHighlighted(t *testing.T) {
	isolateStyles(t)
	theme.searchHitLineBackground = &red

	rendered := renderInverseSearch(t, "1miss\n2miss", false, "!yyy")

	assert.Equal(t, len(rendered.lines), 2)
	assertLineStyle(t, rendered.lines[0], twin.StyleDefault.WithBackground(red))
	assertLineStyle(t, rendered.lines[1], twin.StyleDefault.WithBackground(red))
}

// All parts of a wrapped inverse hit get the hit line background
func TestInverseSearch_Wrapped(t *testing.T) {
	isolateStyles(t)
	theme.searchHitLineBackground = &red

	rendered := renderInverseSearch(t, "1xxx\n2miss miss miss", true, "")

	assert.Equal(t, len(rendered.lines), 3)
	assertLineStyle(t, rendered.lines[0], twin.StyleDefault)
	assertLineStyle(t, rendered.lines[1], twin.StyleDefault.WithBackground(red))
	assertLineStyle(t, rendered.lines[2], twin.StyleDefault.WithBackground(red))
}

// Empty lines don't contain the pattern, so they are inverse hits
func TestInverseSearch_EmptyLineHighlighted(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		t.Run(fmt.Sprintf("wrap=%v", wrap), func(t *testing.T) {
			isolateStyles(t)
			theme.searchHitLineBackground = &red

			rendered := renderInverseSearch(t, "1xxx\n\n3xxx", wrap, "")

			assert.Equal(t, len(rendered.lines), 3)
			assertLineStyle(t, rendered.lines[1], twin.StyleDefault.WithBackground(red))
		})
	}
}

// An empty line hit on screen counts as a visible hit
func TestInverseSearch_EmptyLineHitIsVisible(t *testing.T) {
	r := reader.NewFromTextForTesting("test", "1xxx\n\n3xxx")
	pager := NewPager(r)
	pager.screen = twin.NewFakeScreen(20, 5)
	assert.NilError(t, r.Wait())

	pager.search = search.For("!xxx")
	assert.Assert(t, pager.searchHitIsVisible())
}
