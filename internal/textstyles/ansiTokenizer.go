// This package handles styled strings. It can strip styling from strings and it
// can turn a styled string into a series of screen cells. Some global variables
// can be used to configure how various things are rendered.
package textstyles

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/walles/twin"

	"github.com/walles/moor/v2/internal/linemetadata"
	"github.com/walles/moor/v2/internal/ptr"
)

// How do we render unprintable characters?
type UnprintableStyleT int

const (
	UnprintableStyleHighlight UnprintableStyleT = iota
	UnprintableStyleWhitespace
)

var UnprintableStyle UnprintableStyleT

// These three styles will be configured from styling.go
var ManPageBold, ManPageUnderline, ManPageHeading = manPageStyleDefaults()

// The man page styles moor uses before styling.go has had its say.
func manPageStyleDefaults() (bold twin.Style, underline twin.Style, heading twin.Style) {
	return twin.StyleDefault.WithAttr(twin.AttrBold),
		twin.StyleDefault.WithAttr(twin.AttrUnderline),
		twin.StyleDefault.WithAttr(twin.AttrBold)
}

// How unprintable characters are highlighted with UnprintableStyleHighlight.
// Specs: https://en.wikipedia.org/wiki/ANSI_escape_code#3-bit_and_4-bit
var styleUnprintable = twin.StyleDefault.WithBackground(twin.NewColor16(1)).WithForeground(twin.NewColor16(7))

// Style for man page cross-references, like "ls(1)", and URLs. Configured
// from styling.go. With nil, they get no style of their own, and look like any
// other bold, underlined or plain man page text.
var ManPageLink *twin.Style

// Style for man page options, like "--all". Configured from styling.go. With
// nil, they get no style of their own, and look like any other bold or
// underlined man page text.
var ManPageOption *twin.Style

// ResetManPageStyles restores the man page styles to their defaults. Meant for
// tests that change them, so that they don't leak into other tests.
func ResetManPageStyles() {
	ManPageBold, ManPageUnderline, ManPageHeading = manPageStyleDefaults()
	ManPageLink = nil
	ManPageOption = nil
}

// How to style the text of one input
type Styling struct {
	// How text without any formatting of its own is styled
	PlainText twin.Style

	// True if the input is a man page
	ManPage bool
}

// This is what less (version 581.2 on macOS) defaults to
var TabSize = 8

const BACKSPACE = '\b'

type StyledRunesWithTrailer struct {
	StyledRunes []CellWithMetadata

	// Style for padding the rest of the screen row, once StyledRunes run out. A
	// "clear to end of line" escape sequence in the input sets this, so that the
	// cleared part of the row gets the style that was in effect. twin.StyleDefault
	// means no padding is needed.
	Trailer twin.Style

	ContainsSearchHit bool
}

func isPlain(s string) bool {
	for i := 0; i < len(s); i++ {
		byteAtIndex := s[i]
		if byteAtIndex < 32 {
			return false
		}
		if byteAtIndex > 127 {
			return false
		}
	}

	return true
}

// lineIndex is only used for error reporting
func StripFormatting(s string, lineIndex linemetadata.Index) string {
	if isPlain(s) {
		return s
	}

	stripped := strings.Builder{}
	stripped.Grow(len(s)) // This makes BenchmarkStripFormatting 6% faster
	runeCount := 0

	styledStringsFromString(twin.StyleDefault, s, &lineIndex, 0, func(str string, style twin.Style) int {
		for _, runeValue := range runesFromStyledString(_StyledString{String: str, Style: style}) {
			switch runeValue {

			case '\x09': // TAB
				for {
					stripped.WriteRune(' ')
					runeCount++

					if runeCount%TabSize == 0 {
						// We arrived at the next tab stop
						break
					}
				}

			case '�': // Go's broken-UTF8 marker
				switch UnprintableStyle {
				case UnprintableStyleHighlight:
					stripped.WriteRune('?')
				case UnprintableStyleWhitespace:
					stripped.WriteRune(' ')
				default:
					panic(fmt.Errorf("Unsupported unprintable-style: %#v", UnprintableStyle))
				}
				runeCount++

			case BACKSPACE:
				stripped.WriteRune('<')
				runeCount++

			default:
				if !twin.Printable(runeValue) {
					stripped.WriteRune('?')
					runeCount++
					continue
				}
				stripped.WriteRune(runeValue)
				runeCount++
			}
		}

		return runeCount
	})

	return stripped.String()
}

