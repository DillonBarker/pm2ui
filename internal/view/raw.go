package view

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/DillonBarker/pm2ui/internal/pm2"
)

// jsonKey matches an object key at the start of an indented JSON line.
var jsonKey = regexp.MustCompile(`(?m)^(\s*)("(?:[^"\\]|\\.)*")(:)`)

// newRawView shows a process's full `pm2 jlist` entry — the k9s `y` (YAML)
// view for pm2. It includes pm2_env.env, the process environment.
func newRawView(p pm2.Process) *tview.TextView {
	tv := tview.NewTextView()
	tv.SetDynamicColors(true)
	tv.SetScrollable(true)
	tv.SetWrap(false)
	tv.SetBackgroundColor(tcell.ColorDefault)
	tv.SetTextColor(tcell.ColorDefault)
	tv.SetBorderPadding(0, 0, 1, 1)
	tv.SetBorder(true)
	tv.SetBorderColor(tcell.ColorAqua)
	tv.SetTitle(fmt.Sprintf(" Raw — %s#%d  [gray](j/k scroll · Esc or y closes)[-] ", tview.Escape(p.Name), p.PM2ID))
	tv.SetTitleColor(tcell.ColorAqua)
	tv.SetText(rawText(p.Raw))
	return tv
}

// rawText pretty-prints raw JSON with highlighted keys. Content is escaped
// so values can't be read as color tags.
func rawText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "[gray]no raw data[-]"
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return tview.Escape(string(raw))
	}
	return jsonKey.ReplaceAllString(tview.Escape(buf.String()), "$1[yellow]$2[-]$3")
}
