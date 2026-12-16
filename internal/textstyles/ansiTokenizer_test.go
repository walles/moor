package textstyles

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	log "github.com/sirupsen/logrus"

	"github.com/walles/twin"
	"gotest.tools/v3/assert"

	"github.com/walles/moor/v2/internal/linemetadata"
	"github.com/walles/moor/v2/internal/ptr"
)

const samplesDir = "../../sample-files"

// Convert a cells array to a plain string
func cellsToPlainString(cells []CellWithMetadata) string {
	returnMe := ""
	for _, cell := range cells {
		returnMe += string(cell.Rune)
	}

	return returnMe
}

func getTestFiles(t *testing.T) []string {
	files, err := os.ReadDir(samplesDir)
	assert.NilError(t, err)

	var filenames []string
	for _, file := range files {
		filenames = append(filenames, path.Join(samplesDir, file.Name()))
	}

	return filenames
}

// Verify that we can tokenize all lines in ../sample-files/*
// without logging any errors
func TestTokenize(t *testing.T) {
	log.SetLevel(log.DebugLevel)

	for _, fileName := range getTestFiles(t) {
		t.Run(fileName, func(t *testing.T) {
			fileReader, err := os.Open(fileName)
			if err != nil {
				t.Errorf("Error opening file <%s>: %v", fileName, err)
				return
			}
			defer func() {
				if err := fileReader.Close(); err != nil {
					t.Errorf("Error closing file <%s>: %v", fileName, err)
				}
			}()

			fileScanner := bufio.NewScanner(fileReader)

			// Upping the buffer like this (from a default of 64kb) makes the
			// tests go faster
			fileScanner.Buffer(make([]byte, 1024*1024), 1024*1024)

			var lineIndex *linemetadata.Index
			for fileScanner.Scan() {
				line := fileScanner.Text()
				if lineIndex == nil {
					lineIndex = &linemetadata.Index{}
				} else {
					lineIndex = ptr.To(lineIndex.NonWrappingAdd(1))
				}

				var loglines strings.Builder
				log.SetOutput(&loglines)

				tokens := StyledRunesFromString(Styling{}, line, lineIndex, 0).StyledRunes
				plainString := StripFormatting(line, *lineIndex)
				if len(tokens) != utf8.RuneCountInString(plainString) {
					t.Errorf("%s:%s: len(tokens)=%d, len(plainString)=%d for: <%s>",
						fileName, lineIndex.Format(),
						len(tokens), utf8.RuneCountInString(plainString), line)
					continue
				}

				// Tokens and plain have the same lengths, compare contents
				plainStringChars := []rune(plainString)
				for index, plainChar := range plainStringChars {
					cellChar := tokens[index]
					if cellChar.Rune == plainChar {
						continue
					}

					if cellChar.Rune == '•' && plainChar == 'o' {
						// Pretty bullets on man pages
						continue
					}

					// Chars mismatch!
					plainStringFromCells := cellsToPlainString(tokens)
					positionMarker := strings.Repeat(" ", index) + "^"
					cellCharString := string(cellChar.Rune)
					if !twin.Printable(cellChar.Rune) {
						cellCharString = fmt.Sprint(int(cellChar.Rune))
					}
					plainCharString := string(plainChar)
					if !twin.Printable(plainChar) {
						plainCharString = fmt.Sprint(int(plainChar))
					}
					t.Errorf("%s:%s, 0-based column %d: cell char <%s> != plain char <%s>:\nPlain: %s\nCells: %s\n       %s",
						fileName, lineIndex.Format(), index,
						cellCharString, plainCharString,
						plainString,
						plainStringFromCells,
						positionMarker,
					)
					break
				}

				if len(loglines.String()) != 0 {
					t.Errorf("%s: %s", fileName, loglines.String())
					continue
				}
			}

			assert.NilError(t, fileScanner.Err())
		})
	}
}

func TestAllSupportedTextAttributes(t *testing.T) {
	testCases := []struct {
		name    string
		onCode  string
		offCode string
		attr    twin.AttrMask
	}{
		{name: "bold", onCode: "1", offCode: "22", attr: twin.AttrBold},
		{name: "dim", onCode: "2", offCode: "22", attr: twin.AttrDim},
		{name: "italic", onCode: "3", offCode: "23", attr: twin.AttrItalic},
		{name: "underline", onCode: "4", offCode: "24", attr: twin.AttrUnderline},
		{name: "blink", onCode: "5", offCode: "25", attr: twin.AttrBlink},
		{name: "reverse", onCode: "7", offCode: "27", attr: twin.AttrReverse},
		{name: "hidden", onCode: "8", offCode: "28", attr: twin.AttrHidden},
		{name: "strikethrough", onCode: "9", offCode: "29", attr: twin.AttrStrikeThrough},
	}

	for _, testCase := range testCases {
		tc := testCase
		t.Run(tc.name, func(t *testing.T) {
			input := "a\x1b[" + tc.onCode + "mb\x1b[" + tc.offCode + "mc"
			tokens := StyledRunesFromString(Styling{}, input, nil, 0).StyledRunes

			assert.Equal(t, len(tokens), 3)
			assert.Equal(t, tokens[0], CellWithMetadata{Rune: 'a', Style: twin.StyleDefault})
			assert.Equal(t, tokens[1], CellWithMetadata{Rune: 'b', Style: twin.StyleDefault.WithAttr(tc.attr)})
			assert.Equal(t, tokens[2], CellWithMetadata{Rune: 'c', Style: twin.StyleDefault})
		})
	}
}

func TestManPages(t *testing.T) {
	// Bold
	tokens := StyledRunesFromString(Styling{}, "ab\bbc", nil, 0).StyledRunes
	assert.Equal(t, len(tokens), 3)
	assert.Equal(t, tokens[0], CellWithMetadata{Rune: 'a', Style: twin.StyleDefault})
	assert.Equal(t, tokens[1], CellWithMetadata{Rune: 'b', Style: twin.StyleDefault.WithAttr(twin.AttrBold)})
	assert.Equal(t, tokens[2], CellWithMetadata{Rune: 'c', Style: twin.StyleDefault})

	// Bold underlined underscore, as in a bold italic "a_b"
	boldUnderline := ManPageBold.WithAttr(twin.AttrUnderline)
	tokens = StyledRunesFromString(Styling{}, "_\ba\ba_\b_\b__\bb\bb", nil, 0).StyledRunes
	assert.Equal(t, len(tokens), 3)
	assert.Equal(t, tokens[0], CellWithMetadata{Rune: 'a', Style: boldUnderline})
	assert.Equal(t, tokens[1], CellWithMetadata{Rune: '_', Style: boldUnderline})
	assert.Equal(t, tokens[2], CellWithMetadata{Rune: 'b', Style: boldUnderline})

	// Underline
	tokens = StyledRunesFromString(Styling{}, "a_\bbc", nil, 0).StyledRunes
	assert.Equal(t, len(tokens), 3)
	assert.Equal(t, tokens[0], CellWithMetadata{Rune: 'a', Style: twin.StyleDefault})
	assert.Equal(t, tokens[1], CellWithMetadata{Rune: 'b', Style: twin.StyleDefault.WithAttr(twin.AttrUnderline)})
	assert.Equal(t, tokens[2], CellWithMetadata{Rune: 'c', Style: twin.StyleDefault})

	// Bullet point 1, taken from doing this on my macOS system:
	// env PAGER="hexdump -C" man printf | moor
	tokens = StyledRunesFromString(Styling{}, "a+\b+\bo\bob", nil, 0).StyledRunes
	assert.Equal(t, len(tokens), 3)
	assert.Equal(t, tokens[0], CellWithMetadata{Rune: 'a', Style: twin.StyleDefault})
	assert.Equal(t, tokens[1], CellWithMetadata{Rune: '•', Style: twin.StyleDefault})
	assert.Equal(t, tokens[2], CellWithMetadata{Rune: 'b', Style: twin.StyleDefault})

	// Bullet point 2, taken from doing this using the "fish" shell on my macOS system:
	// man printf | hexdump -C | moor
	tokens = StyledRunesFromString(Styling{}, "a+\bob", nil, 0).StyledRunes
	assert.Equal(t, len(tokens), 3)
	assert.Equal(t, tokens[0], CellWithMetadata{Rune: 'a', Style: twin.StyleDefault})
	assert.Equal(t, tokens[1], CellWithMetadata{Rune: '•', Style: twin.StyleDefault})
	assert.Equal(t, tokens[2], CellWithMetadata{Rune: 'b', Style: twin.StyleDefault})
}