// Turn a (formatted) string into a series of screen cells
//
// The prefix will be prepended to the string before parsing. The lineIndex is
// used for error reporting.
//
// maxCellsCount: at most this many cells will be included in the result. If 0,
// there is no limit. For BenchmarkRenderHugeLine() performance.
//
// With a limit set, the returned Trailer is only accurate if fewer than
// maxCellsCount cells came back. A full result fills the row, so there is
// nothing left for the trailer to paint.
func StyledRunesFromString(styling Styling, s string, lineIndex *linemetadata.Index, maxCellsCount int) StyledRunesWithTrailer {
	// No styling.ManPage check here. Backspace overstrike is man page output
	// by itself, also in fragments like "man ls | grep -A3 OPTIONS" that man
	// page detection misses. SGR headings do need the check, since SGR bold
	// all caps lines like "ERROR" are common elsewhere.
	manPageHeading := manPageHeadingFromString(s)
	if manPageHeading != nil {
		return *manPageHeading
	}

	capacity := len(s)
	if maxCellsCount > 0 && maxCellsCount < capacity {
		capacity = maxCellsCount
	}
	cells := make([]CellWithMetadata, 0, capacity)

	// For man page heading detection. Decided from the SGR styles, since
	// ManPageBold may look just like plain text.
	allTextIsBold := true

	trailer := styledStringsFromString(styling.PlainText, s, lineIndex, maxCellsCount, func(str string, style twin.Style) int {
		if styling.ManPage {
			if !isSgrBold(style, styling.PlainText) && strings.TrimSpace(str) != "" {
				allTextIsBold = false
			}
			style = manPageStyleFromSgr(style, styling.PlainText)
		}

		// Ask only for the cells we still have room for
		remainingCellsCount := 0 // Zero means no limit
		if maxCellsCount > 0 {
			remainingCellsCount = maxCellsCount - len(cells)
			if remainingCellsCount <= 0 {
				return len(cells)
			}
		}

		for _, token := range tokensFromStyledString(_StyledString{String: str, Style: style}, remainingCellsCount) {
			if maxCellsCount > 0 && len(cells) >= maxCellsCount {
				// Enough cells. We check here rather than trusting the token
				// count, because one token can render as several cells.
				break
			}

			switch token.Rune {

			case '\x09': // TAB
				for {
					cells = append(cells, CellWithMetadata{
						Rune:  ' ',
						Style: style,
					})

					if (len(cells))%TabSize == 0 {
						// We arrived at the next tab stop
						break
					}
				}

			case '�': // Go's broken-UTF8 marker
				switch UnprintableStyle {
				case UnprintableStyleHighlight:
					cells = append(cells, CellWithMetadata{
						Rune:  '?',
						Style: styleUnprintable,
					})
				case UnprintableStyleWhitespace:
					cells = append(cells, CellWithMetadata{
						Rune:  '?',
						Style: twin.StyleDefault,
					})
				default:
					panic(fmt.Errorf("Unsupported unprintable-style: %#v", UnprintableStyle))
				}

			case BACKSPACE:
				cells = append(cells, CellWithMetadata{
					Rune:  '<',
					Style: styleUnprintable,
				})

			default:
				if !twin.Printable(token.Rune) {
					switch UnprintableStyle {
					case UnprintableStyleHighlight:
						cells = append(cells, CellWithMetadata{
							Rune:  '?',
							Style: styleUnprintable,
						})
					case UnprintableStyleWhitespace:
						cells = append(cells, CellWithMetadata{
							Rune:  ' ',
							Style: twin.StyleDefault,
						})
					default:
						panic(fmt.Errorf("Unsupported unprintable-style: %#v", UnprintableStyle))
					}
					continue
				}
				cells = append(cells, CellWithMetadata{
					Rune:  token.Rune,
					Style: token.Style,
				})
			}
		}

		return len(cells)
	})

	// A full result may have been cut short, so we can't tell whether the rest
	// of the line would still be a heading
	complete := maxCellsCount == 0 || len(cells) < maxCellsCount
	if styling.ManPage && complete && allTextIsBold && isManPageHeadingCells(cells) {
		for i := range cells {
			cells[i].Style = ManPageHeading.WithHyperlink(cells[i].Style.HyperlinkURL())
		}
	} else if styling.ManPage {
		styleManPageOptions(cells, styling.PlainText)

		// After options, so that URLs win over them
		styleManPageUrls(cells)
		styleManPageCrossReferences(cells)
	}

	return StyledRunesWithTrailer{
		StyledRunes: cells,
		Trailer:     trailer,

		// Populated in Line.HighlightedTokens(), where the search hit
		// highlighting happens
		ContainsSearchHit: false,
	}
}

