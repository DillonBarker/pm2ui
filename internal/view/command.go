package view

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/DillonBarker/pm2ui/internal/ui"
)

// command is a parsed `:` command line.
type command struct {
	verb string // canonical verb, see parseCommand
	arg  string // target / namespace / name; "" when absent
	n    int    // scale count
}

// targetVerbs act on a pm2 target: a name, a pm_id, or "all".
var targetVerbs = map[string]bool{
	"restart": true, "reload": true, "stop": true, "start": true, "delete": true,
}

// mutating reports whether the command changes pm2 state (blocked when
// read-only).
func (c command) mutating() bool {
	return targetVerbs[c.verb] || c.verb == "scale" || c.verb == "save" || c.verb == "flush"
}

// parseCommand parses a command line (without the leading ':').
func parseCommand(line string) (command, error) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return command{}, fmt.Errorf("empty command")
	}
	verb, args := fields[0], fields[1:]
	switch verb {
	case "q", "q!", "quit", "exit":
		return command{verb: "quit"}, nil
	case "ns", "namespace":
		if len(args) > 1 {
			return command{}, fmt.Errorf("usage: :ns [name]")
		}
		return command{verb: "ns", arg: strings.Join(args, "")}, nil
	case "pr", "proc", "procs", "processes", "ps":
		return command{verb: "procs"}, nil
	case "logs", "log", "lo":
		if len(args) > 1 {
			return command{}, fmt.Errorf("usage: :logs [name|id]")
		}
		return command{verb: "logs", arg: strings.Join(args, "")}, nil
	case "restart", "reload", "stop", "start", "delete", "del":
		if verb == "del" {
			verb = "delete"
		}
		if len(args) != 1 {
			return command{}, fmt.Errorf("usage: :%s <name|id|all>", verb)
		}
		return command{verb: verb, arg: args[0]}, nil
	case "scale":
		if len(args) != 2 {
			return command{}, fmt.Errorf("usage: :scale <name> <instances>")
		}
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 {
			return command{}, fmt.Errorf("scale: %q is not a positive number", args[1])
		}
		return command{verb: "scale", arg: args[0], n: n}, nil
	case "save", "flush":
		if len(args) != 0 {
			return command{}, fmt.Errorf("usage: :%s", verb)
		}
		return command{verb: verb}, nil
	case "help", "?":
		return command{verb: "help"}, nil
	}
	return command{}, fmt.Errorf("unknown command %q (try :help)", verb)
}

// staticCommands complete before any process names are known.
var staticCommands = []string{
	"delete ", "flush", "help", "logs", "ns", "procs", "q", "reload ",
	"restart ", "save", "scale ", "start ", "stop ",
}

// commandCandidates returns completion candidates for the given process
// names and namespaces.
func commandCandidates(names, namespaces []string) []string {
	out := append([]string(nil), staticCommands...)
	for _, v := range []string{"restart", "reload", "stop", "start", "delete"} {
		out = append(out, v+" all")
		for _, n := range names {
			out = append(out, v+" "+n)
		}
	}
	for _, n := range names {
		out = append(out, "logs "+n, "scale "+n+" ")
	}
	for _, ns := range namespaces {
		out = append(out, "ns "+ns)
	}
	sort.Strings(out)
	return dedupe(out)
}

func dedupe(sorted []string) []string {
	out := sorted[:0]
	for i, s := range sorted {
		if i == 0 || s != sorted[i-1] {
			out = append(out, s)
		}
	}
	return out
}

// cmdHintSuffix returns the untyped suffix of the first matching candidate,
// or "".
func cmdHintSuffix(text string, candidates []string) string {
	if text == "" {
		return ""
	}
	for _, cmd := range candidates {
		if strings.HasPrefix(cmd, text) && cmd != text {
			return cmd[len(text):]
		}
	}
	return ""
}

// history is a shell-style command history with ↑/↓ navigation.
type history struct {
	entries []string
	pos     int // == len(entries) when not browsing
}