// Linux man pages come with SGR bold and underline rather than backspace
// overstrike. On man pages, those get the man page styles. Escape sequences
// taken from "MAN_KEEP_FORMATTING=1 man ls".
func TestSgrManPages(t *testing.T) {
	defer ResetManPageStyles()

	// Marker styles we can recognize and test for
	ManPageBold = twin.StyleDefault.WithForeground(twin.NewColor16(2))
	ManPageUnderline = twin.StyleDefault.WithForeground(twin.NewColor16(3)).WithAttr(twin.AttrUnderline)

	plainText := twin.StyleDefault.WithForeground(twin.NewColor16(7))
	manPage := Styling{PlainText: plainText, ManPage: true}
	blue := twin.StyleDefault.WithForeground(twin.NewColor16(4))

	for _, tc := range []struct {
		name    string
		styling Styling
		input   string
		middle  twin.Style // Expected style of the "b" in the middle
	}{
		{"Bold", manPage, "a\x1b[1mb\x1b[22mc", ManPageBold},
		{"Underline", manPage, "a\x1b[4mb\x1b[24mc", ManPageUnderline},
		{"Bold underline, merged like for overstrike", manPage, "a\x1b[1m\x1b[4mb\x1b[0mc", ManPageBold.WithAttr(twin.AttrUnderline)},
		{"Bold right after a reset", manPage, "a\x1b[0;1mb\x1b[0mc", ManPageBold},
		{"Colors are left alone", manPage, "a\x1b[34mb\x1b[0mc", blue},
		{"Not a man page, bold stays bold", Styling{PlainText: plainText}, "a\x1b[1mb\x1b[22mc", plainText.WithAttr(twin.AttrBold)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cells := StyledRunesFromString(tc.styling, tc.input, nil, 0).StyledRunes
			assert.Equal(t, len(cells), 3)
			assert.Equal(t, cells[0], CellWithMetadata{Rune: 'a', Style: plainText})
			assert.Equal(t, cells[1], CellWithMetadata{Rune: 'b', Style: tc.middle})
			assert.Equal(t, cells[2], CellWithMetadata{Rune: 'c', Style: plainText})
		})
	}
}

// Headings in Linux man pages are bold with SGR. Escape sequences taken from
// "MAN_KEEP_FORMATTING=1 man ls" and translated man pages.
func TestSgrManPageHeadings(t *testing.T) {
	defer ResetManPageStyles()

	// Marker styles we can recognize and test for
	ManPageBold = twin.StyleDefault.WithForeground(twin.NewColor16(2))
	ManPageHeading = twin.StyleDefault.WithForeground(twin.NewColor16(5))

	manPage := Styling{ManPage: true}

	for _, heading := range []string{
		"\x1b[1mNAME\x1b[0m",
		"\x1b[1mSEE ALSO\x1b[0m",
		"\x1b[1m名前\x1b[0m",
		"\x1b[1mІМʼЯ\x1b[0m",

		// From pod2man and Sphinx
		"\x1b[1mName\x1b[0m",
		"\x1b[1mSee Also\x1b[0m",

		// ALL CAPS, except for letters without an uppercase form, or that the
		// translation tooling failed to uppercase
		"\x1b[1mFUßNOTEN\x1b[0m",
		"\x1b[1mDESCRIçãO\x1b[0m",
		"\x1b[1mΣΥΓΓΡΑΦέΑς\x1b[0m",
	} {
		t.Run(heading, func(t *testing.T) {
			cells := StyledRunesFromString(manPage, heading, nil, 0).StyledRunes
			assert.Assert(t, len(cells) > 0)
			for _, cell := range cells {
				assert.Equal(t, cell.Style, ManPageHeading, "%q", cell.Rune)
			}
		})
	}

	for _, notHeading := range []struct {
		name    string
		styling Styling
		input   string
	}{
		{"Indented", manPage, "   \x1b[1mNAME\x1b[0m"},
		{"Not all bold", manPage, "\x1b[1mNAME\x1b[0m X"},
		{"Not a man page", Styling{}, "\x1b[1mNAME\x1b[0m"},
	} {
		t.Run(notHeading.name, func(t *testing.T) {
			for _, cell := range StyledRunesFromString(notHeading.styling, notHeading.input, nil, 0).StyledRunes {
				assert.Assert(t, cell.Style != ManPageHeading, "%q", cell.Rune)
			}
		})
	}
}

// Themes without a style for man page bold make ManPageBold look just like
// plain text. Plain lines must still not become headings.
func TestSgrManPageHeadingsWithPlainBold(t *testing.T) {
	defer ResetManPageStyles()

	ManPageBold = twin.StyleDefault
	ManPageHeading = twin.StyleDefault.WithForeground(twin.NewColor16(5))

	manPage := Styling{ManPage: true}

	for _, notHeading := range []string{"====", "1234", "LS(1)"} {
		t.Run(notHeading, func(t *testing.T) {
			for _, cell := range StyledRunesFromString(manPage, notHeading, nil, 0).StyledRunes {
				assert.Assert(t, cell.Style != ManPageHeading, "%q", cell.Rune)
			}
		})
	}

	cells := StyledRunesFromString(manPage, "\x1b[1mNAME\x1b[0m", nil, 0).StyledRunes
	assert.Equal(t, len(cells), 4)
	for _, cell := range cells {
		assert.Equal(t, cell.Style, ManPageHeading, "%q", cell.Rune)
	}
}

// The runs of cells styled as ManPageLink, separated by "|"
func manPageLinks(cells []CellWithMetadata) string {
	return cellsStyledAs(cells, ManPageLink)
}

