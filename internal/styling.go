package internal

import (
	"fmt"
	"os"
	"strings"

	"github.com/alecthomas/chroma/v3"
	log "github.com/sirupsen/logrus"
	"github.com/walles/twin"

	"github.com/walles/moor/v2/internal/ptr"
	"github.com/walles/moor/v2/internal/textstyles"
)

// How the moor UI is styled. Set up by styleUI().
type uiStyles struct {
	plainText   twin.Style
	lineNumbers twin.Style

	// Status bar and EOF marker style
	statusbar     twin.Style
	statusbarFile twin.Style

	searchHit twin.Style

	// From LESS_TERMCAP_so, overrides statusbar from the Chroma style if set.
	// This can be nil.
	standout *twin.Style

	// Background color for lines containing search hits. This can be nil.
	searchHitLineBackground *twin.Color
}

// The styles moor uses before styleUI() has had its say.
func defaultUiStyles() uiStyles {
	return uiStyles{
		plainText:     twin.StyleDefault,
		lineNumbers:   twin.StyleDefault.WithAttr(twin.AttrDim),
		statusbar:     twin.StyleDefault.WithAttr(twin.AttrReverse),
		statusbarFile: twin.StyleDefault.WithAttr(twin.AttrReverse).WithAttr(twin.AttrUnderline),
		searchHit:     twin.StyleDefault.WithAttr(twin.AttrReverse),
	}
}

var theme = defaultUiStyles()

// lessTermcapStyle returns the style from the envVarName environment variable,
// or nil if that is unset or invalid.
func lessTermcapStyle(envVarName string) *twin.Style {
	envValue := os.Getenv(envVarName)
	if envValue == "" {
		return nil
	}

	style, err := TermcapToStyle(envValue)
	if err != nil {
		log.Info(
			"Ignoring invalid ", envVarName,
			": ", strings.ReplaceAll(envValue, "\x1b", "ESC"),
			": ", err,
		)
		return nil
	}

	return &style
}

// setStyle sets updateMe from envStyle if that is set, otherwise from
// fallback. If neither is set, updateMe is left as is.
//
// name is a human readable name of the style, and envVarName the environment
// variable envStyle came from. Both are used for logging.
func setStyle(name string, updateMe *twin.Style, envVarName string, envStyle *twin.Style, fallback *twin.Style) {
	if envStyle != nil {
		*updateMe = *envStyle
		log.Trace(name, " style set from ", envVarName, ": ", *updateMe)
		return
	}

	if fallback == nil {
		log.Trace(name, " style left at default: ", *updateMe)
		return
	}

	*updateMe = *fallback
	log.Trace(name, " style set from Chroma: ", *updateMe)
}

// With exact set, only return a style if the Chroma formatter has an explicit
// configuration for that style. Otherwise, we might return fallback styles, not
// exactly matching what you requested.
func twinStyleFromChroma(
	terminalBackground *twin.Color,
	chromaStyle *chroma.Style,
	chromaFormatter chroma.Formatter,
	chromaToken chroma.TokenType,
	exact bool,
) *twin.Style {
	stringBuilder := strings.Builder{}
	err := chromaFormatter.Format(&stringBuilder, chromaStyle, chroma.Literator(chroma.Token{
		Type:  chromaToken,
		Value: "X",
	}))
	if err != nil {
		panic(err)
	}

	formatted := stringBuilder.String()
	cells := textstyles.StyledRunesFromString(textstyles.Styling{}, formatted, nil, 0).StyledRunes
	if len(cells) != 1 {
		log.Warnf("Chroma formatter didn't return exactly one cell: %#v", cells)
		return nil
	}

	inexactStyle := cells[0].Style
	if inexactStyle.Background() == twin.ColorDefault && terminalBackground != nil {
		// Real colors can be mixed & matched, which we do in
		// Line.HighlightedTokens(). So we prefer real colors when we have them.
		inexactStyle = inexactStyle.WithBackground(*terminalBackground)
	}
	if !exact {
		return &inexactStyle
	}

	unstyled := twinStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chroma.None, false)
	if unstyled == nil {
		panic("Chroma formatter didn't return a style for chroma.None")
	}
	if inexactStyle != *unstyled {
		// We got something other than the style of None, return it!
		return &inexactStyle
	}

	return nil
}

// The theme's style for token. If the theme has none, plain text with attr
// added, so that man page bold and underline still show.
func manPageStyleFromChroma(
	terminalBackground *twin.Color,
	chromaStyle *chroma.Style,
	chromaFormatter chroma.Formatter,
	chromaToken chroma.TokenType,
	attr twin.AttrMask,
) *twin.Style {
	style := twinStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chromaToken, true)
	if style != nil {
		return style
	}

	plainText := twinStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chroma.None, false)
	if plainText == nil {
		return nil
	}

	return ptr.To(plainText.WithAttr(attr))
}

