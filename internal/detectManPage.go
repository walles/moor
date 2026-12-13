package internal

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