// The runs of cells styled as ManPageOption, separated by "|"
func manPageOptions(cells []CellWithMetadata) string {
	return cellsStyledAs(cells, ManPageOption)
}

// The runs of cells styled as style, hyperlinks ignored, separated by "|"
func cellsStyledAs(cells []CellWithMetadata, style *twin.Style) string {
	text := []rune{}
	for _, cell := range cells {
		if style != nil && cell.Style.WithHyperlink(nil) == *style {
			text = append(text, cell.Rune)
		} else {
			text = append(text, ' ')
		}
	}
	return strings.Join(strings.Fields(string(text)), "|")
}

// Cross-references like "ls(1)". Escape sequences taken from "man -l" output,
// see analyze-detection.py in issue #485.
func TestManPageCrossReferences(t *testing.T) {
	defer ResetManPageStyles()

	ManPageBold = twin.StyleDefault.WithForeground(twin.NewColor16(2))
	ManPageUnderline = twin.StyleDefault.WithForeground(twin.NewColor16(3))
	ManPageHeading = twin.StyleDefault.WithForeground(twin.NewColor16(5))
	ManPageLink = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(6)))

	manPage := Styling{ManPage: true}

	for _, tc := range []struct {
		name    string
		styling Styling
		input   string
		links   string
	}{
		{"Bold name", manPage, "see \x1b[1mls\x1b[22m(1) now", "ls(1)"},
		{"Bold section", manPage, "see \x1b[1mls(1)\x1b[22m now", "ls(1)"},
		{"Plain", manPage, "see ls(1) now", "ls(1)"},
		{"Underlined name", manPage, "see \x1b[4mxauth\x1b[24m(1)", "xauth(1)"},
		{"Overstrike", manPage, "see l\bls\bs(1)", "ls(1)"},
		{"Several", manPage, "\x1b[1mcpio\x1b[22m(1), \x1b[1mtar\x1b[22m(1)", "cpio(1)|tar(1)"},
		{"Section with letters", manPage, "openssl(1SSL) and tparm(3NCURSES)", "openssl(1SSL)|tparm(3NCURSES)"},
		{"Punctuation in the name", manPage, "systemd.unit(5) git-log(1) c++filt(1) Dpkg::Path(3perl)",
			"systemd.unit(5)|git-log(1)|c++filt(1)|Dpkg::Path(3perl)"},
		{"Sentence punctuation", manPage, "(see ls(1)).", "ls(1)"},
		{"At sign in the name", manPage, "user@.service(5) kitten-@-ls(1)", "user@.service(5)|kitten-@-ls(1)"},
		{"Section 0 with letters", manPage, "see limits.h(0p)", "limits.h(0p)"},
		// groff 1.23 renders unescaped "-" as U+2010 HYPHEN. Debian's groff
		// package maps it back to ASCII in /etc/groff/man.local, others may
		// not.
		{"Unicode hyphen", manPage, "see git\u2010log(1)", "git\u2010log(1)"},
		{"Colored", manPage, "see \x1b[34mls(1)\x1b[0m now", "ls(1)"},
		{"Colored name", manPage, "see \x1b[1;31mls\x1b[0m(1)", "ls(1)"},

		{"Code, number", manPage, "htons(1234); PyList_New(0); bell(007); f(0x10)", ""},
		{"Not a section", manPage, "\x1b[1mfile\x1b[22m(s)", ""},
		{"Path", manPage, "/usr/bin/ls(1)", ""},
		{"Not a man page", Styling{}, "see ls(1) now", ""},
		{"Heading wins", manPage, "\x1b[1mLS(1)\x1b[0m", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cells := StyledRunesFromString(tc.styling, tc.input, nil, 0).StyledRunes
			assert.Equal(t, manPageLinks(cells), tc.links)
		})
	}
}

// Cross-references that already are hyperlinks, from groff(7), get the link
// style and keep their hyperlink
func TestManPageCrossReferenceHyperlinks(t *testing.T) {
	defer ResetManPageStyles()

	ManPageUnderline = twin.StyleDefault.WithForeground(twin.NewColor16(3))
	ManPageLink = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(6)))

	input := "see \x1b]8;;man:troff(1)\x1b\\\x1b[4mtroff\x1b[24m(1)\x1b]8;;\x1b\\ now"
	cells := StyledRunesFromString(Styling{ManPage: true}, input, nil, 0).StyledRunes
	assert.Equal(t, manPageLinks(cells), "troff(1)")
	for _, cell := range cells[4:12] {
		url := cell.Style.HyperlinkURL()
		assert.Assert(t, url != nil && *url == "man:troff(1)", "%q", cell.Rune)
	}
}

