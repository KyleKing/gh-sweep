package keymap_test

import (
	"strings"
	"testing"

	"github.com/kyleking/aragonite/keyusage"

	"github.com/KyleKing/gh-sweep/internal/tui/keymap"
)

func TestRenderHelpListsEveryBinding(t *testing.T) {
	t.Parallel()

	var b strings.Builder

	out := keymap.RenderHelp(&b, append(keymap.Common(), keyusage.Binding{Keys: []string{"x", "y"}, What: "extra"}))

	for _, want := range []string{"Keybindings", "up / k", "q / ctrl+c", "x / y", "extra", "Press '?'"} {
		if !strings.Contains(out, want) {
			t.Errorf("help is missing %q:\n%s", want, out)
		}
	}
}
