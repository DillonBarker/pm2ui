package ui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/DillonBarker/pm2ui/internal/pm2"
)

// StatusBar displays the k9s-style header with logo, info, and key hints.
type StatusBar struct {
	*tview.Flex
	context  *tview.TextView
	info     *tview.TextView
	hints    *tview.TextView
	hintList []KeyHint
	dimmed   bool
}

// NewStatusBar creates a new status bar header.
func NewStatusBar() *StatusBar {
	info := tview.NewTextView()
	info.SetDynamicColors(true)
	info.SetBackgroundColor(tcell.ColorDefault)
	info.SetTextColor(tcell.ColorDefault)
	info.SetTextAlign(tview.AlignLeft)

	hints := tview.NewTextView()
	hints.SetDynamicColors(true)
	hints.SetBackgroundColor(tcell.ColorDefault)
	hints.SetTextColor(tcell.ColorDefault)
	hints.SetWrap(true)
	hints.SetWordWrap(true)
	hints.SetBorderPadding(0, 0, 1, 0) // indent wrapped lines too

	context := tview.NewTextView()
	context.SetDynamicColors(true)
	context.SetBackgroundColor(tcell.ColorDefault)
	context.SetTextColor(tcell.ColorDefault)

	flex := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(context, 0, 0, false). // hidden until SetContext
		AddItem(info, 1, 0, false).
		AddItem(hints, 0, 1, false)

	return &StatusBar{
		Flex:    flex,
		context: context,
		info:    info,
		hints:   hints,
	}
}

// SetContext shows a k9s-style context line (host, versions, totals) above
// the counts. Empty hides it.
func (s *StatusBar) SetContext(text string) {
	s.context.SetText(text)
	h := 0
	if text != "" {
		h = 1
	}
	s.ResizeItem(s.context, h, 0)
}

// Update refreshes the status bar with current process counts.
// filtered is the currently visible (post-filter) list; total is the
// unfiltered count; ns is the active namespace scope ("" = all).
func (s *StatusBar) Update(filtered []pm2.Process, total int, filter, ns string) {
	var online, errored, stopped, pending int
	for _, p := range filtered {
		switch {
		case p.PM2Env.Status == pm2.StatusOnline:
			online++
		case p.PM2Env.Status == pm2.StatusErrored:
			errored++
		case pm2.IsTransitional(p.PM2Env.Status):
			pending++
		default: // stopped, one-launch-status
			stopped++
		}
	}

	var processCount string
	if filter != "" {
		processCount = fmt.Sprintf("[::b]%d/%d[-::-]", len(filtered), total)
	} else {
		processCount = fmt.Sprintf("[::b]%d[-::-]", total)
	}
	text := fmt.Sprintf("Processes: %s  [green::b]Online: %d[-::-]  [red::b]Errored: %d[-::-]  [gray]Stopped: %d[-]",
		processCount, online, errored, stopped)
	if pending > 0 {
		text += fmt.Sprintf("  [orange::b]Restarting: %d[-::-]", pending)
	}

	if ns != "" {
		text += fmt.Sprintf("  ns: [aqua]%s[-]", tview.Escape(ns))
	}

	if filter != "" {
		text += fmt.Sprintf("  Filter: [aqua]%s[-]", tview.Escape(filter))
	}

	s.info.SetText(text)
}

// SetKeyHints sets the key hints displayed in the header.
func (s *StatusBar) SetKeyHints(hintList []KeyHint) {
	s.hintList = hintList
	s.renderHints()
}

// SetDimmed grays out the hints when the pane doesn't own the keyboard.
func (s *StatusBar) SetDimmed(dimmed bool) {
	if s.dimmed == dimmed {
		return
	}
	s.dimmed = dimmed
	s.renderHints()
}

func (s *StatusBar) renderHints() {
	keyColor, actionColor := "aqua", "white"
	if s.dimmed {
		keyColor, actionColor = "gray", "gray"
	}
	// Non-breaking spaces inside a hint keep "<key> action" together when
	// the line word-wraps; plain spaces separate hints.
	var parts []string
	for _, h := range s.hintList {
		action := strings.ReplaceAll(h.Action, " ", "\u00a0")
		parts = append(parts, fmt.Sprintf("[%s::b]<%s>[-::-]\u00a0[%s]%s[-]", keyColor, h.Key, actionColor, action))
	}
	s.hints.SetText(strings.Join(parts, "   "))
}
