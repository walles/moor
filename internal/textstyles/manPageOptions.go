package textstyles

import (
	"strings"
	"unicode"

	"github.com/walles/twin"
)

// Style man page options, like "-l" or "--all", as ManPageOption.
//
// Only bold or underlined options are styled. Plain ones are mostly prose and
// examples, like "zstd -9".
//
// Only the option itself is styled, so "--color" in "--color=WHEN", and
// "--user" in "--user USER".
//
// Hyperlinks are kept.
func styleManPageOptions(cells []CellWithMetadata, plainText twin.Style) {
	if ManPageOption == nil {
		return
	}

	for i := 0; i < len(cells); i++ {
		if !isDash(cells[i].Rune) {
			continue
		}

		if i > 0 && !canPrecedeOption(cells[i-1].Rune) {
			// Like "name-default" or "=-1"
			continue
		}

		if !isManPageEmphasis(cells[i].Style, plainText) {
			continue
		}

		end := optionEnd(cells, i)
		if end < 0 {
			continue
		}

		for j := i; j < end; j++ {
			cells[j].Style = ManPageOption.WithHyperlink(cells[j].Style.HyperlinkURL())
		}
		i = end - 1
	}
}

// Given the index of an option's first dash, return the index after the
// option. -1 if this isn't an option.
func optionEnd(cells []CellWithMetadata, start int) int {
	style := cells[start].Style.WithHyperlink(nil)
	sameStyle := func(i int) bool {
		return i < len(cells) && cells[i].Style.WithHyperlink(nil) == style
	}

	i := start + 1
	if sameStyle(i) && isDash(cells[i].Rune) {
		i++
	}

	if !sameStyle(i) || !isLetterOrDigit(cells[i].Rune) {
		// Like a bare "-" or "--"
		return -1
	}

	for sameStyle(i) && isOptionRune(cells[i].Rune) {
		i++
	}

	return i
}

// groff 1.23 renders an unescaped "-" as U+2010 HYPHEN, unless the system
// maps it back to ASCII like Debian does, so we accept both
func isDash(char rune) bool {
	return char == '-' || char == '‐'
}

func isOptionRune(char rune) bool {
	return isLetterOrDigit(char) || char == '_' || isDash(char)
}

func isLetterOrDigit(char rune) bool {
	return unicode.IsLetter(char) || unicode.IsDigit(char)
}

// Options come after whitespace, or after punctuation like in "[-f]",
// "-a|--all", "-U/--user", "(-v)" or "'-o loop'". Translated man pages add
// quotes like in "„--man“", "«--profile»" and Swedish "”-F”", and CJK
// punctuation like in "-w、-W".
func canPrecedeOption(char rune) bool {
	return unicode.IsSpace(char) || strings.ContainsRune("[(|,/{<\"'`“‘„«”、。", char)
}

// True if style is how man page bold or underlined text looks, maybe
// hyperlinked
func isManPageEmphasis(style twin.Style, plainText twin.Style) bool {
	style = style.WithHyperlink(nil)
	if style == plainText || style == twin.StyleDefault {
		// ManPageBold or ManPageUnderline may look just like plain text
		return false
	}

	return style == ManPageBold ||
		style == ManPageUnderline ||
		style == manPageBoldUnderline()
}
