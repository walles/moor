package internal

import (
	"fmt"
	"math"
	"runtime/debug"
	"sync"
	"time"

	"github.com/alecthomas/chroma/v3"
	log "github.com/sirupsen/logrus"
	"github.com/walles/twin"

	"github.com/walles/moor/v2/internal/linemetadata"
	"github.com/walles/moor/v2/internal/ptr"
	"github.com/walles/moor/v2/internal/reader"
	"github.com/walles/moor/v2/internal/search"
	"github.com/walles/moor/v2/internal/textstyles"
)

type PagerMode interface {
	onKey(key twin.KeyCode)
	onRune(char rune)
	drawFooter(filenameText string, statusText string, spinner string)
}

type StatusBarOption int

const (
	//revive:disable-next-line:var-naming
	STATUSBAR_STYLE_INVERSE StatusBarOption = iota
	//revive:disable-next-line:var-naming
	STATUSBAR_STYLE_PLAIN
	//revive:disable-next-line:var-naming
	STATUSBAR_STYLE_BOLD
)

type eventSpinnerUpdate struct {
	spinner string
}

// Or we switched readers. Or something else happened that requires us to
// recheck our reader.
type eventMoreLinesAvailable struct{}

// Either reading, highlighting or both are done. Check reader.Done() and
// reader.HighlightingDone() for details.
type eventMaybeDone struct{}

// Pager is the main on-screen pager
type Pager struct {
	// One per input. The number of views is fixed since startup.
	views       []readerView
	currentView int        // Index into the views slice
	readerLock  sync.Mutex // Protects currentView and the views' readers

	// The current reader has changed. Send without blocking, one waiting
	// notification is enough.
	readerSwitched chan struct{}

	// A view of the current reader, possibly filtered
	filteringReader FilteringReader

	screen twin.Screen
	quit   bool

	// Set once the user has pressed a key or used the mouse. Until then, and only
	// while --quit-if-one-screen might still make us quit, we are allowed to
	// paint nothing at all. Somebody who is interacting wants to see something.
	//
	// Written and read only by the main loop, like quit above, so no locking.
	sawUserInput bool

	// Set when the user scrolls down. On the next redraw, we start following
	// the end of the input if the user scrolled all the way there.
	//
	// Written and read only by the main loop, like quit above, so no locking.
	pendingFollowCheck bool

	scrollPosition scrollPosition

	// How far right we have scrolled horizontally. The unit is visual screen
	// cells (or columns), so a double-width character counts as 2.
	leftColumnZeroBased int

	// Maybe this should be renamed to "controller"? Because it controls the UI?
	// But since we replace it in a lot of places based on the UI mode, maybe
	// mode is better?
	mode PagerMode

	search search.Search

	// This should never be null while paging. Configured in NewPager().
	searchHistory *SearchHistory

	filter search.Search

	isShowingHelp bool
	preHelpState  *_PreHelpState

	// Whether files start out showing line numbers. What's on screen right
	// now is in showLineNumbers.
	//
	// Turned off if a single input looks like a man page, see
	// haveLoadedManPage().
	ShowLineNumbers bool

	// What's on screen right now. Starts out as ShowLineNumbers, scrolling
	// sideways changes it, and each file remembers its own, see
	// switchToFile().
	showLineNumbers bool

	StatusBarStyle StatusBarOption
	ShowStatusBar  bool

	UnprintableStyle textstyles.UnprintableStyleT

	WrapLongLines bool

	// Ref: https://github.com/walles/moor/issues/113
	QuitIfOneScreen bool

	// Search for this string on startup, ignored if empty
	InitialSearch string

	// Ref: https://github.com/walles/moor/issues/94
	ScrollLeftHint  textstyles.CellWithMetadata
	ScrollRightHint textstyles.CellWithMetadata

	SideScrollAmount int // Left / right arrow keys scroll amount

	TabSize int // Number of spaces per tab, default 8, should be positive

	// If non-nil, scroll to this line as soon as possible. Set this value to
	// IndexMax() to follow the end of the input (tail). nil means we're not
	// heading anywhere.
	//
	// This is about the current input, the other inputs keep theirs in
	// readerView.targetLine.
	//
	// NOTE: Always use setTargetLine() to keep the reader in sync with the
	// pager!
	TargetLine *linemetadata.Index

	// If true, pager will clear the screen on return. If false, pager will
	// clear the last line, and show the cursor.
	DeInit bool

	// If DeInit is false, leave this number of lines for the shell prompt after
	// exiting
	DeInitFalseMargin int

	WithTerminalFg bool // If true, don't set linePrefix

	// If false, don't highlight lines with search hits (but still highlight the
	// actual hits)
	WithSearchHitLineBackground bool

	// Scrolling right stops here, where the end of the longest displayed line
	// reaches the right edge of the screen. Never less than the current
	// leftColumnZeroBased.
	maxLeftColumnZeroBased int

	// Bookmarks that you can come back to. Shared between all readers, so
	// jumping to a mark can take you to another reader.
	//
	// Ref: https://github.com/walles/moor/issues/175
	bookmarks map[rune]bookmark

	// Maximum width instead of reported screen width
	Width int
}