// Run consume, then also consume any backspace separated repeats of the same
// cell. That's what grotty in groff 1.22.4 emits for man pages asking for
// artificial emboldening using ".bd", as in '_<x<_<x' for an emboldened
// underlined 'x'. The repeats render just like the first one.
//
// https://github.com/walles/moor/issues/472
func consumeEmboldened(runes *lazyRunes, consume func(*lazyRunes) *twin.StyledRune) *twin.StyledRune {
	result := consume(runes)
	if result == nil {
		return nil
	}

	for {
		backspace := runes.getRelative(1)
		if backspace == nil || *backspace != BACKSPACE {
			return result
		}

		// Look for a repeat in a copy, so we can back out if there is none.
		// The copy shares lookahead storage with the original, which is fine
		// since both decode the same string into the same positions.
		probe := *runes
		probe.next() // Skip last rune of the previous cell
		probe.next() // Skip backspace

		repeat := consume(&probe)
		if repeat == nil || *repeat != *result {
			return result
		}

		*runes = probe
	}
}

// Like parseManPageHeading(), but for cells from SGR styled text that is all
// bold. A heading starts at the first column and has no lowercase letters.
func isManPageHeadingCells(cells []CellWithMetadata) bool {
	if len(cells) == 0 || unicode.IsSpace(cells[0].Rune) {
		return false
	}

	for _, cell := range cells {
		if unicode.IsLower(cell.Rune) {
			return false
		}
	}

	return true
}

// Merge ManPageUnderline attributes into ManPageBold to form boldUnderline.
// Based on the screenshots here: https://github.com/walles/moor/issues/310
func manPageBoldUnderline() twin.Style {
	boldUnderline := ManPageBold
	if ManPageUnderline.HasAttr(twin.AttrUnderline) {
		boldUnderline = boldUnderline.WithAttr(twin.AttrUnderline)
	}
	if ManPageUnderline.HasAttr(twin.AttrItalic) {
		boldUnderline = boldUnderline.WithAttr(twin.AttrItalic)
	}
	return boldUnderline
}

// Man pages from groff with SGR output, the Linux default, come with SGR bold
// and underline. Give those the same styles as backspace encoded bold and
// underline. Hyperlinks are kept. Anything else, like a color, is left alone.
func manPageStyleFromSgr(style twin.Style, plainTextStyle twin.Style) twin.Style {
	if !isSgrBoldOrUnderline(style, plainTextStyle) {
		return style
	}

	bold := style.HasAttr(twin.AttrBold)
	underline := style.HasAttr(twin.AttrUnderline)
	switch {
	case bold && underline:
		return manPageBoldUnderline().WithHyperlink(style.HyperlinkURL())
	case bold:
		return ManPageBold.WithHyperlink(style.HyperlinkURL())
	case underline:
		return ManPageUnderline.WithHyperlink(style.HyperlinkURL())
	default:
		return style
	}
}