// The theme's style for a man page element, like links or options. Nil if the
// theme has none. Then the element gets no style of its own, and looks like
// any other man page text.
func manPageElementStyle(
	name string,
	terminalBackground *twin.Color,
	chromaStyle *chroma.Style,
	chromaFormatter chroma.Formatter,
	chromaToken chroma.TokenType,
) *twin.Style {
	style := twinStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chromaToken, true)
	if style == nil {
		log.Trace("Man page ", name, " style left unset, Chroma style has none")
	} else {
		log.Trace("Man page ", name, " style set from Chroma: ", *style)
	}
	return style
}

// consumeLessTermcapEnvs parses LESS_TERMCAP_xx environment variables and
// adapts the moor output accordingly.
func consumeLessTermcapEnvs(terminalBackground *twin.Color, chromaStyle *chroma.Style, chromaFormatter chroma.Formatter) {
	// Requested here: https://github.com/walles/moor/issues/14

	md := lessTermcapStyle("LESS_TERMCAP_md")
	us := lessTermcapStyle("LESS_TERMCAP_us")

	setStyle(
		"Man page bold",
		&textstyles.ManPageBold,
		"LESS_TERMCAP_md",
		md,
		manPageStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chroma.GenericStrong, twin.AttrBold),
	)
	setStyle(
		"Man page heading",
		&textstyles.ManPageHeading,
		"LESS_TERMCAP_md",
		md,
		manPageStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chroma.GenericHeading, twin.AttrBold),
	)
	setStyle(
		"Man page underline",
		&textstyles.ManPageUnderline,
		"LESS_TERMCAP_us",
		us,
		manPageStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chroma.GenericUnderline, twin.AttrUnderline),
	)

	// People who set LESS_TERMCAP_md or LESS_TERMCAP_us expect moor to color
	// man pages like less does, so that turns off moor's own styling of man
	// page elements
	textstyles.ManPageLink = nil
	textstyles.ManPageOption = nil
	if md != nil || us != nil {
		log.Trace("Man page element styles left unset because of LESS_TERMCAP_md / LESS_TERMCAP_us")
	} else {
		// Chroma's Markdown lexer uses NameTag for link text
		textstyles.ManPageLink = manPageElementStyle("link", terminalBackground, chromaStyle, chromaFormatter, chroma.NameTag)
		textstyles.ManPageOption = manPageElementStyle("option", terminalBackground, chromaStyle, chromaFormatter, chroma.NameAttribute)
	}

	// theme.standout defaults to nil, so it is set only if its environment
	// variable is.
	//
	// Ref: https://github.com/walles/moor/issues/171
	standout := lessTermcapStyle("LESS_TERMCAP_so")
	if standout != nil {
		log.Trace("Standout style set from LESS_TERMCAP_so: ", *standout)
		theme.standout = standout
	}
}

func getOppositeColor(base twin.Color) twin.Color {
	if base == twin.ColorDefault {
		panic("can't get opposite of default color")
	}

	white := twin.NewColor24Bit(255, 255, 255)
	black := twin.NewColor24Bit(0, 0, 0)
	if base.Distance(white) > base.Distance(black) {
		// Foreground is far away from white, so pretend the background is white
		return white
	} else {
		// Foreground is far away from black, so pretend the background is black
		return black
	}
}