// What we know about one of our inputs.
//
// For the current reader, the live state is in the Pager fields (TargetLine,
// scrollPosition, leftColumnZeroBased, showLineNumbers and filter). The fields
// below are saved when switching away from a reader and restored when switching
// back, see switchToFile().
type readerView struct {
	// Replaced when reloading, see ReloadCurrentReader()
	reader *reader.ReaderImpl

	// Where to go when switching back to this reader. IndexMax() means
	// following the end of the input.
	targetLine linemetadata.Index

	// Nil means not scrolled sideways, with line numbers as the user asked
	// for them
	horizontal *horizontalPosition

	filter search.Search
}

// Where we are sideways. Scrolling right first hides the line numbers, and
// only then starts moving the columns, so these two belong together.
type horizontalPosition struct {
	leftColumnZeroBased int
	showLineNumbers     bool
}

func (p *Pager) getHorizontalPosition() horizontalPosition {
	return horizontalPosition{
		leftColumnZeroBased: p.leftColumnZeroBased,
		showLineNumbers:     p.showLineNumbers,
	}
}

func (p *Pager) setHorizontalPosition(position horizontalPosition) {
	p.leftColumnZeroBased = position.leftColumnZeroBased
	p.showLineNumbers = position.showLineNumbers
}

// A line in one of our readers
type bookmark struct {
	view int // Index into Pager.views

	// Unfiltered, so that the mark still points to the same line after the
	// filter has changed
	line linemetadata.Number
}

type _PreHelpState struct {
	scrollPosition scrollPosition
	lineIndex      *linemetadata.Index // Of scrollPosition, which we can't compute while showing help
	horizontal     horizontalPosition
	targetLine     *linemetadata.Index
}

var _HelpReader = reader.NewFromTextForTesting("Help", `
Welcome to Moor, the nice pager!

Miscellaneous
-------------
* Press 'q' or 'ESC' to quit
* Press 'w' to toggle wrapping of long lines
* Press '=' to toggle showing the status bar at the bottom
* Press 'v' to edit the file in your favorite editor
* Press CTRL-t to change the tab size
* Press 'r' to reload the current file

Moving around
-------------
* Arrow keys
* Alt key plus left / right arrow steps one column at a time
* Left / right can be used to hide / show line numbers
* Home and End for start / end of the document
* 'g' for going to a specific line number
* 'm' sets a mark, you will be asked for a letter to label it with
* ' (single quote) jumps to the mark
* CTRL-p moves to the previous line
* CTRL-n moves to the next line
* PageUp / 'b' and PageDown / 'f'
* SPACE moves down a page
* < / 'gg' to go to the start of the document
* > / 'G' to go to the end of the document
* Half page 'u'p / 'd'own, or CTRL-u / CTRL-d
* CTRL-a moves to the leftmost position
* RETURN moves down one line

Switching files (if you opened multiple files)
----------------------------------------------
* Press ':' to enter file switching mode

Filtering
---------
Type '&' to start filtering, then type your filter expression.

While filtering, arrow keys, PageUp, PageDown, Home and End work as usual.

Press 'ESC' or RETURN to exit filtering mode.

Searching
---------
* Type / to start searching, then type what you want to find
* Type ? to search backwards, then type what you want to find
* Type RETURN to stop searching, or ESC to skip back to where the search started
* Press up / down arrows while searching to access search history
* Find next by typing 'n' (for "next")
* Find previous by typing SHIFT-N or 'p' (for "previous")
* Search is case sensitive if it contains any UPPER CASE CHARACTERS
* Search is interpreted as a regexp if it is a valid one
* Start with ! to find lines NOT matching, or with \! to search for a leading !

Reporting bugs
--------------
File issues at https://github.com/walles/moor/issues, or post
questions to johan.walles@gmail.com.

Installing Moor as your default pager
-------------------------------------
Put the following line in your ~/.bashrc, ~/.bash_profile or ~/.zshrc:
  export PAGER=moor

Source Code
-----------
Available at https://github.com/walles/moor/.
`)