// True if style is plain text with nothing but bold and / or underline, and
// maybe a hyperlink, added
func isSgrBoldOrUnderline(style twin.Style, plainTextStyle twin.Style) bool {
	base := style.WithHyperlink(nil).WithoutAttr(twin.AttrBold).WithoutAttr(twin.AttrUnderline)
	return base == plainTextStyle || base == twin.StyleDefault
}

// True if style is plain text with nothing but bold added
func isSgrBold(style twin.Style, plainTextStyle twin.Style) bool {
	return style.HasAttr(twin.AttrBold) &&
		!style.HasAttr(twin.AttrUnderline) &&
		isSgrBoldOrUnderline(style, plainTextStyle)
}

// Consume '_<x<x', where '<' is backspace and the result is a bold underlined 'x'
func consumeBoldUnderline(runes *lazyRunes) *twin.StyledRune {
	if runes.getRelative(4) == nil {
		// Not enough runes left for a bold underline
		return nil
	}

	if *runes.getRelative(0) != '_' {
		// No initial underscore
		return nil
	}

	if *runes.getRelative(1) != BACKSPACE {
		// No first backspace
		return nil
	}

	if *runes.getRelative(2) != *runes.getRelative(4) {
		// Runes don't match
		return nil
	}

	afterCell := runes.getRelative(5)
	if *runes.getRelative(2) == '_' && afterCell != nil && *afterCell == BACKSPACE {
		// '_<_<_<' is the start of an emboldened bold underscore, '_<_' + '<'
		// + '_<_'. Leave that to consumeBold(), which lets consumeEmboldened()
		// take the repeat: https://github.com/walles/moor/issues/472
		return nil
	}

	if *runes.getRelative(3) != BACKSPACE {
		// No second backspace
		return nil
	}

	boldUnderline := manPageBoldUnderline()

	// We have a match!
	result := &twin.StyledRune{
		Rune:  *runes.getRelative(4),
		Style: boldUnderline,
	}

	runes.next() // Skip underscore
	runes.next() // Skip first backspace
	runes.next() // Skip first rune
	runes.next() // Skip second backspace
	// Do not skip last rune, our caller will do that

	return result
}

// Consume 'x<x', where '<' is backspace and the result is a bold 'x'
func consumeBold(runes *lazyRunes) *twin.StyledRune {
	if runes.getRelative(2) == nil {
		// Not enough runes left for a bold
		return nil
	}

	if *runes.getRelative(1) != BACKSPACE {
		// No backspace in the middle, never mind
		return nil
	}

	if *runes.getRelative(0) != *runes.getRelative(2) {
		// First and last rune not the same, never mind
		return nil
	}

	result := &twin.StyledRune{
		Rune:  *runes.getRelative(0),
		Style: ManPageBold,
	}

	runes.next() // Skip first rune
	runes.next() // Skip backspace
	// Do not skip last rune, our caller will do that

	return result
}

// Consume '_<x', where '<' is backspace and the result is an underlined 'x'
func consumeUnderline(runes *lazyRunes) *twin.StyledRune {
	if runes.getRelative(2) == nil {
		// Not enough runes left for a underline
		return nil
	}

	if *runes.getRelative(1) != BACKSPACE {
		// No backspace in the middle, never mind
		return nil
	}

	if *runes.getRelative(0) != '_' {
		// No underline, never mind
		return nil
	}

	// We have a match!
	result := &twin.StyledRune{
		Rune:  *runes.getRelative(2),
		Style: ManPageUnderline,
	}

	runes.next() // Skip underscore
	runes.next() // Skip backspace
	// Do not skip last rune, our caller will do that

	return result
}

