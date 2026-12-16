package textstyles

import "unicode"

var urlSchemes = [][]rune{
	[]rune("https://"),
	[]rune("http://"),
	[]rune("ftp://"),
	[]rune("sftp://"),
	[]rune("tftp://"),
	[]rune("file://"),
	[]rune("mailto:"),
}

// Style URLs in man pages, like "https://github.com/walles/moor", as
// ManPageLink.
//
// Trailing sentence punctuation and unbalanced closing brackets are left out,
// so "(see https://llvm.org/)." styles "https://llvm.org/" only.
//
// The continuation of a URL split over two lines stays unstyled.
//
// URLs get this style whatever styling they had, like bold or a color.
// Hyperlinks are kept.
func styleManPageUrls(cells []CellWithMetadata) {
	if ManPageLink == nil {
		return
	}

	for i := 0; i < len(cells); i++ {
		if i > 0 && isAsciiLetter(cells[i-1].Rune) {
			// Like "xhttp://"
			continue
		}

		schemeEnd := urlSchemeEnd(cells, i)
		if schemeEnd < 0 {
			continue
		}

		end := urlEnd(cells, i, schemeEnd)
		if end <= schemeEnd {
			continue
		}

		for j := i; j < end; j++ {
			cells[j].Style = ManPageLink.WithHyperlink(cells[j].Style.HyperlinkURL())
		}

		i = end - 1
	}
}

// If a URL scheme like "https://" starts at index start, return the index
// after it. Otherwise -1.
func urlSchemeEnd(cells []CellWithMetadata, start int) int {
	for _, scheme := range urlSchemes {
		if start+len(scheme) > len(cells) {
			continue
		}

		matches := true
		for j, char := range scheme {
			if cells[start+j].Rune != char {
				matches = false
				break
			}
		}
		if matches {
			return start + len(scheme)
		}
	}

	return -1
}

// Return the index after the URL that starts at index start.
func urlEnd(cells []CellWithMetadata, start int, schemeEnd int) int {
	end := schemeEnd
	for end < len(cells) && isUrlRune(cells[end].Rune) && cells[end].Style != styleUnprintable {
		end++
	}

	for end > schemeEnd {
		switch cells[end-1].Rune {
		case '.', ',', ';', ':', '!', '?', '\'', '\\', '‐':
			// Sentence punctuation, a shell line continuation, or groff's
			// hyphen where it splits a URL over two lines
			end--
			continue
		case ')':
			if isUnbalanced(cells[start:end], '(', ')') {
				end--
				continue
			}
		case ']':
			if isUnbalanced(cells[start:end], '[', ']') {
				end--
				continue
			}
		case '}':
			if isUnbalanced(cells[start:end], '{', '}') {
				end--
				continue
			}
		}

		break
	}

	return end
}

// True if cells has more closing than opening brackets
func isUnbalanced(cells []CellWithMetadata, open rune, close rune) bool {
	depth := 0
	for _, cell := range cells {
		switch cell.Rune {
		case open:
			depth++
		case close:
			depth--
		}
	}

	return depth < 0
}

// Printable ASCII except '<', '>' and '"', which often surround URLs, and
// non-ASCII except spaces and punctuation, like quotes and CJK full stops.
//
// groff 1.23 renders an unescaped "-" as U+2010 HYPHEN, unless the system maps
// it back to ASCII like Debian does, so we accept that too.
func isUrlRune(char rune) bool {
	if char == '‐' {
		return true
	}

	if char < 0x80 {
		return char > ' ' && char < 0x7f && char != '<' && char != '>' && char != '"'
	}

	return !unicode.IsSpace(char) && !unicode.IsPunct(char)
}