// NewPager creates a new Pager with default settings
func NewPager(readers ...*reader.ReaderImpl) *Pager {
	if len(readers) == 0 {
		panic("NewPager() needs at least one reader")
	}

	var name string
	if readers[0] == nil || readers[0].DisplayName == nil || len(*readers[0].DisplayName) == 0 {
		name = "Pager"
	} else {
		name = "Pager " + *readers[0].DisplayName
	}

	views := make([]readerView, len(readers))
	for i, r := range readers {
		views[i] = readerView{reader: r}
	}

	pager := Pager{
		views:                       views,
		currentView:                 0,
		readerSwitched:              make(chan struct{}, 1),
		quit:                        false,
		ShowStatusBar:               true,
		DeInit:                      true,
		SideScrollAmount:            16,
		TabSize:                     8, // This is what less defaults to
		ScrollLeftHint:              textstyles.CellWithMetadata{Rune: '<', Style: twin.StyleDefault.WithAttr(twin.AttrReverse)},
		ScrollRightHint:             textstyles.CellWithMetadata{Rune: '>', Style: twin.StyleDefault.WithAttr(twin.AttrReverse)},
		scrollPosition:              newScrollPosition(name),
		WithSearchHitLineBackground: true,
		Width:                       0,
		bookmarks:                   make(map[rune]bookmark),
	}

	pager.mode = PagerModeViewing{pager: &pager}
	pager.filteringReader = FilteringReader{
		BackingReader: readers[0], // Always start with the first reader
		Filter:        &pager.filter,
	}

	pager.searchHistory = ptr.To(BootSearchHistory(""))

	return &pager
}

// ScreenSize returns the terminal width in columns and height in screen lines.
func (p *Pager) ScreenSize() (int, linemetadata.ScreenLines) {
	width, height := p.screen.Size()
	return width, linemetadata.ScreenLines(height)
}

// How many lines are visible on screen? Depends on screen height and whether or
// not the status bar is visible.
func (p *Pager) visibleHeight() linemetadata.ScreenLines {
	_, height := p.ScreenSize()

	// Only the viewing mode can be without status bar
	hasStatusBar := p.ShowStatusBar || !p.isViewing()

	if hasStatusBar {
		return height - 1
	}

	return height
}

// How many cells are needed for this line number? Includes padding.
//
// Returns 0 if line numbers are disabled.
func (p *Pager) getLineNumberPrefixLength(lineNumber linemetadata.Number) int {
	if !p.showLineNumbers {
		return 0
	}

	length := len(lineNumber.Format()) + 1 // +1 for the space after the line number

	if length < 4 {
		// 4 = space for 3 digits followed by one whitespace
		//
		// https://github.com/walles/moor/issues/38
		return 4
	}

	return length
}

// Single quoted parts of the help text will be highlighted relative to the
// status bar style.
func renderHelpText(help string) []twin.StyledRune {
	var result []twin.StyledRune

	shortcutHighlight := twin.AttrBold
	if theme.statusbar.HasAttr(shortcutHighlight) {
		shortcutHighlight = twin.AttrUnderline
	}
	if theme.statusbar.HasAttr(shortcutHighlight) {
		shortcutHighlight = twin.AttrReverse
	}

	style := theme.statusbar
	for _, token := range help {
		if token == '\'' {
			// Highlight things within single quotes
			if style == theme.statusbar {
				style = theme.statusbar.WithAttr(shortcutHighlight)
			} else {
				style = theme.statusbar
			}
			continue
		}

		result = append(result, twin.StyledRune{Rune: token, Style: style})
	}

	return result
}

// Draw the footer string at the bottom using the status bar style.
//
// Single quoted parts of the help text will be bolded.
//
// prefix example value: "[1/3] "
// filename example value: "file.txt"
// status example value: ": 123 lines  0%"
// help example value: "Press 'h' for help, 'q' to quit"
func (p *Pager) setFooter(prefix string, filename string, status string, help string) {
	width, height := p.screen.Size()

	pos := 0

	// Prefix (multiple open files)
	for _, token := range prefix {
		pos += p.screen.SetCell(pos, height-1, twin.StyledRune{Rune: token, Style: theme.statusbar})
	}

	// File name
	for _, token := range filename {
		pos += p.screen.SetCell(pos, height-1, twin.StyledRune{Rune: token, Style: theme.statusbarFile})
	}

	// percentage,
	for _, token := range status + "  " {
		pos += p.screen.SetCell(pos, height-1, twin.StyledRune{Rune: token, Style: theme.statusbar})
	}

	// Help text, highlight keyboard shortcuts
	for _, cell := range renderHelpText(help) {
		pos += p.screen.SetCell(pos, height-1, cell)
	}

	for pos < width {
		pos += p.screen.SetCell(pos, height-1, twin.StyledRune{Rune: ' ', Style: theme.statusbar})
	}
}