// Consume '+<+<o<o' / '+<o', where '<' is backspace and the result is a unicode bullet.
//
// Used on man pages, try "man printf" on macOS for one example.
func consumeBullet(runes *lazyRunes) *twin.StyledRune {
	patterns := [][]rune{[]rune("+\bo"), []rune("+\b+\bo\bo")}
	for _, pattern := range patterns {
		mismatch := false
		for delta, patternRune := range pattern {
			char := runes.getRelative(delta)
			if char == nil {
				// Not enough runes left for bullet pattern
				mismatch = true
				break
			}

			if patternRune != *char {
				// Bullet pattern mismatch, never mind
				mismatch = true
				break
			}
		}
		if mismatch {
			continue
		}

		// We have a match!
		retsult := &twin.StyledRune{
			Rune:  '•', // Unicode bullet point
			Style: twin.StyleDefault,
		}

		// Skip all runes in the pattern except the last one, since our caller
		// will skip that
		for i := 0; i < len(pattern)-1; i++ {
			runes.next()
		}

		return retsult
	}

	return nil
}

func runesFromStyledString(styledString _StyledString) string {
	hasBackspace := slices.Contains([]byte(styledString.String), BACKSPACE)

	if !hasBackspace {
		// Shortcut when there's no backspace based formatting to worry about
		return styledString.String
	}

	// Special handling for man page formatted lines
	cells := tokensFromStyledString(styledString, 0)
	returnMe := strings.Builder{}
	returnMe.Grow(len(cells))
	for _, cell := range cells {
		returnMe.WriteRune(cell.Rune)
	}

	return returnMe.String()
}

// maxCellsCount: at most this many cells will be included in the result. If 0,
// there is no limit. For BenchmarkRenderHugeLine() performance.
func tokensFromStyledString(styledString _StyledString, maxCellsCount int) []twin.StyledRune {
	maxBackspaceCheck := len(styledString.String)
	if maxCellsCount > 0 && maxCellsCount < maxBackspaceCheck {
		maxBackspaceCheck = maxCellsCount + 20 // Some extra to account for backspaces further out
	}
	if maxBackspaceCheck > len(styledString.String) {
		maxBackspaceCheck = len(styledString.String)
	}
	if !strings.ContainsRune(styledString.String[:maxBackspaceCheck], BACKSPACE) {
		// Shortcut when there's no backspace based formatting to worry about
		returnCellsCount := len(styledString.String)
		if maxCellsCount > 0 && returnCellsCount > maxCellsCount {
			returnCellsCount = maxCellsCount
		}
		tokens := make([]twin.StyledRune, 0, returnCellsCount)
		for _, runeValue := range styledString.String {
			if len(tokens) == cap(tokens) {
				// We have enough runes, stop here
				break
			}

			tokens = append(tokens, twin.StyledRune{
				Rune:  runeValue,
				Style: styledString.Style,
			})
		}
		return tokens
	}

	tokens := make([]twin.StyledRune, 0, maxCellsCount)

	// Special handling for man page formatted lines. If this is updated you
	// must update HasManPageFormatting() as well.
	for runes := (lazyRunes{str: styledString.String}); runes.getRelative(0) != nil; runes.next() {
		if maxCellsCount > 0 && len(tokens) >= maxCellsCount {
			// We have enough runes, stop here
			break
		}

		token := consumeEmboldened(&runes, consumeBullet)
		if token != nil {
			tokens = append(tokens, *token)
			continue
		}

		token = consumeEmboldened(&runes, consumeBoldUnderline)
		if token != nil {
			tokens = append(tokens, *token)
			continue
		}

		token = consumeEmboldened(&runes, consumeBold)
		if token != nil {
			tokens = append(tokens, *token)
			continue
		}

		token = consumeEmboldened(&runes, consumeUnderline)
		if token != nil {
			tokens = append(tokens, *token)
			continue
		}

		tokens = append(tokens, twin.StyledRune{
			Rune:  *runes.getRelative(0),
			Style: styledString.Style,
		})
	}

	return tokens
}

