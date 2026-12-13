package textstyles

import (
	"unicode"

	"github.com/walles/twin"
)

// Style man page cross-references, like "ls(1)", as ManPageLink.
//
// A cross-reference is a name followed by a section: one digit 1-9, then
// optionally letters, as in "openssl(1SSL)". Or 0 followed by letters, as in
// "limits.h(0p)"; a bare 0 is more likely code, like "PyList_New(0)". groff may make the name or the
// section bold or underlined, or neither, so this goes by the text only.
//
// Hyperlinks are kept. Cross-references with any other styling, like a color,
// are left alone.
func styleManPageCrossReferences(cells []CellWithMetadata, plainText twin.Style) {
	if ManPageLink == nil {
		return
	}

	for i := range cells {
		if cells[i].Rune != '(' {
			continue
		}

		end := crossReferenceSectionEnd(cells, i)
		if end < 0 {
			continue
		}

		start := crossReferenceNameStart(cells, i)
		if start < 0 {
			continue
		}

		restylable := true
		for _, cell := range cells[start:end] {
			if !isManPageTextStyle(cell.Style, plainText) {
				restylable = false
				break
			}
		}
		if !restylable {
			continue
		}

		for j := start; j < end; j++ {
			cells[j].Style = ManPageLink.WithHyperlink(cells[j].Style.HyperlinkURL())
		}
	}
}

// Given the index of a '(', return the index after the matching ')' if a
// section number is in between. Otherwise -1.
func crossReferenceSectionEnd(cells []CellWithMetadata, open int) int {
	i := open + 1
	if i >= len(cells) || cells[i].Rune < '0' || cells[i].Rune > '9' {
		return -1
	}
	sectionZero := cells[i].Rune == '0'
	i++

	lettersStart := i
	for i < len(cells) && isAsciiLetter(cells[i].Rune) {
		i++
	}

	if sectionZero && i == lettersStart {
		return -1
	}

	if i >= len(cells) || cells[i].Rune != ')' {
		return -1
	}

	return i + 1
}

// Given the index of a '(', return the index of the first character of the
// page name before it. -1 if there is no page name.
func crossReferenceNameStart(cells []CellWithMetadata, open int) int {
	start := open
	for start > 0 && isPageNameRune(cells[start-1].Rune) {
		start--
	}

	if start == open {
		return -1
	}

	first := cells[start].Rune
	if !unicode.IsLetter(first) && first != '_' {
		// Like "-x(1)" or "1(1)"
		return -1
	}

	if start > 0 && cells[start-1].Rune == '/' {
		// A file path, like "/usr/bin/ls(1)"
		return -1
	}

	return start
}

// Page names can be like "systemd.unit", "git-log", "c++filt", "Dpkg::Path" or
// "user@.service".
//
// groff 1.23 renders an unescaped "-" as U+2010 HYPHEN, unless the system
// maps it back to ASCII like Debian does, so we accept both.
func isPageNameRune(char rune) bool {
	if unicode.IsLetter(char) || unicode.IsDigit(char) {
		return true
	}

	switch char {
	case '_', '.', '+', ':', '-', '@', '\u2010':
		return true
	}

	return false
}

func isAsciiLetter(char rune) bool {
	return (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z')
}

// True if style is how man page text without colors looks: plain, bold,
// underlined or both, maybe hyperlinked.
//
// Like isSgrBoldOrUnderline(), this accepts twin.StyleDefault as plain. An SGR
// reset inside a hyperlink gives us twin.StyleDefault with that hyperlink, and
// that isn't turned into plainText.
func isManPageTextStyle(style twin.Style, plainText twin.Style) bool {
	style = style.WithHyperlink(nil)
	return style == plainText ||
		style == twin.StyleDefault ||
		style == ManPageBold ||
		style == ManPageUnderline ||
		style == manPageBoldUnderline()
}