// Quit leaves the help screen or quits the pager
func (p *Pager) Quit() {
	if !p.isShowingHelp {
		p.quit = true
		return
	}

	// Reset help
	p.isShowingHelp = false
	p.scrollPosition = p.preHelpState.scrollPosition
	p.setHorizontalPosition(p.preHelpState.horizontal)
	p.setTargetLine(p.preHelpState.targetLine)
	p.preHelpState = nil
}

// Negative deltas move left instead
func (p *Pager) moveRight(delta int) {
	if p.showLineNumbers && delta > 0 {
		p.showLineNumbers = false
		return
	}

	if p.leftColumnZeroBased == 0 && delta < 0 {
		p.showLineNumbers = true
		return
	}

	result := p.leftColumnZeroBased + delta
	if result < 0 {
		p.leftColumnZeroBased = 0
	} else {
		p.leftColumnZeroBased = result
	}

	// Stop when the end of the longest line reaches the right edge
	if p.leftColumnZeroBased > p.maxLeftColumnZeroBased {
		p.leftColumnZeroBased = p.maxLeftColumnZeroBased
	}
}

// Reader returns the currently active reader, never nil.
func (p *Pager) Reader() reader.Reader {
	if p.isShowingHelp {
		return _HelpReader
	}
	return &p.filteringReader
}

// Whether the input in the current view looks like a man page. Looks at the
// input even while the help text is showing.
func (p *Pager) haveLoadedManPage() bool {
	if p.currentView >= len(p.views) {
		// Some tests set up a pager without any views
		return false
	}

	currentReader := p.views[p.currentView].reader
	if currentReader == nil {
		return false
	}

	return currentReader.IsManPage()
}

// Reload the current file from disk, and scroll back to where we were once the
// reloaded file has enough lines.
func (p *Pager) ReloadCurrentReader() {
	// Where in the file we are, so that we can get back there
	var position *linemetadata.Index
	if p.isShowingHelp {
		position = p.preHelpState.lineIndex
	} else if p.TargetLine == nil {
		position = p.lineIndex()
	}

	p.readerLock.Lock()
	current := p.views[p.currentView].reader
	p.readerLock.Unlock()

	clone, err := current.Clone()
	if err != nil {
		log.Warnf("Failed to clone reader for reloading: %v", err)
		return
	}
	if clone == nil {
		// Nil indicates it's a stream or couldn't be cloned
		return
	}

	p.readerLock.Lock()
	p.views[p.currentView].reader = clone
	p.readerLock.Unlock()
	p.filteringReader.SetBackingReader(clone)
	current.Close()

	select {
	case p.readerSwitched <- struct{}{}:
	default:
	}

	if p.isShowingHelp {
		if position != nil && p.preHelpState.targetLine == nil {
			// Prep for going to the right place once we leave the help screen
			p.preHelpState.targetLine = position
		}

		// Help covers the file, so there's nothing to wait for
		return
	}

	if position != nil {
		// Right away, this is what tells the clone how far to read
		p.setTargetLine(position)
	}

	// The main loop draws the screen when we return. Drawing before the clone
	// has any lines would flash an empty screen, so let it fill the screen
	// first.
	waitForLines(clone, p.linesNeededAt(p.TargetLine))
}

// How many lines the reloaded file needs before it can show the screen at
// heading
func (p *Pager) linesNeededAt(heading *linemetadata.Index) int {
	height := int(p.visibleHeight())

	if heading == nil {
		// Top of the file
		return height
	}

	if *heading == linemetadata.IndexMax() {
		// Following shows the last lines read so far, any screenful will do
		return height
	}

	return heading.Index() + height
}

// How long a reload waits for the reloaded file to fill the screen before
// showing it anyway. Pressing 'r' starts feeling sluggish somewhere above this.
//
// A 64MB file gets there in about 20ms, 40ms with the race detector. The time
// grows with the file size since we count all lines before reading any, so
// this covers files up to a few hundred megabytes. Larger ones show an empty
// screen for a moment.
const reloadWaitLimit = 100 * time.Millisecond

// Wait until the reader has at least this many lines or is done reading, but
// no longer than reloadWaitLimit.
func waitForLines(r reader.Reader, needed int) {
	deadline := time.Now().Add(reloadWaitLimit)
	for !r.ReadingDone() && r.GetLineCount() < needed {
		if time.Now().After(deadline) {
			log.Debugf("Gave up waiting for %d lines after %s, got %d", needed, reloadWaitLimit, r.GetLineCount())
			return
		}
		time.Sleep(3 * time.Millisecond)
	}
}

// Close the readers of all views. Readers replaced by reloading have been
// closed already.
func (p *Pager) CloseReaders() {
	p.readerLock.Lock()
	defer p.readerLock.Unlock()

	for _, view := range p.views {
		view.reader.Close()
	}
}