// URLs like "https://github.com/walles/moor". Escape sequences taken from
// "man -l" output, see analyze-detection.py in issue #485.
func TestManPageUrls(t *testing.T) {
	defer ResetManPageStyles()

	ManPageBold = twin.StyleDefault.WithForeground(twin.NewColor16(2))
	ManPageUnderline = twin.StyleDefault.WithForeground(twin.NewColor16(3))
	ManPageHeading = twin.StyleDefault.WithForeground(twin.NewColor16(5))
	ManPageLink = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(6)))
	// Not a color groff uses
	ManPageOption = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor256(200)))

	manPage := Styling{ManPage: true}

	for _, tc := range []struct {
		name    string
		styling Styling
		input   string
		links   string
	}{
		{"Plain", manPage, "see https://github.com/walles/moor now", "https://github.com/walles/moor"},
		{"Http", manPage, "see http://www.zeegee.com", "http://www.zeegee.com"},
		{"Ftp", manPage, "see ftp://ftp.gnu.org/gnu/", "ftp://ftp.gnu.org/gnu/"},
		{"Sftp", manPage, "curl --compressed-ssh sftp://example.com/", "sftp://example.com/"},
		{"Tftp", manPage, "curl --tftp-no-options tftp://192.168.0.1/", "tftp://192.168.0.1/"},
		{"File", manPage, "see file:///usr/share/doc/git/html/user-manual.html.",
			"file:///usr/share/doc/git/html/user-manual.html"},
		{"Mailto", manPage, "       mailto:someone@example.org", "mailto:someone@example.org"},
		{"Mailto in angle brackets", manPage, "Someone \u27e8mailto:someone@example.org\u27e9",
			"mailto:someone@example.org"},
		{"Underlined", manPage, "\x1b[4mhttps://github.com/alacritty/alacritty/issues\x1b[24m.",
			"https://github.com/alacritty/alacritty/issues"},
		{"Bold", manPage, "       \x1b[1mhttps://example.com/\x1b[22m", "https://example.com/"},
		{"Overstrike", manPage, "       h\bht\btt\btp\bp:\b:/\b//\b/a\ba", "http://a"},
		{"Angle brackets", manPage, "<https://www.openssl.org/source/license.html>.",
			"https://www.openssl.org/source/license.html"},
		{"Quoted", manPage, "\"https://example.com/\" and 'https://example.com/x'",
			"https://example.com/|https://example.com/x"},
		{"Sentence punctuation", manPage, "at https://bugzilla.sudo.ws/, or https://llvm.org/.",
			"https://bugzilla.sudo.ws/|https://llvm.org/"},
		{"Parenthesized", manPage, "SIL International (http://www.sil.org)", "http://www.sil.org"},
		{"Parenthesized sentence", manPage, "(see https://llvm.org/).", "https://llvm.org/"},
		{"Parentheses inside", manPage, "see http://en.wikipedia.org/wiki/Shebang_(Unix).",
			"http://en.wikipedia.org/wiki/Shebang_(Unix)"},
		{"Unbalanced bracket", manPage, "[https://example.com/]", "https://example.com/"},
		{"Unbalanced brace", manPage, "{ url => 'http://cpan.org'}", "http://cpan.org"},
		{"Brace expansion", manPage, "http://{one,two}.example.com", "http://{one,two}.example.com"},
		{"Line continuation", manPage, "  http://10.10.0.1:8000/,\\", "http://10.10.0.1:8000/"},
		{"Query and fragment", manPage, "https://savannah.gnu.org/support/?group=autoconf#top",
			"https://savannah.gnu.org/support/?group=autoconf#top"},
		{"Curly quotes", manPage, "“https://example.com/”", "https://example.com/"},
		{"Ideographic full stop", manPage, "请参阅 https://example.com/。", "https://example.com/"},
		{"Non-ASCII", manPage, "http://☃.net", "http://☃.net"},
		// groff 1.23 renders unescaped "-" as U+2010 HYPHEN, also where it
		// splits a URL over two lines
		{"Unicode hyphen inside", manPage, "https://example.com/foo\u2010bar", "https://example.com/foo\u2010bar"},
		{"Split over two lines", manPage, "at  https://argcom\u2010", "https://argcom"},
		{"Red", manPage, "\x1b[31mhttps://chrony-project.org/\x1b[0m.", "https://chrony-project.org/"},
		{"Background", manPage, "\x1b[41mhttps://example.com/\x1b[0m", "https://example.com/"},
		// From login(1) and git-commit(1)
		{"Blue", manPage, "(see \x1b[34mhttps://systemd.io/CREDENTIALS/\x1b[0m).", "https://systemd.io/CREDENTIALS/"},
		{"Blue and bold", manPage,
			"(See \x1b[34m\x1b[1mhttps://developercertificate.org \x1b[0m\x1b[1m\x1b[22mfor the one",
			"https://developercertificate.org"},
		{"Hyperlinked", manPage,
			"\x1b]8;;https://savannah.gnu.org/\x1b\\https://savannah.gnu.org/\x1b]8;;\x1b\\",
			"https://savannah.gnu.org/"},
		{"Dash inside", manPage, "       \x1b[1mhttps://gitlab.com/apparmor/-/issues\x1b[22m",
			"https://gitlab.com/apparmor/-/issues"},
		{"Cross-reference inside", manPage, "https://man7.org/ls(1)", "https://man7.org/ls(1)"},
		{"With cross-reference", manPage, "ls(1), https://example.com/", "ls(1)|https://example.com/"},

		{"Scheme only", manPage, "https:// and http://. Or file://\"\" and the mailto: scheme", ""},
		{"Not a scheme", manPage, "the http_proxy variable, xhttp://a", ""},
		{"Not a man page", Styling{}, "see https://example.com/", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cells := StyledRunesFromString(tc.styling, tc.input, nil, 0).StyledRunes
			assert.Equal(t, manPageLinks(cells), tc.links)
			assert.Equal(t, manPageOptions(cells), "")
		})
	}
}

// With themes where the link style is the same as bold, options inside bold
// URLs must not be styled. bw and swapoff are like that.
func TestManPageUrlsWithBoldLinkStyle(t *testing.T) {
	defer ResetManPageStyles()

	ManPageBold = twin.StyleDefault.WithAttr(twin.AttrBold)
	ManPageLink = ptr.To(ManPageBold)
	ManPageOption = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(4)))

	input := "\x1b[1mhttps://example.com/a/-foo\x1b[22m"
	cells := StyledRunesFromString(Styling{ManPage: true}, input, nil, 0).StyledRunes
	assert.Equal(t, manPageOptions(cells), "")
	assert.Equal(t, manPageLinks(cells), "https://example.com/a/-foo")
}

// Unprintable characters stay highlighted, and end the URL
func TestManPageUrlWithUnprintable(t *testing.T) {
	defer ResetManPageStyles()

	ManPageLink = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(6)))

	cells := StyledRunesFromString(Styling{ManPage: true}, "https://example.com/a\x01b", nil, 0).StyledRunes
	assert.Equal(t, manPageLinks(cells), "https://example.com/a")
	assert.Equal(t, cells[21].Style, styleUnprintable)
}

// URLs that already are hyperlinks keep their hyperlink
func TestManPageUrlHyperlinks(t *testing.T) {
	defer ResetManPageStyles()

	ManPageLink = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(6)))

	url := "https://savannah.gnu.org/support/?group=autoconf"
	input := "\x1b]8;;" + url + "\x1b\\https://savan\u2010\x1b]8;;\x1b\\"
	cells := StyledRunesFromString(Styling{ManPage: true}, input, nil, 0).StyledRunes
	assert.Equal(t, manPageLinks(cells), "https://savan")
	for _, cell := range cells {
		assert.Assert(t, cell.Style.HyperlinkURL() != nil && *cell.Style.HyperlinkURL() == url, "%q", cell.Rune)
	}
}

// With no link style, URLs keep the underline groff gave them
func TestManPageUrlsUnstyled(t *testing.T) {
	defer ResetManPageStyles()

	ManPageUnderline = twin.StyleDefault.WithForeground(twin.NewColor16(3))
	ManPageLink = nil

	cells := StyledRunesFromString(Styling{ManPage: true}, "\x1b[4mhttp://a\x1b[24m", nil, 0).StyledRunes
	assert.Equal(t, len(cells), 8)
	for _, cell := range cells {
		assert.Equal(t, cell.Style, ManPageUnderline, "%q", cell.Rune)
	}
}

