package view

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

const helpText = `[::b]pm2ui — Key Bindings[-::-]

[yellow]Navigation (k9s-style drill-down)[-]
  j / k, ↑ / ↓   Move
  Enter          Drill into logs (selected service, or the Space selection)
  l              Logs (all services, or the Space selection)
  Esc            Back one level / clear selection / clear filter
  v              Toggle split view (table + logs side by side)
  f              Fullscreen logs (split view)
  /              Filter by name — regex, case-insensitive, !inverts (/!worker)

[yellow]Process[-]
  i              Describe (live details, paths, versions)
  y              Raw pm2 entry as JSON, incl. env vars (i / y switch)
  Space          Toggle multi-select (cursor advances)%s

[yellow]Sorting[-]
  Shift+I/N/S    ID / name / status
  Shift+P/C/M    PID / CPU / memory
  Shift+R/U      Restarts / uptime   (again to reverse)

[yellow]Logs[-]
  /              Search (regex, logs focused)
  m / c          Mark line / clear panel
  t              Stream: both / stdout / stderr
  a / w / p / T  Autoscroll / wrap / pause / timestamps
  S              Save buffer to a file (logs focused)
  0              Tail live      1  Head
  2-6            Last 50 / 100 / 200 / 500 / 1000 lines
  ↑ PgUp k g     Scroll up (pauses tailing); G / End resumes

[yellow]Commands (:) — Tab/→ completes, ↑/↓ history[-]
  :logs [name|id]          Logs for a process (or current selection)
  :procs                   Back to the process table
  :ns [name]               Scope to a namespace (:ns clears)%s
  :help  :q                Help / quit

[yellow]Instances[-]
  Rows are pm2 instances, keyed by ID: cluster instances share a name
  and are acted on individually. Their logs show as name#id.

[gray]Esc, q or ? closes[-]`

const helpActions = `
  r              Restart (--update-env)
  ctrl+r         Graceful reload (zero-downtime in cluster mode)
  u              Start stopped
  s / d          Stop / delete (confirms)
  e              Edit the script in $VISUAL / $EDITOR

  With a Space-selection, actions apply to ALL selected instances.`

const helpCommandsRW = `
  :restart|reload|start <name|id|all>
  :stop|delete <name|id|all>   (confirms)
  :scale <name> <n>        Scale a cluster app
  :save  :flush            Save process list / clear log files`

func newHelpView(readOnly bool) *tview.TextView {
	actions, cmds := helpActions, helpCommandsRW
	if readOnly {
		actions = "\n\n  [red]Read-only mode: actions are disabled.[-]"
		cmds = ""
	}
	tv := tview.NewTextView()
	tv.SetDynamicColors(true)
	tv.SetScrollable(true)
	tv.SetTextAlign(tview.AlignLeft)
	tv.SetBackgroundColor(tcell.ColorDefault)
	tv.SetTextColor(tcell.ColorDefault)
	tv.SetBorderPadding(1, 1, 2, 2)
	tv.SetBorder(true)
	tv.SetBorderColor(tcell.ColorYellow)
	tv.SetTitle(" Help ")
	tv.SetTitleColor(tcell.ColorYellow)
	tv.SetText(fmt.Sprintf(helpText, actions, cmds))
	return tv
}
