package reader

import (
	"github.com/walles/moor/v2/internal/linemetadata"
)

// How many lines from the top we look for man page formatting. A man page opens
// with a title line and a blank line, and its first formatted line can be a few
// paragraphs down; across 14801 man pages from /usr/share/man and Homebrew the
// deepest was line 13, and looking further found no additional man pages.
const manPageDetectionLines = 14

// IsManPage reports whether this input looks like a man page, going by its
// first manPageDetectionLines lines.
//
// Until that many lines have been read, a false answer may change later. Once
// they have, or once reading is done, the answer is final.
func (reader *ReaderImpl) IsManPage() bool {
	if cached := reader.isManPage.Load(); cached != nil {
		return *cached
	}

	// Check this before getting the lines, so that no lines can arrive between
	// getting them and deciding the answer is final.
	readingDone := reader.ReadingDone()

	lines := reader.GetLines(linemetadata.Index{}, manPageDetectionLines).Lines
	isManPage := false
	for _, line := range lines {
		if line.Line.HasManPageFormatting() || line.Line.IsManPageTitleLine() {
			isManPage = true
			break
		}
	}

	if isManPage || readingDone || len(lines) >= manPageDetectionLines {
		reader.isManPage.Store(&isManPage)
	}

	return isManPage
}