// Reload the current reader if its file was rewritten on disk
func (p *Pager) reloadCurrentReaderIfWanted() {
	p.readerLock.Lock()
	current := p.views[p.currentView].reader
	p.readerLock.Unlock()

	if current.WantsReload() {
		p.ReloadCurrentReader()
	}
}

func (p *Pager) handleScrolledUp() {
	p.setTargetLine(nil)
}

// Call after scrolling down. Cheap. If we ended up at the end of the input,
// following it starts on the next redraw.
func (p *Pager) handleScrolledDown() {
	p.setTargetLine(nil)

	// After setTargetLine(), which clears it
	p.pendingFollowCheck = true
}

// Start following the end of the input if the user scrolled down to it since
// the last call. Expensive when a check is pending, cheap otherwise.
func (p *Pager) followIfScrolledToEnd() {
	if !p.pendingFollowCheck {
		return
	}
	p.pendingFollowCheck = false

	if !p.isScrolledToEnd() {
		return
	}

	p.setTargetLine(ptr.To(linemetadata.IndexMax()))
}

func (p *Pager) scrollTowardsTargetLine() {
	// Without the isViewing() check, following will continue while
	// searching, and I prefer it to stop so people can see what they
	// are searching in.
	//
	// Info messages are just a footer on top of viewing, so they shouldn't
	// stop us.
	_, isShowingInfo := p.mode.(*PagerModeInfo)
	canScroll := p.isViewing() || isShowingInfo
	if !canScroll || p.TargetLine == nil {
		return
	}

	// The user wants to scroll down to a specific line number
	lineCount := p.Reader().GetLineCount()
	if lineCount == 0 {
		// No lines yet, keep waiting
		return
	}

	if linemetadata.IndexFromLength(lineCount).IsBefore(*p.TargetLine) {
		// Not there yet, keep scrolling
		p.scrollToEnd()
		return
	}

	// We see the target, scroll to it
	p.scrollPosition = NewScrollPositionFromIndex(*p.TargetLine, "goToTargetLine")

	if p.Reader().ReadingDone() {
		// No more lines are coming, this is as close as we'll get
		p.setTargetLine(nil)
		return
	}

	if lineCount >= p.TargetLine.Index()+int(p.visibleHeight()) {
		// Enough lines after the target to fill the screen, so rendering
		// shows it at the top
		p.setTargetLine(nil)
		return
	}

	// Until there are enough lines after the target to fill the screen,
	// rendering puts us further up. Keep the target until then, so that we
	// come back down as more lines arrive.
}

// Set where we're heading. nil means nowhere: stay wherever the user scrolls
// us, don't follow the input, and let the reader pause after its default
// number of lines. IndexMax() means follow the end of the input.
//
// Also tells the reader how many lines it needs to fetch to get there.
func (p *Pager) setTargetLine(targetLine *linemetadata.Index) {
	p.readerLock.Lock()
	r := p.views[p.currentView].reader
	p.readerLock.Unlock()

	log.Trace("Pager: Setting target line to ", targetLine, "...")
	p.TargetLine = targetLine

	// An explicit target wins over any not-yet-done follow check from an
	// earlier scroll down
	p.pendingFollowCheck = false

	if targetLine == nil {
		// No target, just do your thing
		r.SetPauseAfterLines(reader.DEFAULT_PAUSE_AFTER_LINES)
		return
	}

	if p.filter.Active() {
		// The target is an index into the filtered lines. We can't tell how
		// many unfiltered lines we need to get there, so read all of them.
		r.SetPauseAfterLines(math.MaxInt)
		return
	}

	// Set the target with some lookahead to avoid fetching too few lines.
	targetValue := targetLine.Index() + reader.DEFAULT_PAUSE_AFTER_LINES/2
	if targetValue < targetLine.Index() {
		// Overflow detected, clip to max int
		targetValue = math.MaxInt
	}
	if targetValue < reader.DEFAULT_PAUSE_AFTER_LINES {
		targetValue = reader.DEFAULT_PAUSE_AFTER_LINES
	}
	r.SetPauseAfterLines(targetValue)
}

// True for events that mean the user did something, as opposed to us or the
// reader making progress on our own.
func isUserInput(event twin.Event) bool {
	switch event.(type) {
	case twin.EventKeyCode, twin.EventRune, twin.EventMouse:
		return true
	}

	return false
}