// How far into a line we look for man page formatting. Man pages are
// pre-formatted to a fixed width, so their overstrike sits near the start of a
// line: across 14801 man pages from /usr/share/man and Homebrew the deepest was
// 44 bytes in at MANWIDTH 80, and 203 bytes at MANWIDTH 400.
//
// That is about half a byte per column, so this budget covers pages formatted
// for a 4000 column terminal. A constant rather than our own terminal width,
// because what matters is the width the page was formatted for, and that can be
// wider than the terminal we are showing it in.
const manPageFormattingScanBytes = 2 * 1024

// Like tokensFromStyledString(), but only checks without building any formatting
//
// Only the first manPageFormattingScanBytes bytes are examined, so formatting
// further in goes unnoticed. Performance sensitive, see BenchmarkDetectManPage()
// and TestHasManPageFormattingOnlyScansLineStart().
func HasManPageFormatting(s string) bool {
	if len(s) > manPageFormattingScanBytes {
		// Cutting mid-rune is fine, the partial rune decodes into
		// utf8.RuneError which matches none of the formatting we look for.
		s = s[:manPageFormattingScanBytes]
	}

	for runes := (lazyRunes{str: s}); runes.getRelative(0) != nil; runes.next() {
		consumed := consumeBullet(&runes)
		if consumed != nil {
			return true
		}

		consumed = consumeBoldUnderline(&runes)
		if consumed != nil {
			return true
		}

		consumed = consumeBold(&runes)
		if consumed != nil {
			return true
		}

		consumed = consumeUnderline(&runes)
		if consumed != nil {
			return true
		}
	}

	return false
}

type _StyledString struct {
	String string
	Style  twin.Style
}

// To avoid allocations, our caller is expected to provide us with a
// pre-allocated numbersBuffer for storing the result.
//
// This function is part of the hot code path while searching, so we want it to
// be fast.
//
// # Benchmarking instructions
//
//	go test -benchmem -run='^$' -bench=BenchmarkHighlightedSearch . ./...
func splitIntoNumbers(s string, numbersBuffer []uint) ([]uint, error) {
	numbers := numbersBuffer[:0]

	afterLastSeparator := 0
	for i, char := range s {
		if char >= '0' && char <= '9' {
			continue
		}

		if char == ';' || char == ':' {
			numberString := s[afterLastSeparator:i]
			if numberString == "" {
				numbers = append(numbers, 0)
				continue
			}

			number, err := strconv.ParseUint(numberString, 10, 64)
			if err != nil {
				return numbers, err
			}
			numbers = append(numbers, uint(number))
			afterLastSeparator = i + 1
			continue
		}

		return numbers, fmt.Errorf("Unrecognized character in <%s>: %c", s, char)
	}

	// Now we have to handle the last number
	numberString := s[afterLastSeparator:]
	if numberString == "" {
		numbers = append(numbers, 0)
		return numbers, nil
	}
	number, err := strconv.ParseUint(numberString, 10, 64)
	if err != nil {
		return numbers, err
	}
	numbers = append(numbers, uint(number))

	return numbers, nil
}