// Options like "-l" or "--all". Escape sequences taken from "man -l" output,
// see analyze-detection.py in issue #485.
func TestManPageOptions(t *testing.T) {
	defer ResetManPageStyles()

	ManPageBold = twin.StyleDefault.WithForeground(twin.NewColor16(2))
	ManPageUnderline = twin.StyleDefault.WithForeground(twin.NewColor16(3))
	ManPageHeading = twin.StyleDefault.WithForeground(twin.NewColor16(5))
	ManPageLink = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(6)))
	ManPageOption = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(4)))

	manPage := Styling{ManPage: true}

	for _, tc := range []struct {
		name    string
		styling Styling
		input   string
		options string
	}{
		{"Bold short", manPage, "       \x1b[1m-l\x1b[22m     use a long listing format", "-l"},
		{"Bold long", manPage, "       \x1b[1m--all\x1b[22m", "--all"},
		{"Underlined", manPage, "See also \x1b[4m--data\x1b[24m.", "--data"},
		{"Bold underlined", manPage, "\x1b[1;4m--data\x1b[0m", "--data"},
		{"Overstrike", manPage, "       -\b-l\bl, -\b--\b-a\bal\bll\bl", "-l|--all"},
		{"Short and long", manPage, "       \x1b[1m-a\x1b[22m, \x1b[1m--all\x1b[22m", "-a|--all"},
		{"Digit", manPage, "\x1b[1m-1\x1b[22m     list one file per line", "-1"},
		{"Dashes inside", manPage, "       \x1b[1m--no-group\x1b[22m", "--no-group"},
		{"Synopsis", manPage, "zramctl [\x1b[1m-f\x1b[22m | zramdev] [\x1b[1m-s \x1b[4msize\x1b[24m\x1b[22m]", "-f|-s"},
		{"Argument", manPage, "       \x1b[1m--check-prefix prefix\x1b[22m", "--check-prefix"},
		{"Value", manPage, "\x1b[1m--color=\x1b[4mWHEN\x1b[0m", "--color"},
		{"One run", manPage, "       \x1b[1m-U, --user USER\x1b[22m", "-U|--user"},
		{"One run, long first", manPage, "       \x1b[1m--help, -h\x1b[22m", "--help|-h"},
		{"Alternatives", manPage, "\x1b[1m-r | --remote\x1b[22m and \x1b[1m-U/--user-group\x1b[22m", "-r|--remote|-U|--user-group"},
		{"Command line", manPage, "       \x1b[1mgit diff --cached\x1b[22m", "--cached"},
		{"Parenthesized", manPage, "(\x1b[1m-dd\x1b[22m even more)", "-dd"},
		{"Serbian quotes", manPage, "ни „\x1b[1m--man\x1b[22m“ ни „\x1b[1m--cat\x1b[22m“", "--man|--cat"},
		{"Ideographic comma", manPage, "\x1b[1m-w\x1b[22m、\x1b[1m-W\x1b[22m", "-w|-W"},
		{"Ideographic full stop", manPage, "原有效。\x1b[1m-D\x1b[22m 之后", "-D"},
		{"Guillemets", manPage, "«\x1b[1m--profile\x1b[22m dpkg»", "--profile"},
		{"Swedish quotes", manPage, "till ”\x1b[1m-FRSXMQ\x1b[22m”", "-FRSXMQ"},
		{"Optional value", manPage, "       \x1b[1m--wait[=SECONDS]\x1b[22m", "--wait"},
		{"Sentence punctuation", manPage, "see \x1b[1m--resizefs.\x1b[22m", "--resizefs"},
		{"Hyperlinked", manPage, "       \x1b]8;;https://example.com/\x1b\\\x1b[1m--all\x1b[22m\x1b]8;;\x1b\\", "--all"},
		// groff 1.23 renders unescaped "-" as U+2010 HYPHEN. Debian's groff
		// package maps it back to ASCII in /etc/groff/man.local, others may
		// not.
		{"Unicode hyphens", manPage, "       \x1b[1m\u2010\u2010no\u2010group\x1b[22m", "\u2010\u2010no\u2010group"},

		{"Plain", manPage, "zstd -9 or ls --long", ""},
		{"Bare dashes", manPage, "\x1b[1m-\x1b[22m and \x1b[1m--\x1b[22m", ""},
		{"Dash inside a word", manPage, "\x1b[4mname\x1b[24m\x1b[1m-default\x1b[22m \x1b[1mmachine-gcc\x1b[22m", ""},
		{"Negative number", manPage, "\x1b[1mPASS_MAX_DAYS =-1\x1b[22m", ""},
		{"Colored", manPage, "\x1b[1;34m--all\x1b[0m", ""},
		{"Not a man page", Styling{}, "\x1b[1m--all\x1b[22m", ""},
		{"Heading wins", manPage, "\x1b[1m-X\x1b[0m", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cells := StyledRunesFromString(tc.styling, tc.input, nil, 0).StyledRunes
			assert.Equal(t, manPageOptions(cells), tc.options)
		})
	}
}

// Options and cross-references on the same line each get their own style
func TestManPageOptionsAndCrossReferences(t *testing.T) {
	defer ResetManPageStyles()

	ManPageLink = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(6)))
	ManPageOption = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(4)))

	input := "\x1b[1m--color\x1b[22m, see \x1b[1mdircolors\x1b[22m(1)"
	cells := StyledRunesFromString(Styling{ManPage: true}, input, nil, 0).StyledRunes
	assert.Equal(t, manPageOptions(cells), "--color")
	assert.Equal(t, manPageLinks(cells), "dircolors(1)")
}

// With no option style, options keep the bold or underline groff gave them
func TestManPageOptionsUnstyled(t *testing.T) {
	defer ResetManPageStyles()

	ManPageBold = twin.StyleDefault.WithForeground(twin.NewColor16(2))
	ManPageOption = nil

	cells := StyledRunesFromString(Styling{ManPage: true}, "  \x1b[1m--all\x1b[22m", nil, 0).StyledRunes
	assert.Equal(t, len(cells), 7)
	for _, cell := range cells[2:] {
		assert.Equal(t, cell.Style, ManPageBold, "%q", cell.Rune)
	}
}

// Hyperlinked man page text gets the man page styles, and keeps its hyperlink
func TestSgrManPageHyperlinks(t *testing.T) {
	defer ResetManPageStyles()

	ManPageBold = twin.StyleDefault.WithForeground(twin.NewColor16(2))
	ManPageUnderline = twin.StyleDefault.WithForeground(twin.NewColor16(3))

	url := "https://example.com/"
	for _, tc := range []struct {
		name     string
		input    string
		expected twin.Style
	}{
		{"Bold", "\x1b]8;;" + url + "\x1b\\\x1b[1mb\x1b[22m\x1b]8;;\x1b\\", ManPageBold},
		{"Underline", "\x1b]8;;" + url + "\x1b\\\x1b[4mb\x1b[24m\x1b]8;;\x1b\\", ManPageUnderline},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Indented like man page text, so that a bold line isn't a heading
			cells := StyledRunesFromString(Styling{ManPage: true}, "       "+tc.input, nil, 0).StyledRunes
			assert.Equal(t, len(cells), 8)
			expected := tc.expected.WithHyperlink(&url)
			assert.Assert(t, cells[7].Style.Equal(expected), "%v", cells[7].Style)
		})
	}
}

// An SGR reset inside a hyperlink gives twin.StyleDefault with that hyperlink,
// rather than the plain text style. That is still plain man page text.
func TestManPageCrossReferencesAfterResetInHyperlink(t *testing.T) {
	defer ResetManPageStyles()

	ManPageLink = ptr.To(twin.StyleDefault.WithForeground(twin.NewColor16(6)))

	plainText := twin.StyleDefault.WithForeground(twin.NewColor16(7))
	input := "see \x1b]8;;man:ls(1)\x1b\\\x1b[1mls\x1b[0m(1)\x1b]8;;\x1b\\"
	cells := StyledRunesFromString(Styling{PlainText: plainText, ManPage: true}, input, nil, 0).StyledRunes
	assert.Equal(t, manPageLinks(cells), "ls(1)")
}

