package search

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charlievieth/strcase"
)

type Search struct {
	// The search string as the user typed it, including any leading "!"
	asTyped string

	// The pattern to look for, without any leading "!"
	findMe string

	// If true, lines *not* matching findMe are hits
	inverse bool

	// If this is false it means the input has to be interpreted as a regexp.
	isSubstringSearch bool

	hasUppercase bool

	pattern *regexp.Regexp
}

func (search Search) Equals(other Search) bool {
	return search.asTyped == other.asTyped
}

func (search Search) String() string {
	return search.asTyped
}

func For(s string) Search {
	search := Search{}
	search.For(s)
	return search
}

func (search *Search) For(s string) *Search {
	search.asTyped = s
	search.inverse = strings.HasPrefix(s, "!")
	if search.inverse {
		// Like in less: https://github.com/walles/moor/issues/467
		s = s[1:]
	} else if strings.HasPrefix(s, `\!`) {
		// A literal leading "!", whether or not the rest is a valid regexp
		s = s[1:]
	}

	search.findMe = s
	if s == "" {
		// No search
		search.pattern = nil
		return search
	}

	var err error
	hasSpecialChars := regexp.QuoteMeta(s) != s
	search.pattern, err = regexp.Compile(s)
	isValidRegexp := err == nil
	regexpMatchingRequired := hasSpecialChars && isValidRegexp
	search.isSubstringSearch = !regexpMatchingRequired

	search.hasUppercase = false
	for _, char := range s {
		if unicode.IsUpper(char) {
			search.hasUppercase = true
			break
		}
	}

	if search.isSubstringSearch {
		// No need to compile a regexp pattern since GetMatchRanges and Matches
		// use fast paths for substring searches.
		search.pattern = nil
		return search
	}

	// At this point we know it's a valid regexp, and that it does include
	// regexp specific characters. We also know the pattern has been
	// successfully compiled.

	return search
}

func (search *Search) Clear() {
	search.asTyped = ""
	search.findMe = ""
	search.inverse = false
	search.pattern = nil
}

func (search Search) Active() bool {
	return search.findMe != ""
}

// IsInverse says whether hits are lines *not* matching the pattern
func (search Search) IsInverse() bool {
	return search.inverse
}

func (search Search) Inactive() bool {
	return search.findMe == ""
}

// Matches says whether this line is a search hit. For inverse searches, that
// means the line does not contain the pattern.
func (search Search) Matches(line string) bool {
	if search.Inactive() {
		return false
	}

	return search.contains(line) != search.inverse
}

func (search Search) contains(line string) bool {
	if search.isSubstringSearch && search.hasUppercase {
		// Case sensitive substring search
		return strings.Contains(line, search.findMe)
	}

	if search.isSubstringSearch && !search.hasUppercase {
		// Case insensitive substring search
		return strcase.Contains(line, search.findMe)
	}

	// Regexp search

	if !search.hasUppercase {
		// Regexp is already lowercase, do the same to the line to make the
		// search case insensitive
		line = strings.ToLower(line)
	}

	return search.pattern.MatchString(line)
}

// GetMatchRanges locates matches in a string. The returned indices are rune
// indices into String. For inverse searches, a line that is a hit is one match
// covering the whole line.
//
// maxRuneCount: matches covering only runes beyond this index may be left out.
// 0 means no limit. For BenchmarkRenderHugeLine() performance.
//
// Regexp and inverse searches still check all of String, so they always cost
// its full length.
func (search Search) GetMatchRanges(String string, maxRuneCount int) *MatchRanges {
	if search.Inactive() {
		return nil
	}

	if search.inverse {
		if search.contains(String) {
			return &MatchRanges{}
		}

		// The whole line is a hit
		if maxRuneCount > 0 {
			String = runePrefix(String, maxRuneCount)
		}
		runeCount := utf8.RuneCountInString(String)
		if runeCount == 0 {
			return &MatchRanges{}
		}
		return &MatchRanges{Matches: [][2]int{{0, runeCount}}}
	}

	regexpSearch := !search.isSubstringSearch
	if regexpSearch {
		if !search.hasUppercase {
			// Case insensitive search, lowercase the string. The pattern is
			// already lowercase whenever hasUppercase is false.
			String = strings.ToLower(String)
		}

		return &MatchRanges{
			Matches: toRunePositions(search.pattern.FindAllStringIndex(String, -1), String),
		}
	}

	// Faster code for non-regexp search follows

	if maxRuneCount > 0 {
		// A match covering rune maxRuneCount-1 can start no earlier than that
		// and is no longer than findMe, so this keeps every match we care about
		// whole. Truncating here also bounds the ToLower() copy below.
		String = runePrefix(String, maxRuneCount+utf8.RuneCountInString(search.findMe))
	}

	if !search.hasUppercase {
		// Case insensitive search, lowercase the string. The pattern is already
		// lowercase whenever hasUppercase is false.
		//
		// strings.ToLower() maps each rune to exactly one rune, so this leaves
		// the rune indices computed below unchanged.
		String = strings.ToLower(String)
	}

	offset := 0
	currentByteIndex := 0
	currentRuneIndex := 0

	var matches [][2]int

	for {
		idx := strings.Index(String[offset:], search.findMe)
		if idx == -1 {
			break
		}

		matchStart := offset + idx
		matchEnd := matchStart + len(search.findMe)

		// Advance to the start of the match
		currentRuneIndex += utf8.RuneCountInString(String[currentByteIndex:matchStart])
		fromRuneIndex := currentRuneIndex

		// Advance to the end of the match
		currentRuneIndex += utf8.RuneCountInString(String[matchStart:matchEnd])
		toRuneIndex := currentRuneIndex

		currentByteIndex = matchEnd

		matches = append(matches, [2]int{fromRuneIndex, toRuneIndex})
		offset = matchEnd
	}
	return &MatchRanges{
		Matches: matches,
	}
}

// The first maxRunes runes of s, or all of s if it is shorter than that.
func runePrefix(s string, maxRunes int) string {
	runeCount := 0
	for byteIndex := range s {
		if runeCount == maxRunes {
			return s[:byteIndex]
		}

		runeCount++
	}

	return s
}

// Convert byte indices to rune indices
func toRunePositions(byteIndices [][]int, matchedString string) [][2]int {
	var returnMe [][2]int
	if len(byteIndices) == 0 {
		// Nothing to see here, move along
		return returnMe
	}

	currentByteIndex := 0
	currentRuneIndex := 0

	for _, bytePair := range byteIndices {
		fromByteIndex := bytePair[0]
		toByteIndex := bytePair[1]

		// Advance to the start of the match
		currentRuneIndex += utf8.RuneCountInString(matchedString[currentByteIndex:fromByteIndex])
		fromRuneIndex := currentRuneIndex

		// Advance to the end of the match
		currentRuneIndex += utf8.RuneCountInString(matchedString[fromByteIndex:toByteIndex])
		toRuneIndex := currentRuneIndex

		currentByteIndex = toByteIndex

		returnMe = append(returnMe, [2]int{fromRuneIndex, toRuneIndex})
	}

	return returnMe
}