// rawUpdateStyle parses a string of the form "33m" into changes to style. This
// is what comes after ESC[ in an ANSI SGR sequence.
func rawUpdateStyle(style twin.Style, escapeSequenceWithoutHeader string, numbersBuffer []uint) (twin.Style, []uint, error) {
	if len(escapeSequenceWithoutHeader) == 0 {
		return style, numbersBuffer, fmt.Errorf("empty escape sequence, expected at least an ending letter")
	}
	if escapeSequenceWithoutHeader[len(escapeSequenceWithoutHeader)-1] != 'm' {
		return style, numbersBuffer, fmt.Errorf("escape sequence does not end with 'm': %s", escapeSequenceWithoutHeader)
	}

	numbersBuffer, err := splitIntoNumbers(escapeSequenceWithoutHeader[:len(escapeSequenceWithoutHeader)-1], numbersBuffer)
	if err != nil {
		return style, numbersBuffer, fmt.Errorf("splitIntoNumbers: %w", err)
	}

	index := 0
	for index < len(numbersBuffer) {
		number := numbersBuffer[index]
		index++
		switch number {
		case 0:
			// SGR Reset should not affect the OSC8 hyperlink
			style = twin.StyleDefault.WithHyperlink(style.HyperlinkURL())

		case 1:
			style = style.WithAttr(twin.AttrBold)

		case 2:
			style = style.WithAttr(twin.AttrDim)

		case 3:
			style = style.WithAttr(twin.AttrItalic)

		case 4:
			style = style.WithAttr(twin.AttrUnderline)

		case 5:
			style = style.WithAttr(twin.AttrBlink)

		case 7:
			style = style.WithAttr(twin.AttrReverse)

		case 8:
			style = style.WithAttr(twin.AttrHidden)

		case 9:
			style = style.WithAttr(twin.AttrStrikeThrough)

		case 22:
			style = style.WithoutAttr(twin.AttrBold).WithoutAttr(twin.AttrDim)

		case 23:
			style = style.WithoutAttr(twin.AttrItalic)

		case 24:
			style = style.WithoutAttr(twin.AttrUnderline)

		case 25:
			style = style.WithoutAttr(twin.AttrBlink)

		case 27:
			style = style.WithoutAttr(twin.AttrReverse)

		case 28:
			style = style.WithoutAttr(twin.AttrHidden)

		case 29:
			style = style.WithoutAttr(twin.AttrStrikeThrough)

		// Foreground colors, https://pkg.go.dev/github.com/gdamore/tcell#Color
		case 30:
			style = style.WithForeground(twin.NewColor16(0))
		case 31:
			style = style.WithForeground(twin.NewColor16(1))
		case 32:
			style = style.WithForeground(twin.NewColor16(2))
		case 33:
			style = style.WithForeground(twin.NewColor16(3))
		case 34:
			style = style.WithForeground(twin.NewColor16(4))
		case 35:
			style = style.WithForeground(twin.NewColor16(5))
		case 36:
			style = style.WithForeground(twin.NewColor16(6))
		case 37:
			style = style.WithForeground(twin.NewColor16(7))
		case 38:
			var err error
			var color *twin.Color
			index, color, err = consumeCompositeColor(numbersBuffer, index-1)
			if err != nil {
				return style, numbersBuffer, fmt.Errorf("Foreground: %w", err)
			}
			style = style.WithForeground(*color)
		case 39:
			style = style.WithForeground(twin.ColorDefault)

		// Background colors, see https://pkg.go.dev/github.com/gdamore/Color
		case 40:
			style = style.WithBackground(twin.NewColor16(0))
		case 41:
			style = style.WithBackground(twin.NewColor16(1))
		case 42:
			style = style.WithBackground(twin.NewColor16(2))
		case 43:
			style = style.WithBackground(twin.NewColor16(3))
		case 44:
			style = style.WithBackground(twin.NewColor16(4))
		case 45:
			style = style.WithBackground(twin.NewColor16(5))
		case 46:
			style = style.WithBackground(twin.NewColor16(6))
		case 47:
			style = style.WithBackground(twin.NewColor16(7))
		case 48:
			var err error
			var color *twin.Color
			index, color, err = consumeCompositeColor(numbersBuffer, index-1)
			if err != nil {
				return style, numbersBuffer, fmt.Errorf("Background: %w", err)
			}
			style = style.WithBackground(*color)
		case 49:
			style = style.WithBackground(twin.ColorDefault)

		case 58:
			var err error
			var color *twin.Color
			index, color, err = consumeCompositeColor(numbersBuffer, index-1)
			if err != nil {
				return style, numbersBuffer, fmt.Errorf("Underline: %w", err)
			}
			style = style.WithUnderlineColor(*color)

		case 59:
			style = style.WithUnderlineColor(twin.ColorDefault)

		// Bright foreground colors: see https://pkg.go.dev/github.com/gdamore/Color
		//
		// After testing vs less and cat on iTerm2 3.3.9 / macOS Catalina
		// 10.15.4 that's how they seem to handle this, tested with:
		// * TERM=xterm-256color
		// * TERM=screen-256color
		case 90:
			style = style.WithForeground(twin.NewColor16(8))
		case 91:
			style = style.WithForeground(twin.NewColor16(9))
		case 92:
			style = style.WithForeground(twin.NewColor16(10))
		case 93:
			style = style.WithForeground(twin.NewColor16(11))
		case 94:
			style = style.WithForeground(twin.NewColor16(12))
		case 95:
			style = style.WithForeground(twin.NewColor16(13))
		case 96:
			style = style.WithForeground(twin.NewColor16(14))
		case 97:
			style = style.WithForeground(twin.NewColor16(15))

		case 100:
			style = style.WithBackground(twin.NewColor16(8))
		case 101:
			style = style.WithBackground(twin.NewColor16(9))
		case 102:
			style = style.WithBackground(twin.NewColor16(10))
		case 103:
			style = style.WithBackground(twin.NewColor16(11))
		case 104:
			style = style.WithBackground(twin.NewColor16(12))
		case 105:
			style = style.WithBackground(twin.NewColor16(13))
		case 106:
			style = style.WithBackground(twin.NewColor16(14))
		case 107:
			style = style.WithBackground(twin.NewColor16(15))

		default:
			return style, numbersBuffer, fmt.Errorf("Unrecognized ANSI SGR code <%d>", number)
		}
	}

	return style, numbersBuffer, nil
}