// Hyperlinked man page headings keep their hyperlinks
func TestSgrManPageHeadingHyperlinks(t *testing.T) {
	defer ResetManPageStyles()

	ManPageHeading = twin.StyleDefault.WithForeground(twin.NewColor16(5))

	url := "https://example.com/"
	input := "\x1b]8;;" + url + "\x1b\\\x1b[1mNAME\x1b[22m\x1b]8;;\x1b\\"
	cells := StyledRunesFromString(Styling{ManPage: true}, input, nil, 0).StyledRunes
	assert.Equal(t, len(cells), 4)
	for _, cell := range cells {
		assert.Assert(t, cell.Style.Equal(ManPageHeading.WithHyperlink(&url)), "%q: %v", cell.Rune, cell.Style)
	}
}

// With no link style, cross-references keep the bold or underline groff gave
// them
func TestManPageCrossReferencesUnstyled(t *testing.T) {
	defer ResetManPageStyles()

	ManPageBold = twin.StyleDefault.WithForeground(twin.NewColor16(2))
	ManPageLink = nil

	cells := StyledRunesFromString(Styling{ManPage: true}, "\x1b[1mls\x1b[22m(1)", nil, 0).StyledRunes
	assert.Equal(t, len(cells), 5)
	assert.Equal(t, cells[0].Style, ManPageBold)
	assert.Equal(t, cells[2].Style, twin.StyleDefault)
}

func TestManPageHeadings(t *testing.T) {
	// Set a marker style we can recognize and test for
	ManPageHeading = twin.StyleDefault.WithForeground(twin.NewColor16(2))

	manPageHeading := ""
	for _, char := range "JOHAN HELLO" {
		manPageHeading += string(char) + "\b" + string(char)
	}

	mixedCase := ""
	for _, char := range "Johan Hello" {
		mixedCase += string(char) + "\b" + string(char)
	}

	// A line with only man page bold caps should be considered a heading
	for _, token := range StyledRunesFromString(Styling{}, manPageHeading, nil, 0).StyledRunes {
		assert.Equal(t, token.Style, ManPageHeading)
	}

	// Odd strike counts are not emboldened cells, so this is not a heading.
	// https://github.com/walles/moor/issues/472
	oddStrikes := "N\bN\bNA\bA\bA"
	assert.Assert(t, manPageHeadingFromString(oddStrikes) == nil)

	// A line with only non-man-page bold caps should not be considered a heading
	wrongKindOfBold := "\x1b[1mJOHAN HELLO"
	for _, token := range StyledRunesFromString(Styling{}, wrongKindOfBold, nil, 0).StyledRunes {
		assert.Equal(t, token.Style, twin.StyleDefault.WithAttr(twin.AttrBold))
	}

	// Mixed case headings come from pod2man and Sphinx, like "Name"
	for _, token := range StyledRunesFromString(Styling{}, mixedCase, nil, 0).StyledRunes {
		assert.Equal(t, token.Style, ManPageHeading)
	}
}

// Man pages can ask for artificial emboldening using ".bd", for example ".bd B
// 3". grotty in groff 1.22.4 (Ubuntu 22.04) then repeats each overstruck cell,
// separated by a backspace. Emboldened cells should render just like the plain
// ones.
//
// https://github.com/walles/moor/issues/472
func TestManPageEmboldened(t *testing.T) {
	// Captured from "GROFF_NO_SGR=1 MAN_KEEP_FORMATTING=1 man -l" in an Ubuntu
	// 22.04 container.
	//
	// For readability, '<' stands for backspace and is replaced before parsing.
	testCases := []struct {
		name       string
		plain      string
		emboldened string
	}{
		{
			name:       "bold",
			plain:      "b<bo<ol<ld<d",
			emboldened: "b<b<b<bo<o<o<ol<l<l<ld<d<d<d",
		},
		{
			// From "system_var" in the getconf man page
			name:       "bold underscore",
			plain:      "m<m_<_v<v",
			emboldened: "m<m<m<m_<_<_<_v<v<v<v",
		},
		{
			name:       "underline",
			plain:      "_<i_<t_<a_<l",
			emboldened: "_<i<_<i_<t<_<t_<a<_<a_<l<_<l",
		},
		{
			name:       "bold underline",
			plain:      "_<b<b_<o<o_<l<l_<d<d_<i<i_<t<t_<l<l",
			emboldened: "_<b<b<_<b<b_<o<o<_<o<o_<l<l<_<l<l_<d<d<_<d<d_<i<i<_<i<i_<t<t<_<t<t_<l<l<_<l<l",
		},
		{
			name:       "bold bullet",
			plain:      "+<+<o<o",
			emboldened: "+<+<o<o<+<+<o<o",
		},
		{
			// From the getconf man page
			name:       "heading",
			plain:      "N<NA<AM<ME<E",
			emboldened: "N<N<N<NA<A<A<AM<M<M<ME<E<E<E",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			plainString := strings.ReplaceAll(tc.plain, "<", "\b")
			plain := StyledRunesFromString(Styling{}, plainString, nil, 0).StyledRunes
			for _, cell := range plain {
				// Unparsed backspaces render as '<'
				assert.Assert(t, cell.Rune != '<', "Plain sequence should parse without leftover backspaces")
			}

			emboldenedString := strings.ReplaceAll(tc.emboldened, "<", "\b")
			emboldened := StyledRunesFromString(Styling{}, emboldenedString, nil, 0).StyledRunes
			assert.DeepEqual(t, emboldened, plain)

			// Search uses the stripped string, so it must match what's on
			// screen for search hits to be highlighted in the right place
			onScreen := ""
			for _, cell := range emboldened {
				onScreen += string(cell.Rune)
			}
			assert.Equal(t, StripFormatting(emboldenedString, linemetadata.Index{}), onScreen)
		})
	}
}

func TestConsumeCompositeColorHappy(t *testing.T) {
	// 8 bit color
	// Example from: https://github.com/walles/moor/issues/14
	newIndex, color, err := consumeCompositeColor([]uint{38, 5, 74}, 0)
	assert.NilError(t, err)
	assert.Equal(t, newIndex, 3)
	assert.Equal(t, *color, twin.NewColor256(74))

	// 24 bit color
	newIndex, color, err = consumeCompositeColor([]uint{38, 2, 10, 20, 30}, 0)
	assert.NilError(t, err)
	assert.Equal(t, newIndex, 5)
	assert.Equal(t, *color, twin.NewColor24Bit(10, 20, 30))
}

func TestConsumeCompositeColorBadPrefix(t *testing.T) {
	// 8 bit color
	// Example from: https://github.com/walles/moor/issues/14
	_, color, err := consumeCompositeColor([]uint{29}, 0)
	assert.Equal(t, err.Error(), "unknown start of color sequence <29>, expected 38 (foreground), 48 (background) or 58 (underline): <CSI 29m>")
	assert.Assert(t, color == nil)
}

func TestConsumeCompositeColorBadType(t *testing.T) {
	_, color, err := consumeCompositeColor([]uint{38, 4}, 0)
	// https://en.wikipedia.org/wiki/ANSI_escape_code#Colors
	assert.Equal(t, err.Error(), "unknown color type <4>, expected 5 (8 bit color) or 2 (24 bit color): <CSI 38;4m>")
	assert.Assert(t, color == nil)
}