func styleUI(
	terminalBackground *twin.Color,
	chromaStyle *chroma.Style,
	chromaFormatter chroma.Formatter,
	statusbarOption StatusBarOption,
	withTerminalFg bool,
	configureSearchHitLineBackground bool,
) {
	// Set defaults
	theme.plainText = twin.StyleDefault
	theme.lineNumbers = twin.StyleDefault.WithAttr(twin.AttrDim)

	chromaLineNumbers := twinStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chroma.LineNumbers, true)
	if withTerminalFg {
		log.Trace("Line numbers style left at default because of --terminal-fg: ", theme.lineNumbers)
	} else if chromaLineNumbers == nil {
		log.Trace("Line numbers style left at default, Chroma style has none: ", theme.lineNumbers)
	} else {
		// NOTE: We used to dim line numbers here, but Johan found them too hard
		// to read. If line numbers should look some other way for some Chroma
		// style, go fix that in Chroma!
		log.Trace("Line numbers style set from Chroma: ", *chromaLineNumbers)
		theme.lineNumbers = *chromaLineNumbers
	}

	plainText := twinStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chroma.None, false)
	if withTerminalFg {
		log.Trace("Plain text style left at default because of --terminal-fg: ", theme.plainText)
	} else if plainText == nil {
		log.Trace("Plain text style left at default, got none from Chroma: ", theme.plainText)
	} else {
		log.Trace("Plain text style set from Chroma: ", *plainText)
		theme.plainText = *plainText
	}

	if theme.standout != nil {
		log.Trace("Status bar style set from standout style: ", *theme.standout)
		theme.statusbar = *theme.standout
	} else if statusbarOption == STATUSBAR_STYLE_INVERSE {
		theme.statusbar = theme.plainText.WithAttr(twin.AttrReverse)
		log.Trace("Status bar style set to reversed plain text: ", theme.statusbar)
	} else if statusbarOption == STATUSBAR_STYLE_PLAIN {
		plain := twinStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chroma.None, false)
		if plain != nil {
			theme.statusbar = *plain
			log.Trace("Status bar style set from Chroma plain text: ", theme.statusbar)
		} else {
			theme.statusbar = twin.StyleDefault
			log.Trace("Status bar style set to default plain: ", theme.statusbar)
		}
	} else if statusbarOption == STATUSBAR_STYLE_BOLD {
		bold := twinStyleFromChroma(terminalBackground, chromaStyle, chromaFormatter, chroma.GenericStrong, true)
		if bold != nil {
			theme.statusbar = *bold
			log.Trace("Status bar style set from Chroma bold: ", theme.statusbar)
		} else {
			theme.statusbar = twin.StyleDefault.WithAttr(twin.AttrBold)
			log.Trace("Status bar style set to default bold: ", theme.statusbar)
		}
	} else {
		panic(fmt.Sprint("Unrecognized status bar style: ", statusbarOption))
	}

	theme.statusbarFile = theme.statusbar.WithAttr(twin.AttrUnderline)

	configureHighlighting(terminalBackground, configureSearchHitLineBackground)
}

// Expects to be called from the end of styleUI(), since at that
// point we should have all data we need to set up highlighting.
func configureHighlighting(terminalBackground *twin.Color, configureSearchHitLineBackground bool) {
	if theme.standout != nil {
		theme.searchHit = *theme.standout
		log.Trace("Search hit style set from standout style: ", theme.searchHit)
	} else {
		log.Trace("Search hit style set to default: ", theme.searchHit)
	}

	//
	// Everything below this point relates to figuring out which background
	// color we should use for lines with search hits.
	//

	if !configureSearchHitLineBackground {
		log.Trace("Not configuring search hit line background color")
		return
	}

	var plainBg twin.Color
	if terminalBackground != nil {
		plainBg = *terminalBackground
	} else if theme.plainText.HasAttr(twin.AttrReverse) {
		plainBg = theme.plainText.Foreground()
	} else {
		plainBg = theme.plainText.Background()
	}

	hitBg := theme.searchHit.Background()
	hitFg := theme.searchHit.Foreground()
	if theme.searchHit.HasAttr(twin.AttrReverse) {
		hitBg = theme.searchHit.Foreground()
		hitFg = theme.searchHit.Background()
	}
	if hitBg == twin.ColorDefault && hitFg != twin.ColorDefault {
		// Not knowing the hit background color will be a problem further down
		// when we want to create a line background color for lines with search
		// hits.
		//
		// But since we know the foreground color, we can cheat and pretend the
		// background is as far away from the foreground as possible.
		hitBg = getOppositeColor(hitFg)
	}
	if hitBg == twin.ColorDefault && terminalBackground != nil {
		// Assume the hit background is the opposite of the terminal background
		hitBg = getOppositeColor(*terminalBackground)
	}

	if plainBg != twin.ColorDefault && hitBg != twin.ColorDefault {
		// We have two real colors. Mix them! "0.15" comes from:
		// https://github.com/walles/moor/issues/462#issuecomment-5652900991
		theme.searchHitLineBackground = ptr.To(plainBg.Mix(hitBg, 0.15))

		log.Trace("Search hit line background set to mixed color: ", *theme.searchHitLineBackground)
	} else {
		log.Debug("Cannot set search hit line background based on plainBg=", plainBg, " hitBg=", hitBg)
	}
}

func TermcapToStyle(termcap string) (twin.Style, error) {
	// This makes it easier for people to set the environment variable
	//
	// Ref:https://github.com/walles/moor/issues/393
	termcap = strings.ReplaceAll(termcap, "ESC", "\x1b")

	// Add a character to be sure we have one to take the format from
	cells := textstyles.StyledRunesFromString(textstyles.Styling{}, termcap+"x", nil, 0).StyledRunes
	if len(cells) != 1 {
		return twin.StyleDefault, fmt.Errorf("Expected styling only and no text")
	}
	return cells[len(cells)-1].Style, nil
}