// StartPaging brings up the pager on screen.
//
// chromaStyle decides how the pager UI is styled, must not be nil.
func (p *Pager) StartPaging(screen twin.Screen, chromaStyle *chroma.Style, chromaFormatter chroma.Formatter) {
	if chromaStyle == nil {
		panic("chromaStyle must not be nil")
	}

	log.Info("Pager starting")

	defer func() {
		p.readerLock.Lock()
		r := p.views[p.currentView].reader
		p.readerLock.Unlock()

		if r.Err != nil {
			log.Warnf("Reader reported an error: %s", r.Err.Error())
		}
	}()

	p.showLineNumbers = p.ShowLineNumbers

	textstyles.UnprintableStyle = p.UnprintableStyle
	if p.TabSize > 0 {
		// "0" = unset, stay at the default. If the tab size is negative, just
		// ignoring it seems like the right move.
		textstyles.TabSize = p.TabSize
	}
	consumeLessTermcapEnvs(screen.TerminalBackground(), chromaStyle, chromaFormatter)
	styleUI(screen.TerminalBackground(), chromaStyle, chromaFormatter, p.StatusBarStyle, p.WithTerminalFg, p.WithSearchHitLineBackground)

	p.screen = screen
	p.mode = PagerModeViewing{pager: p}

	p.setTargetLine(p.TargetLine)

	if p.InitialSearch != "" {
		// Trigger the initial search as if the user pressed "/", typed a query and pressed Enter

		p.search.For(p.InitialSearch)
		p.searchHistory.addEntry(p.InitialSearch)

		p.scrollToSearchHits()
	}

	go func() {
		defer func() {
			PanicHandler("StartPaging()/goroutine", recover(), debug.Stack())
		}()

		spinnerFrames := [...]string{"/.\\", "-o-", "\\O/", "| |"}
		spinnerIndex := 0
		spinnerTicker := time.NewTicker(200 * time.Millisecond)
		lastSpinnerFrame := "UNSET" // Track the last spinner frame to avoid unnecessary redraws

		// Support throttling of more-lines-available reads, see below
		p.readerLock.Lock()
		throttledMoreLines := p.views[p.currentView].reader.MoreLinesAdded
		p.readerLock.Unlock()

		var reenable <-chan time.Time

		for {
			p.readerLock.Lock()
			r := p.views[p.currentView].reader
			p.readerLock.Unlock()

			select {
			case <-p.readerSwitched:
				// A different reader is now active. The main loop has already
				// switched filteringReader over to it, see switchToFile().
				p.readerLock.Lock()
				r = p.views[p.currentView].reader
				p.readerLock.Unlock()

				// Look in the right place for more lines
				throttledMoreLines = r.MoreLinesAdded
				reenable = nil

				// Reset spinner for new reader so that we show it again if needed
				lastSpinnerFrame = "UNSET"

				// Tell the viewer to replace the view
				screen.Events() <- eventMoreLinesAvailable{}

			case <-throttledMoreLines:
				screen.Events() <- eventMoreLinesAvailable{}

				// Disable further receives for 200ms. This avoids flooding the
				// event loop if a lot of lines are added in a short time.
				throttledMoreLines = nil
				reenable = time.After(200 * time.Millisecond)

			case <-reenable:
				// Re-enable channel
				throttledMoreLines = r.MoreLinesAdded
				reenable = nil

			case <-spinnerTicker.C:
				currentSpinnerFrame := spinnerFrames[spinnerIndex]
				if r.ReadingDone() {
					// We're done, clear the spinner
					currentSpinnerFrame = ""
				}

				spinnerIndex++
				if spinnerIndex >= len(spinnerFrames) {
					spinnerIndex = 0
				}

				if currentSpinnerFrame == lastSpinnerFrame {
					// Prevent unnecessary redraws
					continue
				}

				screen.Events() <- eventSpinnerUpdate{currentSpinnerFrame}
				lastSpinnerFrame = currentSpinnerFrame

			case <-r.MaybeDone:
				screen.Events() <- eventMaybeDone{}
			}
		}
	}()

	log.Info("Entering pager main loop...")

	paintedWhileReading := false
	paintedAfter := time.Duration(0)

	// Main loop
	spinner := ""
	for !p.quit {
		if len(screen.Events()) == 0 {
			// Nothing more to process for now, so decide whether to quit, and redraw
			// if we're staying. Deciding first is what keeps a quit-if-one-screen
			// exit off the alternate screen: the redraw is what takes us there, and
			// on the way out we never get that far.

			p.readerLock.Lock()
			r := p.views[p.currentView].reader
			p.readerLock.Unlock()

			// Read this before looking at the contents, never after: highlighting
			// replaces the lines and then sets the flag, so a flag we saw first
			// means the lines we go on to count are the highlighted ones.
			highlightingDone := r.HighlightingDone.Load()

			canQuit := p.canQuitIfOneScreen(r)

			if canQuit && highlightingDone {
				// Leave the contents on the user's own screen, looking like cat
				// printed them.
				//
				// Ref:
				// https://github.com/walles/moor/issues/113#issuecomment-1368294132
				p.showLineNumbers = false // cat does no line numbers, so we shouldn't either
				p.DeInit = false          // Makes ReprintAfterExit() be called on the way out
				p.quit = true

				if paintedWhileReading {
					log.Warnf("--quit-if-one-screen blinked: input was still arriving after %s so we painted rather than wait, all of it had arrived after %s",
						paintedAfter, time.Since(r.StartedAt))
				} else {
					log.Info("Exiting because of --quit-if-one-screen: everything fits on one screen")
				}

				// Exit the main loop
				break
			}

			// Two things can still flip canQuit from "yes" to "no":
			// highlighting and reading (we don't know the final count until
			// it's done). We hold the paint below for highlighting, since it's
			// fast and bounded, but not for reading: a slow or endless producer
			// would otherwise leave the screen blank forever. So when reading
			// is the only thing still pending, we paint immediately and risk
			// the blink from issue #464, instead of holding out the way #425's
			// fix does for highlighting.
			//
			// Somebody who is interacting gets painted for regardless, which
			// also means a reader that never finishes highlighting costs them a
			// keypress rather than the whole session.
			holdPaint := canQuit && !p.sawUserInput
			if !holdPaint {
				quitIfOneScreenApplies := p.QuitIfOneScreen && !p.isShowingHelp && len(p.views) == 1
				stillReading := !r.ReadingDone()
				if quitIfOneScreenApplies && stillReading && !paintedWhileReading {
					// Remembered so that if this does turn into the #464
					// blink, the warning above can say how early we painted.
					paintedWhileReading = true
					paintedAfter = time.Since(r.StartedAt)
				}

				p.redraw(spinner)
			}
		}

		event := <-screen.Events()

		if isUserInput(event) {
			p.sawUserInput = true
		}

		wasViewingFile := p.isViewing() && !p.isShowingHelp

		switch event := event.(type) {
		case twin.EventKeyCode:
			log.Tracef("Handling key event %d...", event.KeyCode)
			p.mode.onKey(event.KeyCode)

		case twin.EventRune:
			log.Tracef("Handling rune event '%c'/0x%04x...", event.Rune, event.Rune)
			p.mode.onRune(event.Rune)

		case twin.EventMouse:
			log.Tracef("Handling mouse event %d...", event.Buttons)
			switch event.Buttons {
			case twin.MouseWheelUp:
				// Clipping is done in _Redraw()
				p.scrollPosition = p.scrollPosition.PreviousLine(1)
				if p.isViewing() {
					// Other modes may need their target line, searching for
					// example reads the whole file through it
					p.handleScrolledUp()
				}

			case twin.MouseWheelDown:
				// Clipping is done in _Redraw()
				p.scrollPosition = p.scrollPosition.NextLine(1)
				if p.isViewing() {
					// See MouseWheelUp
					p.handleScrolledDown()
				}

			case twin.MouseWheelLeft:
				// Wheels and trackpads easily overshoot, so at the left edge
				// only bring back line numbers if the user wants them. The
				// left arrow key brings them in regardless.
				if p.leftColumnZeroBased > 0 {
					// Trackpads send lots of events, one column each is enough
					p.moveRight(-1)
				} else {
					p.showLineNumbers = p.ShowLineNumbers
				}

			case twin.MouseWheelRight:
				// See MouseWheelLeft
				p.moveRight(1)

			default:
				log.Warnf("Unhandled mouse buttons: %d", event.Buttons)
			}

		case twin.EventResize:
			// We'll be implicitly redrawn just by taking another lap in the loop

		case twin.EventExit:
			log.Info("Got a Twin exit event, exiting")
			return

		case eventMoreLinesAvailable:
			p.reloadCurrentReaderIfWanted()
			p.scrollTowardsTargetLine()

		case eventMaybeDone:
			p.handleMaybeDone()

		case eventSpinnerUpdate:
			spinner = event.spinner

		default:
			log.Warnf("Unhandled event type: %v", event)
		}

		isViewingFile := p.isViewing() && !p.isShowingHelp
		if !wasViewingFile && isViewingFile {
			// Reloading while in some other mode, or while showing help, may
			// have given us somewhere to go
			p.scrollTowardsTargetLine()
		}
	}

	log.Info("Pager main loop done")
}

