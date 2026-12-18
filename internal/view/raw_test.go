package view

import (
	"strings"
	"testing"
)

func TestRawText(t *testing.T) {
	got := rawText([]byte(`{"name":"api","pm2_env":{"env":{"TAG":"[red]x"}}}`))
	for _, want := range []string{
		`[yellow]"name"[-]: "api"`,
		`  [yellow]"pm2_env"[-]: {`,
		`[yellow]"TAG"[-]: "[red[]x"`, // value escaped, not a color tag
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rawText missing %q in:\n%s", want, got)
		}
	}
	if rawText(nil) == "" {
		t.Error("empty raw should render a placeholder")
	}
}
