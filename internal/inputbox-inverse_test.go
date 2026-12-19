package internal

import (
	"testing"

	"github.com/walles/twin"
	"gotest.tools/v3/assert"
)

// Returns which cells of the bottom row are in reverse video, as a string with
// 'R' for reversed and '.' for not
func reversedCells(t *testing.T, text string) string {
	t.Helper()
	screen := twin.NewFakeScreen(20, 2)
	b := &InputBox{accept: INPUTBOX_ACCEPT_ALL}
	b.setText(text)
	b.draw(screen, "", "P: ")

	result := ""
	for _, cell := range screen.GetRow(1)[:len("P: ")+len(text)] {
		if cell.Style.HasAttr(twin.AttrReverse) {
			result += "R"
		} else {
			result += "."
		}
	}
	return result
}

func TestInputBoxInverseReversesPromptAndBang(t *testing.T) {
	assert.Equal(t, "RRRR...", reversedCells(t, "!civ"))
}

func TestInputBoxLoneBangReversed(t *testing.T) {
	assert.Equal(t, "RRRR", reversedCells(t, "!"))
}

func TestInputBoxNotInverseNotReversed(t *testing.T) {
	assert.Equal(t, "......", reversedCells(t, "civ"))
	assert.Equal(t, "......", reversedCells(t, "c!v"))
	assert.Equal(t, "........", reversedCells(t, `\!civ`))
}