func (h *history) add(s string) {
	if s == "" {
		return
	}
	if n := len(h.entries); n == 0 || h.entries[n-1] != s {
		h.entries = append(h.entries, s)
		if len(h.entries) > 100 {
			h.entries = h.entries[1:]
		}
	}
	h.pos = len(h.entries)
}

func (h *history) reset() { h.pos = len(h.entries) }

// prev moves back in history; ok is false at the oldest entry.
func (h *history) prev() (string, bool) {
	if h.pos == 0 {
		return "", false
	}
	h.pos--
	return h.entries[h.pos], true
}

// next moves forward; past the newest entry it returns "" (a fresh line).
func (h *history) next() string {
	if h.pos >= len(h.entries) {
		return ""
	}
	h.pos++
	if h.pos == len(h.entries) {
		return ""
	}
	return h.entries[h.pos]
}

// CommandBar is the k9s-style `:` prompt, shown above the panes.
type CommandBar struct {
	container  *tview.Flex
	bar        *tview.TextView
	app        *ui.App
	text       string
	hist       history
	Active     bool
	candidates func() []string
	onRun      func(string)
	onClose    func()
}

func newCommandBar(app *ui.App, candidates func() []string, onRun func(string), onClose func()) *CommandBar {
	bar := tview.NewTextView()
	bar.SetDynamicColors(true)
	bar.SetBackgroundColor(tcell.ColorDefault)
	bar.SetTextColor(tcell.ColorWhite)

	container := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(bar, 1, 0, true)
	container.SetBorder(true)
	container.SetBorderColor(tcell.ColorMediumSpringGreen)
	container.SetTitle(" Command ")
	container.SetTitleColor(tcell.ColorMediumSpringGreen)
	container.SetBackgroundColor(tcell.ColorDefault)

	c := &CommandBar{container: container, bar: bar, app: app, candidates: candidates, onRun: onRun, onClose: onClose}
	bar.SetInputCapture(c.handleKey)
	return c
}

func (c *CommandBar) handleKey(event *tcell.EventKey) *tcell.EventKey {
	switch event.Key() {
	case tcell.KeyEscape:
		c.Stop()
	case tcell.KeyEnter:
		line := strings.TrimSpace(c.text)
		c.hist.add(line)
		c.Stop()
		if line != "" && c.onRun != nil {
			c.onRun(line)
		}
	case tcell.KeyTab, tcell.KeyRight:
		if suffix := cmdHintSuffix(c.text, c.candidates()); suffix != "" {
			c.text += suffix
		}
	case tcell.KeyUp:
		if s, ok := c.hist.prev(); ok {
			c.text = s
		}
	case tcell.KeyDown:
		c.text = c.hist.next()
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if r := []rune(c.text); len(r) > 0 {
			c.text = string(r[:len(r)-1])
		}
	case tcell.KeyCtrlU:
		c.text = ""
	case tcell.KeyRune:
		c.text += string(event.Rune())
	default:
		return event
	}
	c.render()
	return nil
}

func (c *CommandBar) render() {
	if !c.Active {
		c.bar.SetText("")
		return
	}
	display := " [::b]>[::-] " + tview.Escape(c.text)
	if suffix := cmdHintSuffix(c.text, c.candidates()); suffix != "" {
		display += "[gray]" + tview.Escape(suffix) + "[-]"
	}
	c.bar.SetText(display + "[::r] [::-]")
}

// Start opens the prompt and focuses it. The caller sizes the container.
func (c *CommandBar) Start() {
	if c.Active {
		return
	}
	c.Active = true
	c.text = ""
	c.hist.reset()
	c.render()
	c.app.SetFocus(c.bar)
}

// Stop closes the prompt; onClose restores layout and focus.
func (c *CommandBar) Stop() {
	c.Active = false
	c.text = ""
	c.render()
	if c.onClose != nil {
		c.onClose()
	}
}