// Called when the current reader may be done reading or highlighting
func (p *Pager) handleMaybeDone() {
	// The last more-lines event may have been handled before reading was
	// done, so this is our last chance to let go of any target line we have
	// reached
	p.scrollTowardsTargetLine()

	// Man pages come pre-formatted for the screen width, and line numbers will
	// mess that up. So we disable line numbers if we detect a man page by its
	// contents.
	//
	// See also noLineNumbersDefault() where we use environment variables to
	// try to detect man paging.
	if p.haveLoadedManPage() && len(p.views) == 1 {
		p.ShowLineNumbers = false
		p.showLineNumbers = false
		log.Info("man page detected by contents, disabling line numbers")
	}
}

// The height parameter is the terminal height minus the height of the user's
// shell prompt.
//
// This way nothing gets scrolled off screen after we exit.
func (p *Pager) fitsOnOneScreenWrapped() bool {
	if len(p.views) != 1 {
		// At most one screen will fit on one screen...
		return false
	}

	// Create a fake screen of height + 1 lines
	width, height := p.screen.Size()

	// If the screen height is one, and the prompt height is zero, then the last
	// line number will be zero. But since we want one extra line to check for
	// overflow, we now want the last line number to be one.
	//
	// So if the initial height is 1, we want the last line number to be 1.
	// Which is what we get from here.
	lastScreenRow := height - p.DeInitFalseMargin

	// If the last screen row is supposed to be one, we need to set the height
	// to two. So we add one here.
	testScreenHeight := lastScreenRow + 1
	testScreen := twin.NewFakeScreen(width, testScreenHeight)

	// Create a fake pager for that screen, with no status bar, and matching
	// line number settings + tab size and wrap settings
	p.readerLock.Lock()
	fakePager := NewPager(p.views[0].reader)
	p.readerLock.Unlock()
	fakePager.screen = testScreen

	// If we drop out because of quit-if-one-screen, we will not print any line numbers
	fakePager.showLineNumbers = false

	fakePager.WrapLongLines = p.WrapLongLines
	fakePager.ShowStatusBar = false // We are only interested in content lines
	fakePager.TabSize = p.TabSize

	// Render on our test screen
	rendered := fakePager.renderLines()

	return len(rendered.lines) < testScreenHeight
}