func TestConsumeCompositeColorIncomplete(t *testing.T) {
	_, color, err := consumeCompositeColor([]uint{38}, 0)
	assert.Equal(t, err.Error(), "incomplete color sequence: <CSI 38m>")
	assert.Assert(t, color == nil)
}

func TestConsumeCompositeColorIncomplete8Bit(t *testing.T) {
	_, color, err := consumeCompositeColor([]uint{38, 5}, 0)
	assert.Equal(t, err.Error(), "incomplete 8 bit color sequence: <CSI 38;5m>")
	assert.Assert(t, color == nil)
}

func TestConsumeCompositeColorIncomplete24Bit(t *testing.T) {
	_, color, err := consumeCompositeColor([]uint{38, 2, 10, 20}, 0)
	assert.Equal(t, err.Error(), "incomplete 24 bit color sequence, expected N8;2;R;G;Bm: <CSI 38;2;10;20m>")
	assert.Assert(t, color == nil)
}

func TestRawUpdateStyle(t *testing.T) {
	numberColored, _, err := rawUpdateStyle(twin.StyleDefault, "33m", make([]uint, 0))
	assert.NilError(t, err)
	assert.Equal(t, numberColored, twin.StyleDefault.WithForeground(twin.NewColor16(3)))
}

// Test with the recommended terminator ESC-backslash.
//
// Ref: https://gist.github.com/egmontkob/eb114294efbcd5adb1944c9f3cb5feda#the-escape-sequence
func TestHyperlink_escBackslash(t *testing.T) {
	url := "http://example.com"

	tokens := StyledRunesFromString(Styling{}, "a\x1b]8;;"+url+"\x1b\\bc\x1b]8;;\x1b\\d", nil, 0).StyledRunes

	assert.DeepEqual(t, tokens, []CellWithMetadata{
		{Rune: 'a', Style: twin.StyleDefault},
		{Rune: 'b', Style: twin.StyleDefault.WithHyperlink(&url)},
		{Rune: 'c', Style: twin.StyleDefault.WithHyperlink(&url)},
		{Rune: 'd', Style: twin.StyleDefault},
	},
		cmp.Comparer(func(a, b CellWithMetadata) bool { return a.Equal(b) }))
}

// Test with the not-recommended terminator BELL (ASCII 7).
//
// Ref: https://gist.github.com/egmontkob/eb114294efbcd5adb1944c9f3cb5feda#the-escape-sequence
func TestHyperlink_bell(t *testing.T) {
	url := "http://example.com"

	tokens := StyledRunesFromString(Styling{}, "a\x1b]8;;"+url+"\x07bc\x1b]8;;\x07d", nil, 0).StyledRunes

	assert.DeepEqual(t, tokens, []CellWithMetadata{
		{Rune: 'a', Style: twin.StyleDefault},
		{Rune: 'b', Style: twin.StyleDefault.WithHyperlink(&url)},
		{Rune: 'c', Style: twin.StyleDefault.WithHyperlink(&url)},
		{Rune: 'd', Style: twin.StyleDefault},
	},
		cmp.Comparer(func(a, b CellWithMetadata) bool { return a.Equal(b) }))
}

// Test with some other ESC sequence than ESC-backslash
func TestHyperlink_nonTerminatingEsc(t *testing.T) {
	complete := "a\x1b]8;;https://example.com\x1bbc"
	tokens := StyledRunesFromString(Styling{}, complete, nil, 0).StyledRunes

	// This should not be treated as any link
	for i := 0; i < len(complete); i++ {
		if complete[i] == '\x1b' {
			// These get special rendering, if everything else matches that's
			// good enough.
			continue
		}
		assert.Equal(t, tokens[i], CellWithMetadata{Rune: rune(complete[i]), Style: twin.StyleDefault},
			"i=%d, c=%s, tokens=%v", i, string(complete[i]), tokens)
	}
}

func TestHyperlink_incomplete(t *testing.T) {
	complete := "a\x1b]8;;X\x1b\\"

	for l := len(complete) - 1; l >= 0; l-- {
		incomplete := complete[:l]
		t.Run(fmt.Sprintf("l=%d incomplete=<%s>", l, strings.ReplaceAll(incomplete, "\x1b", "ESC")), func(t *testing.T) {
			tokens := StyledRunesFromString(Styling{}, incomplete, nil, 0).StyledRunes

			for i := 0; i < l; i++ {
				if complete[i] == '\x1b' {
					// These get special rendering, if everything else matches
					// that's good enough.
					continue
				}
				assert.Equal(t, tokens[i], CellWithMetadata{Rune: rune(complete[i]), Style: twin.StyleDefault})
			}
		})
	}
}

func TestRawUpdateStyleResetDoesNotAffectHyperlink(t *testing.T) {
	url := "file:///Users/johan/src/riff/src/refiner.rs"
	styleWithLink := twin.StyleDefault.WithHyperlink(&url)

	// ESC[m should reset style, but not touch the hyperlink
	updated, _, err := rawUpdateStyle(styleWithLink, "m", nil)
	assert.NilError(t, err)
	assert.Assert(t, updated.HyperlinkURL() != nil)
	assert.Equal(t, *updated.HyperlinkURL(), url)
}

// Ref: https://github.com/walles/moor/issues/372
func TestIssue372(t *testing.T) {
	const maxCellsCount = 10

	// Load test data once
	data, err := os.ReadFile(path.Join(samplesDir, "issue-372.txt"))
	assert.NilError(t, err)

	// Expect one newline terminated line
	lines := strings.Split(string(data), "\n")
	assert.Equal(t, 2, len(lines))
	assert.Equal(t, 0, len(lines[1]))

	styled := StyledRunesFromString(Styling{}, lines[0], nil, maxCellsCount).StyledRunes
	assert.Equal(t, len(styled), maxCellsCount)
}

// The cells count budget is in cells, not in input runes. Man page backspace
// formatting puts several input runes into one cell, so a line mixing that with
// ANSI escape sequences must still deliver the full requested number of cells.
//
// The escape sequence matters: the budget is only consulted at part boundaries,
// and a line with no escapes at all takes a plain text shortcut.
func TestManPageFormattingDeliversRequestedCellsCount(t *testing.T) {
	const requestedCellsCount = 10

	// Nine cells worth of man page formatting, each cell made from more than one
	// input rune
	prefixes := map[string]string{
		// Five runes per cell: '_', backspace, 𝕏, backspace, 𝕏
		"bold underline": strings.Repeat("_\b\U0001D54F\b\U0001D54F", 9),

		// Seven runes per cell: '+', backspace, '+', backspace, 'o', backspace, 'o'
		"bullet": strings.Repeat("+\b+\bo\bo", 9),
	}

	for name, prefix := range prefixes {
		t.Run(name, func(t *testing.T) {
			line := prefix + "\x1b[31m" + strings.Repeat("x", 5000)

			styled := StyledRunesFromString(Styling{}, line, nil, requestedCellsCount).StyledRunes
			assert.Equal(t, len(styled), requestedCellsCount)
		})
	}
}

