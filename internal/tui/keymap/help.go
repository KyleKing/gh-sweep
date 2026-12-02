package keymap

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/kyleking/aragonite/keyusage"

	"github.com/KyleKing/gh-sweep/internal/tui/theme"
)

const helpKeyWidth = 16

// RenderHelp appends the help screen for bindings to b and returns the result.
func RenderHelp(b *strings.Builder, bindings []keyusage.Binding) string {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(theme.Current().Primary)
	b.WriteString(titleStyle.Render("Keybindings"))
	b.WriteString("\n\n")

	keyStyle := lipgloss.NewStyle().Bold(true).Foreground(theme.Current().Warning).Width(helpKeyWidth)
	for _, binding := range bindings {
		fmt.Fprintf(b, "%s %s\n", keyStyle.Render(strings.Join(binding.Keys, " / ")), binding.What)
	}

	b.WriteString("\nPress '?' or 'esc' to close\n")

	return b.String()
}