// True if --quit-if-one-screen is about to make us quit, or would be if
// highlighting were done.
//
// Highlighting is deliberately not part of this: it is the one thing that can
// still flip the answer, by reformatting the contents into more lines than fit,
// and the caller needs to tell "no" apart from "not yet".
//
// Ref:
// https://github.com/gwsw/less/blob/ff8869aa0485f7188d942723c9fb50afb1892e62/command.c#L828-L831
func (p *Pager) canQuitIfOneScreen(r *reader.ReaderImpl) bool {
	// Only with exactly one reader, because that's what less does
	if len(p.views) != 1 {
		return false
	}

	if !p.QuitIfOneScreen || p.isShowingHelp {
		return false
	}

	if !r.ReadingDone() {
		return false
	}

	// Counting the lines is the expensive part, so it goes last
	return p.fitsOnOneScreen()
}

func (p *Pager) fitsOnOneScreen() bool {
	if len(p.views) != 1 {
		// At most one screen will fit on one screen...
		return false
	}

	if p.WrapLongLines {
		return p.fitsOnOneScreenWrapped()
	}

	width, height := p.screen.Size()
	height -= p.DeInitFalseMargin

	p.readerLock.Lock()
	reader := p.views[0].reader
	p.readerLock.Unlock()

	if reader.GetLineCount() > height {
		return false
	}

	lines := reader.GetLines(linemetadata.Index{}, reader.GetLineCount())
	for _, line := range lines.Lines {
		rendered := line.HighlightedTokens(textstyles.Styling{}, nil, search.Search{}, width+1).StyledRunes
		if len(rendered) > width {
			// This line is too long to fit on one screen line, no fit
			return false
		}
	}
	return true
}

// After the pager has exited and the normal screen has been restored, you can
// call this method to print the pager contents to screen again, faking
// "leaving" pager contents on screen after exit.
func (p *Pager) ReprintAfterExit() {
	// We print content lines only, so don't let the rendering reserve a row for
	// a status bar we never print. With a zero DeInitFalseMargin that row is the
	// difference between printing the last line and dropping it.
	showStatusBar := p.ShowStatusBar
	p.ShowStatusBar = false
	defer func() { p.ShowStatusBar = showStatusBar }()

	// Render into the cells that ShowNLines() below prints from
	screenLinesCount := p.renderIntoCells("")

	_, screenHeight := p.screen.Size()
	screenHeightWithoutFooter := screenHeight - p.DeInitFalseMargin
	if screenLinesCount > screenHeightWithoutFooter {
		screenLinesCount = screenHeightWithoutFooter
	}

	if screenLinesCount > 0 {
		p.screen.PrintLines(screenLinesCount)
		fmt.Println()
	}
}