// A TAB is one input rune rendering as up to TabSize cells, so tab expansion
// must stop once the cells limit is reached. The final TAB is rendered up to its
// tab stop rather than cut in half, so the result can overshoot by up to
// TabSize-1 cells. What it must not do is scale with the length of the line.
func TestTabExpansionRespectsCellsLimit(t *testing.T) {
	const requestedCellsCount = 10

	// Far more tabs than the limit leaves room for
	line := strings.Repeat("\t", 500)

	styled := StyledRunesFromString(Styling{}, line, nil, requestedCellsCount).StyledRunes

	assert.Assert(t, len(styled) >= requestedCellsCount,
		"got %d cells, want at least the %d requested", len(styled), requestedCellsCount)
	assert.Assert(t, len(styled) < requestedCellsCount+TabSize,
		"got %d cells, want fewer than %d", len(styled), requestedCellsCount+TabSize)
}

// Cutting a render short at the cells limit must not change the cells we do
// deliver: a limited render is a prefix of an unlimited one, also when the
// escape sequences sit beyond the bytes we scan for them.
func TestCellsLimitOnlyTruncates(t *testing.T) {
	// The prefixes below are one cell short of this, so they probe all but one
	// percent of the byte budget. Enough that a maxBytesPerCell one single byte
	// too small still fails this test.
	const requestedCellsCount = 100

	// Each prefix renders as requestedCellsCount-1 cells, so the escape sequence
	// right after it still lands inside the requested range
	prefixes := map[string]string{
		"plain": strings.Repeat("x", requestedCellsCount-1),

		// The densest cell there is, eleven bytes: see maxBytesPerCell
		"bold underline": strings.Repeat("_\b\U0001D54F\b\U0001D54F", requestedCellsCount-1),
	}

	for name, prefix := range prefixes {
		t.Run(name, func(t *testing.T) {
			// Something red after the prefix, then twice the escape sequence scan
			// window worth of text, so that the scan really does get cut short
			line := prefix + "\x1b[31m" + strings.Repeat("y", 2*requestedCellsCount*maxBytesPerCell)

			unlimited := StyledRunesFromString(Styling{}, line, nil, 0).StyledRunes
			limited := StyledRunesFromString(Styling{}, line, nil, requestedCellsCount).StyledRunes

			assert.Equal(t, len(limited), requestedCellsCount)
			assert.DeepEqual(t,
				limited,
				unlimited[:requestedCellsCount],
				cmp.AllowUnexported(twin.Style{}))
		})
	}
}

// Escape sequences cost input bytes but render no cells, so a line can carry
// arbitrarily many of them before its first visible cell. The cells limit must
// still deliver the cells that are there.
func TestCellsLimitCountsCellsNotEscapeBytes(t *testing.T) {
	const requestedCellsCount = 4

	// Red on, red off, over and over. Renders nothing, while taking up many times
	// the requested cells' worth of input bytes.
	noopEscapes := strings.Repeat("\x1b[31m\x1b[m", requestedCellsCount*maxBytesPerCell)
	line := noopEscapes + "\x1b[1m" + strings.Repeat("x", requestedCellsCount)

	styled := StyledRunesFromString(Styling{}, line, nil, requestedCellsCount).StyledRunes

	assert.Equal(t, len(styled), requestedCellsCount)
	for _, cell := range styled {
		assert.Equal(t, cell.Rune, 'x')
		assert.Equal(t, cell.Style, twin.StyleDefault.WithAttr(twin.AttrBold))
	}
}

// Man pages are pre-formatted to the terminal width, so their overstrike
// formatting always sits near the start of a line. Detection only scans that
// far, which keeps it cheap on lines that are not man page formatting at all.
//
// Measured over 14801 man pages from /usr/share/man and Homebrew, at MANWIDTH
// 80 and 400: the first overstrike is at most 203 bytes into its line, and at
// most 654 bytes into the page.
func TestHasManPageFormattingOnlyScansLineStart(t *testing.T) {
	// Comfortably past any scan window, so this fails for an unlimited scan.
	const farAway = 1024 * 1024

	overstrike := "b\x08bo\x08ol\x08ld\x08d"

	t.Run("near the start is detected", func(t *testing.T) {
		// 654 bytes is the deepest any surveyed man page needed
		line := strings.Repeat("x", 654) + overstrike
		assert.Assert(t, HasManPageFormatting(line))
	})

	t.Run("far into the line is not detected", func(t *testing.T) {
		line := strings.Repeat("x", farAway) + overstrike
		assert.Assert(t, !HasManPageFormatting(line))
	})

	t.Run("unformatted long line is not detected", func(t *testing.T) {
		assert.Assert(t, !HasManPageFormatting(strings.Repeat("x", farAway)))
	})
}

// Benchmark stripping formatting from a colored git diff sample.
// To run:
//
//	go test -bench=BenchmarkStripFormatting -benchmem ./...
func BenchmarkStripFormatting(b *testing.B) {
	// Load sample input once
	data, err := os.ReadFile(path.Join(samplesDir, "gitdiff-color.txt"))
	if err != nil {
		b.Fatalf("read sample: %v", err)
	}

	lines := strings.Split(string(data), "\n")
	// Set processed bytes per iteration
	b.SetBytes(int64(len(data)))

	for b.Loop() {
		for _, line := range lines {
			// We ignore the output; benchmarking execution time only
			_ = StripFormatting(line, linemetadata.Index{})
		}
	}
}

// Benchmark stripping formatting from a colored git diff sample.
// To run:
//
//	go test -bench=BenchmarkStripFormattingUnformattedInput -benchmem ./...
func BenchmarkStripFormattingUnformattedInput(b *testing.B) {
	// Load sample input once
	data, err := os.ReadFile(path.Join(samplesDir, "gitdiff-color.txt"))
	if err != nil {
		b.Fatalf("read sample: %v", err)
	}

	// Remove formatting before benchmarking
	var unformatted strings.Builder
	formattedLines := strings.SplitSeq(string(data), "\n")
	for line := range formattedLines {
		unformatted.WriteString(StripFormatting(line, linemetadata.Index{}))
		unformatted.WriteString("\n")
	}

	lines := strings.Split(unformatted.String(), "\n")
	// Set processed bytes per iteration
	b.SetBytes(int64(len(unformatted.String())))

	for b.Loop() {
		for _, line := range lines {
			// We ignore the output; benchmarking execution time only
			_ = StripFormatting(line, linemetadata.Index{})
		}
	}
}

// A huge line starting with an escape sequence. Lines with no escape sequences
// have a shortcut in styledStringsFromString(); this benchmark measures what
// happens when we can't take it.
func BenchmarkStyledRunesFromHugeAnsiLine(b *testing.B) {
	line := "\x1b[31m" + strings.Repeat("x", 5*1024*1024)
	b.SetBytes(int64(len(line)))

	for b.Loop() {
		// 81 is what an 80 column terminal asks for, see HighlightedTokens()
		// callers
		StyledRunesFromString(Styling{}, line, nil, 81)
	}
}