func joinUints(ints []uint) string {
	joinedWithBrackets := strings.ReplaceAll(fmt.Sprint(ints), " ", ";")
	joined := joinedWithBrackets[1 : len(joinedWithBrackets)-1]
	return joined
}

// numbers is a list of numbers from a ANSI SGR string
// index points to either 38 or 48 in that string
//
// This method will return:
//   - The first index in the string that this function did not consume
//   - A color value that can be applied to a style
func consumeCompositeColor(numbers []uint, index int) (int, *twin.Color, error) {
	baseIndex := index
	if numbers[index] != 38 && numbers[index] != 48 && numbers[index] != 58 {
		err := fmt.Errorf(
			"unknown start of color sequence <%d>, expected 38 (foreground), 48 (background) or 58 (underline): <CSI %sm>",
			numbers[index],
			joinUints(numbers[baseIndex:]))
		return -1, nil, err
	}

	index++
	if index >= len(numbers) {
		err := fmt.Errorf(
			"incomplete color sequence: <CSI %sm>",
			joinUints(numbers[baseIndex:]))
		return -1, nil, err
	}

	if numbers[index] == 5 {
		// Handle 8 bit color
		index++
		if index >= len(numbers) {
			err := fmt.Errorf(
				"incomplete 8 bit color sequence: <CSI %sm>",
				joinUints(numbers[baseIndex:]))
			return -1, nil, err
		}

		colorNumber := numbers[index]

		return index + 1, ptr.To(twin.NewColor256(uint8(colorNumber))), nil
	}

	if numbers[index] == 2 {
		// Handle 24 bit color
		rIndex := index + 1
		gIndex := index + 2
		bIndex := index + 3
		if bIndex >= len(numbers) {
			err := fmt.Errorf(
				"incomplete 24 bit color sequence, expected N8;2;R;G;Bm: <CSI %sm>",
				joinUints(numbers[baseIndex:]))

			return -1, nil, err
		}

		rValue := uint8(numbers[rIndex])
		gValue := uint8(numbers[gIndex])
		bValue := uint8(numbers[bIndex])

		return bIndex + 1, ptr.To(twin.NewColor24Bit(rValue, gValue, bValue)), nil
	}

	err := fmt.Errorf(
		"unknown color type <%d>, expected 5 (8 bit color) or 2 (24 bit color): <CSI %sm>",
		numbers[index],
		joinUints(numbers[baseIndex:]))

	return -1, nil, err
}
