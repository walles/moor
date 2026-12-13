package internal

import (
	"os"
	"testing"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/walles/moor/v2/internal/textstyles"
	"github.com/walles/twin"
	"gotest.tools/v3/assert"
)

func TestTwinStyleFromChroma(t *testing.T) {
	// Test that getting exact GenericHeading from base16-snazzy works
	style := twinStyleFromChroma(
		nil,
		styles.Registry["base16-snazzy"],
		formatters.TTY16m,
		chroma.GenericHeading,
		true,
	)

	assert.Equal(t,
		*style,
		twin.StyleDefault.
			WithAttr(twin.AttrBold).
			WithForeground(twin.NewColor24Bit(0xe2, 0xe4, 0xe5)))
}

func TestSetStyle(t *testing.T) {
	assert.NilError(t, os.Setenv("MOOR_TEST_STYLE", "\x1b[1;31m"))
	style := twin.StyleDefault
	setStyle("Test", &style, "MOOR_TEST_STYLE", lessTermcapStyle("MOOR_TEST_STYLE"), nil)

	assert.Equal(t, style, twin.StyleDefault.WithAttr(twin.AttrBold).WithForeground(twin.NewColor16(1)))
}

// Regression test for https://github.com/walles/moor/issues/339
//
// We used to crash doing this.
func TestConfigureHighlighting_No24BitColors(t *testing.T) {
	isolateStyles(t)

	theme.searchHit = twin.StyleDefault.WithForeground(twin.NewColor16(3))
	configureHighlighting(nil, true)
}

func TestLessTermcapMdControlsBothBoldAndHeadings(t *testing.T) {
	isolateStyles(t)

	// Bold red
	assert.NilError(t, os.Setenv("LESS_TERMCAP_md", "\x1b[1;31m"))
	t.Cleanup(func() { _ = os.Unsetenv("LESS_TERMCAP_md") })

	// Also bold red
	expectedStyle := twin.StyleDefault.WithAttr(twin.AttrBold).WithForeground(twin.NewColor16(1))

	// Run the setup sequence
	consumeLessTermcapEnvs(nil, colorlessChromaStyle, formatters.TTY16m)
	styleUI(nil, colorlessChromaStyle, formatters.TTY16m, STATUSBAR_STYLE_INVERSE, false, false)

	assert.Equal(t, textstyles.ManPageBold, expectedStyle)
	assert.Equal(t, textstyles.ManPageHeading, expectedStyle)
}

// Many themes, like dracula, have no styles for man page bold, underline or
// headings. Those should still be bold and underlined, in the plain text color.
func TestManPageStylesFromThemeWithoutThem(t *testing.T) {
	isolateStyles(t)

	redText := chroma.MustNewStyle("red-text", chroma.StyleEntries{
		chroma.Text: "#ff0000",
	})
	red := twin.StyleDefault.WithForeground(twin.NewColor24Bit(0xff, 0, 0))

	consumeLessTermcapEnvs(nil, redText, formatters.TTY16m)

	assert.Equal(t, textstyles.ManPageBold, red.WithAttr(twin.AttrBold))
	assert.Equal(t, textstyles.ManPageUnderline, red.WithAttr(twin.AttrUnderline))
	assert.Equal(t, textstyles.ManPageHeading, red.WithAttr(twin.AttrBold))
}

// Man page cross-references get the theme's NameTag style
func TestManPageLinkStyle(t *testing.T) {
	greenTags := chroma.MustNewStyle("green-tags", chroma.StyleEntries{
		chroma.NameTag: "#00ff00",
	})
	green := twin.StyleDefault.WithForeground(twin.NewColor24Bit(0, 0xff, 0))

	t.Run("From the theme", func(t *testing.T) {
		isolateStyles(t)
		consumeLessTermcapEnvs(nil, greenTags, formatters.TTY16m)
		assert.Assert(t, textstyles.ManPageLink != nil)
		assert.Equal(t, *textstyles.ManPageLink, green)
	})

	// Then the man page styles cross-references the way it wants
	t.Run("Theme without NameTag", func(t *testing.T) {
		isolateStyles(t)
		consumeLessTermcapEnvs(nil, colorlessChromaStyle, formatters.TTY16m)
		assert.Assert(t, textstyles.ManPageLink == nil)
	})

	// People who set these expect moor to color man pages like less does
	for _, env := range []string{"LESS_TERMCAP_md", "LESS_TERMCAP_us"} {
		t.Run(env, func(t *testing.T) {
			isolateStyles(t)
			t.Setenv(env, "\x1b[1;31m")
			consumeLessTermcapEnvs(nil, greenTags, formatters.TTY16m)
			assert.Assert(t, textstyles.ManPageLink == nil)
		})

		t.Run("Invalid "+env, func(t *testing.T) {
			isolateStyles(t)
			t.Setenv(env, "garbage")
			consumeLessTermcapEnvs(nil, greenTags, formatters.TTY16m)
			assert.Assert(t, textstyles.ManPageLink != nil)
			assert.Equal(t, *textstyles.ManPageLink, green)
		})
	}
}

// Invalid LESS_TERMCAP_xx values are ignored, as if they weren't set
func TestInvalidLessTermcapFallsBackToTheme(t *testing.T) {
	isolateStyles(t)

	redText := chroma.MustNewStyle("red-text", chroma.StyleEntries{
		chroma.Text: "#ff0000",
	})
	red := twin.StyleDefault.WithForeground(twin.NewColor24Bit(0xff, 0, 0))

	t.Setenv("LESS_TERMCAP_md", "garbage")
	t.Setenv("LESS_TERMCAP_us", "garbage")
	t.Setenv("LESS_TERMCAP_so", "garbage")

	consumeLessTermcapEnvs(nil, redText, formatters.TTY16m)

	assert.Equal(t, textstyles.ManPageBold, red.WithAttr(twin.AttrBold))
	assert.Equal(t, textstyles.ManPageUnderline, red.WithAttr(twin.AttrUnderline))
	assert.Equal(t, textstyles.ManPageHeading, red.WithAttr(twin.AttrBold))
	assert.Assert(t, theme.standout == nil)
}
