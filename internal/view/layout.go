package view

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/DillonBarker/pm2ui/internal/config"
	"github.com/DillonBarker/pm2ui/internal/model"
	"github.com/DillonBarker/pm2ui/internal/pm2"
	"github.com/DillonBarker/pm2ui/internal/ui"
)

// Page names. "main" holds the panes; the rest are overlays.
const (
	pageMain     = "main"
	pageHelp     = "help"
	pageDescribe = "describe"
	pageRaw      = "raw"
	pageConfirm  = "confirm"
)

// Layout orchestrates views and navigation.
//
// Navigation is k9s-style drill-down by default: the process table owns the
// screen, Enter/l drills into logs, Esc comes back. `v` (or layout: split)
// switches to the side-by-side view, where `f` makes logs fullscreen.
type Layout struct {
	app          *ui.App
	client       *pm2.Client
	watcher      *pm2.Watcher
	processView  *ProcessView
	logsView     *LogsView
	processModel *model.ProcessTable
	history      *model.History
	cmdBar       *CommandBar
	flashWidget  *ui.FlashWidget
	crumbs       *tview.TextView
	root         *tview.Flex
	splitView    *tview.Flex
	cfg          config.Config
	version      string
	split        bool
	logsFocused  bool
	fullscreen   bool
	startupWarn  error
	// detailID/detailPage identify the live overlay (describe) refreshed on
	// each poll; detailPage "" means none is open.
	detailID   int
	detailPage string
	detailView *tview.TextView
	// pm2Version is set once at startup; read on the poll goroutine.
	pm2Version string
	hostname   string
	// prevProcs, restartFlash, pm2Down and lastProcs are only touched on
	// the watcher's poll goroutine.
	prevProcs    map[int]procSnapshot
	restartFlash map[int]restartThrottle
	pm2Down      bool
	lastProcs    []pm2.Process
	// windowTitle is the last title pushed to the terminal; only touched on
	// the watcher's poll goroutine.
	windowTitle string
}

type procSnapshot struct {
	status   string
	restarts int
}

// restartThrottle limits restart flashes for a crash-looping instance.
type restartThrottle struct {
	last       time.Time
	suppressed int // restarts since the last flash
}

// restartFlashEvery is the minimum gap between restart flashes per instance.
const restartFlashEvery = 10 * time.Second

// NewLayout creates the main application layout. cfgWarn, if non-nil, is
// surfaced as a flash once the UI is up (config problems fall back to
// defaults rather than aborting).
func NewLayout(cfg config.Config, cfgWarn error, version string) *Layout {
	app := ui.NewApp(cfg.MouseEnabled)
	client := pm2.NewClient(cfg.RPC)
	watcher := pm2.NewWatcher(client, cfg.RefreshInterval)
	processModel := model.NewProcessTable()
	processModel.SetNamespace(cfg.Namespace)
	processView := NewProcessView(app, processModel, cfg.ReadOnly)
	logsView := NewLogsView(app, cfg)
	flashWidget := ui.NewFlashWidget()
	flashWidget.SetApp(app.Application)
	host, _ := os.Hostname()

	l := &Layout{
		app:          app,
		client:       client,
		watcher:      watcher,
		processView:  processView,
		logsView:     logsView,
		processModel: processModel,
		history:      model.NewHistory(),
		flashWidget:  flashWidget,
		cfg:          cfg,
		version:      version,
		split:        cfg.Split,
		startupWarn:  cfgWarn,
		hostname:     host,
	}
	l.cmdBar = newCommandBar(app, l.commandCandidates, l.runCommand, l.closeCommand)
	l.wireActions()
	return l
}

// Run starts the TUI application.
func (l *Layout) Run() error {
	initialized := false
	l.watcher.OnUpdate(func(procs []pm2.Process) {
		if l.pm2Down {
			l.pm2Down = false
			l.app.QueueUpdateDraw(func() { l.Flash(ui.FlashInfo, "Reconnected to pm2") })
		}
		l.lastProcs = procs
		l.history.Record(procs)
		l.processModel.Update(procs)
		l.updateWindowTitle(procs)
		l.updateContext(procs)
		setChanged := l.notifyStateChanges(procs)
		if !initialized {
			initialized = true
			l.app.QueueUpdateDraw(func() {
				l.logsView.ShowAll(procs)
				l.updateCrumbs()
			})
			return
		}
		if setChanged {
			// Processes appeared or vanished: reconcile the log stream
			// in place instead of restarting it.
			l.app.QueueUpdateDraw(func() {
				l.logsView.UpdateProcessSet(procs)
			})
		}
		l.refreshDetail(procs)
	})

	// Errors flash once when pm2 becomes unreachable (not every poll); the
	// header keeps showing it until a poll succeeds.
	l.watcher.OnError(func(err error) {
		first := !l.pm2Down
		l.pm2Down = true
		l.updateContext(l.lastProcs)
		if first {
			l.app.QueueUpdateDraw(func() {
				l.Flash(ui.FlashError, fmt.Sprintf("PM2 unreachable: %v", firstLine(err.Error())))
			})
		}
	})

	l.processModel.OnChange(func(procs []pm2.Process) {
		l.processView.UpdateProcesses(procs)
	})

	l.splitView = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(l.processView.Layout(), 0, 1, true).
		AddItem(l.logsView.Layout(), 0, l.cfg.SplitRatio, false)
	l.app.Pages.AddPage(pageMain, l.splitView, true, true)

	l.crumbs = tview.NewTextView()
	l.crumbs.SetDynamicColors(true)
	l.crumbs.SetBackgroundColor(tcell.ColorDefault)
	footer := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(l.crumbs, 0, 1, false).
		AddItem(l.flashWidget, 0, 2, false)

	l.root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(l.cmdBar.container, 0, 0, false). // shown while typing a command
		AddItem(l.app.Pages, 0, 1, true).
		AddItem(footer, 1, 0, false)
	l.app.SetRoot(l.root, true)

	l.setupGlobalKeys()
	l.applyPanes()
	l.focusTable()

	go func() {
		if v, err := l.client.Version(); err == nil {
			l.app.QueueUpdate(func() { l.pm2Version = v })
		}
	}()

	l.watcher.Start()
	defer l.watcher.Stop()

	// With the native client, the daemon's event bus triggers an immediate
	// refresh on restart/exit/online/stop, so status changes show without
	// waiting for the next poll.
	if l.client.RPCEnabled() {
		stopEvents := make(chan struct{})
		defer close(stopEvents)
		events := pm2.Subscribe(l.client.Home(), stopEvents)
		go func() {
			for range events {
				l.watcher.Refresh()
			}
		}()
	}

	if l.startupWarn != nil {
		warn := l.startupWarn
		go func() {
			time.Sleep(300 * time.Millisecond) // let the app start drawing
			l.app.QueueUpdateDraw(func() {
				l.Flash(ui.FlashWarn, fmt.Sprintf("Config: %v (using defaults)", warn))
			})
		}()
	}

	// Runs after tcell finalizes the screen, so the terminal is still there to
	// take the sequence.
	defer l.app.RestoreTerminalTitle()

	return l.app.Run()
}

func (l *Layout) wireActions() {
	// Focus state is centralized here so keyboard (SetFocus) and mouse
	// clicks stay in sync; every focus change lands in these callbacks.
	l.logsView.panel.SetFocusFunc(func() {
		l.logsFocused = true
		l.logsView.SetFocused(true)
		l.processView.SetFocused(false)
		l.logsView.statusBar.SetDimmed(false)
		l.processView.statusBar.SetDimmed(true)
		l.applyPanes()
	})
	l.processView.table.SetFocusFunc(func() {
		l.logsFocused = false
		l.logsView.SetFocused(false)
		l.processView.SetFocused(true)
		l.logsView.statusBar.SetDimmed(true)
		l.processView.statusBar.SetDimmed(false)
		l.applyPanes()
	})

	l.processView.SetOnViewLogs(func(proc pm2.Process) {
		// With a Space selection, Enter drills into the selection's logs.
		if sel := l.processView.SelectedProcesses(); len(sel) > 0 {
			l.logsView.ApplySelection(l.processModel.Raw(), sel)
		} else if !l.logsView.IsShowingSingle(proc.PM2ID) {
			l.logsView.ShowSingle(proc, procLabel(proc, l.processModel.Raw()))
		}
		l.focusLogs()
	})

	l.processView.SetOnDescribe(func(proc pm2.Process) {
		l.openDetail(pageDescribe, proc.PM2ID, newDescribeView(proc, l.history.Get(proc.PM2ID)))
	})
	l.processView.SetOnRaw(func(proc pm2.Process) {
		l.openDetail(pageRaw, proc.PM2ID, newRawView(proc))
	})
	l.processView.SetOnEdit(func(proc pm2.Process) {
		if l.blockedReadOnly() {
			return
		}
		l.edit(proc)
	})

	l.processView.SetOnSelectionChange(func(selected []pm2.Process) {
		l.logsView.ApplySelection(l.processModel.Raw(), selected)
		l.updateCrumbs()
	})

	l.processView.SetOnRestart(func(procs []pm2.Process) {
		l.runBulk("Restart", "Restarted", procs, l.client.Restart, nil)
	})
	l.processView.SetOnReload(func(procs []pm2.Process) {
		l.runBulk("Reload", "Reloaded", procs, l.client.Reload, nil)
	})
	l.processView.SetOnStop(func(procs []pm2.Process) {
		l.confirm(bulkPrompt("Stop", procs), func() {
			l.runBulk("Stop", "Stopped", procs, l.client.Stop, nil)
		})
	})
	l.processView.SetOnStart(func(procs []pm2.Process) {
		var stopped []pm2.Process
		for _, p := range procs {
			if p.PM2Env.Status != pm2.StatusOnline {
				stopped = append(stopped, p)
			}
		}
		if len(stopped) == 0 {
			l.Flash(ui.FlashInfo, "Already online")
			return
		}
		l.runBulk("Start", "Started", stopped, l.client.Start, nil)
	})
	l.processView.SetOnDelete(func(procs []pm2.Process) {
		l.confirm(bulkPrompt("Delete", procs), func() {
			l.runBulk("Delete", "Deleted", procs, l.client.Delete, func(succeeded []int) {
				l.processView.DeselectIDs(succeeded)
			})
		})
	})
}

// blockedReadOnly flashes and returns true when read-only mode forbids a
// state-changing action. Event loop only.
func (l *Layout) blockedReadOnly() bool {
	if l.cfg.ReadOnly {
		l.Flash(ui.FlashWarn, "Read-only mode: actions are disabled")
		return true
	}
	return false
}

// bulkPrompt phrases a confirmation for one or many targets.
func bulkPrompt(verb string, procs []pm2.Process) string {
	if len(procs) == 1 {
		return fmt.Sprintf("%s %s (id %d)?", verb, procs[0].Name, procs[0].PM2ID)
	}
	return fmt.Sprintf("%s %d processes?", verb, len(procs))
}

// runBulk applies a pm2 action to every target by pm_id on a worker
// goroutine and flashes one summary. onDone (optional) runs on the event
// loop with the pm_ids that succeeded.
func (l *Layout) runBulk(verb, done string, procs []pm2.Process, action func(pm2.Target) error, onDone func(succeeded []int)) {
	if l.blockedReadOnly() {
		return
	}
	all := l.processModel.Raw()
	l.Flash(ui.FlashInfo, fmt.Sprintf("%s %s…", verb, labelsOf(procs, all)))
	go func() {
		var succeeded []int
		var okLabels, failed []string
		var firstErr error
		for _, p := range procs {
			if err := action(pm2.ID(p.PM2ID)); err != nil {
				failed = append(failed, procLabel(p, all))
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			succeeded = append(succeeded, p.PM2ID)
			okLabels = append(okLabels, procLabel(p, all))
		}
		l.watcher.Refresh()
		l.app.QueueUpdateDraw(func() {
			switch {
			case len(failed) > 0:
				l.Flash(ui.FlashError, fmt.Sprintf("%s failed for %s: %v", verb, joinLabels(failed), firstErr))
			default:
				l.Flash(ui.FlashInfo, fmt.Sprintf("%s %s", done, joinLabels(okLabels)))
			}
			if onDone != nil && len(succeeded) > 0 {
				onDone(succeeded)
			}
		})
	}()
}

func labelsOf(procs []pm2.Process, all []pm2.Process) string {
	labels := make([]string, len(procs))
	for i, p := range procs {
		labels[i] = procLabel(p, all)
	}
	return joinLabels(labels)
}

// runAsync runs a pm2 call off the event loop and flashes the outcome.
func (l *Layout) runAsync(desc, done string, fn func() error) {
	l.Flash(ui.FlashInfo, desc+"…")
	go func() {
		err := fn()
		l.watcher.Refresh()
		l.app.QueueUpdateDraw(func() {
			if err != nil {
				l.Flash(ui.FlashError, fmt.Sprintf("%s failed: %v", desc, err))
				return
			}
			l.Flash(ui.FlashInfo, done)
		})
	}()
}

// --- commands -------------------------------------------------------------

func (l *Layout) commandCandidates() []string {
	seen := map[string]bool{}
	var names []string
	for _, p := range l.processModel.Raw() {
		if !seen[p.Name] {
			seen[p.Name] = true
			names = append(names, p.Name)
		}
	}
	return commandCandidates(names, l.processModel.Namespaces())
}

func (l *Layout) startCommand() {
	l.root.ResizeItem(l.cmdBar.container, 3, 0)
	l.cmdBar.Start()
}

// closeCommand hides the prompt and hands focus back to the visible pane.
func (l *Layout) closeCommand() {
	l.root.ResizeItem(l.cmdBar.container, 0, 0)
	if front, _ := l.app.Pages.GetFrontPage(); front != pageMain {
		return // the command opened an overlay; it owns focus
	}
	if l.logsFocused {
		l.focusLogs()
	} else {
		l.focusTable()
	}
}

func (l *Layout) runCommand(line string) {
	c, err := parseCommand(line)
	if err != nil {
		l.Flash(ui.FlashError, err.Error())
		return
	}
	if c.mutating() && l.blockedReadOnly() {
		return
	}
	switch c.verb {
	case "quit":
		l.logsView.Stop()
		l.app.Stop()
	case "help":
		l.showHelp()
	case "ns":
		l.processModel.SetNamespace(c.arg)
		l.processView.Refresh()
		l.updateCrumbs()
		if c.arg == "" {
			l.Flash(ui.FlashInfo, "Namespace scope cleared")
		} else {
			l.Flash(ui.FlashInfo, fmt.Sprintf("Scoped to namespace %q", c.arg))
		}
	case "procs":
		l.backToTable()
	case "logs":
		l.commandLogs(c.arg)
	case "restart":
		l.runAsync("Restart "+c.arg, "Restarted "+c.arg, func() error { return l.client.Restart(pm2.Target(c.arg)) })
	case "reload":
		l.runAsync("Reload "+c.arg, "Reloaded "+c.arg, func() error { return l.client.Reload(pm2.Target(c.arg)) })
	case "start":
		l.runAsync("Start "+c.arg, "Started "+c.arg, func() error { return l.client.Start(pm2.Target(c.arg)) })
	case "stop":
		l.confirm(fmt.Sprintf("Stop %s?", c.arg), func() {
			l.runAsync("Stop "+c.arg, "Stopped "+c.arg, func() error { return l.client.Stop(pm2.Target(c.arg)) })
		})
	case "delete":
		l.confirm(fmt.Sprintf("Delete %s?", c.arg), func() {
			l.runAsync("Delete "+c.arg, "Deleted "+c.arg, func() error { return l.client.Delete(pm2.Target(c.arg)) })
		})
	case "scale":
		l.runAsync(fmt.Sprintf("Scale %s to %d", c.arg, c.n), fmt.Sprintf("Scaled %s to %d", c.arg, c.n),
			func() error { return l.client.Scale(c.arg, c.n) })
	case "save":
		l.runAsync("Save", "Process list saved", l.client.Save)
	case "flush":
		l.confirm("Flush all log files?", func() {
			l.runAsync("Flush", "Logs flushed", l.client.Flush)
		})
	}
}

// commandLogs handles `:logs [name|id]`.
func (l *Layout) commandLogs(arg string) {
	all := l.processModel.Raw()
	if arg == "" {
		l.logsView.ApplySelection(all, l.processView.SelectedProcesses())
		l.focusLogs()
		return
	}
	matches := matchTarget(all, arg)
	switch len(matches) {
	case 0:
		l.Flash(ui.FlashError, fmt.Sprintf("No process %q", arg))
	case 1:
		l.logsView.ShowSingle(matches[0], procLabel(matches[0], all))
		l.focusLogs()
	default: // cluster instances: merged stream of all of them
		l.logsView.ApplySelection(all, matches)
		l.focusLogs()
	}
}

// matchTarget resolves a name or pm_id to processes.
func matchTarget(all []pm2.Process, arg string) []pm2.Process {
	id, err := strconv.Atoi(arg)
	var out []pm2.Process
	for _, p := range all {
		if p.Name == arg || (err == nil && p.PM2ID == id) {
			out = append(out, p)
		}
	}
	return out
}

// --- keys & navigation ----------------------------------------------------

func (l *Layout) setupGlobalKeys() {
	l.app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if l.cmdBar.Active {
			return event // the prompt has its own capture
		}
		isRune := func(r rune) bool {
			return event.Key() == tcell.KeyRune && event.Rune() == r
		}
		isEsc := event.Key() == tcell.KeyEsc

		// Overlay pages own the keyboard; global shortcuts must not fire
		// underneath them.
		if front, _ := l.app.Pages.GetFrontPage(); front != pageMain {
			closeKey := map[string]rune{pageHelp: '?', pageDescribe: 'i', pageRaw: 'y'}
			if r, ok := closeKey[front]; ok {
				if isEsc || isRune(r) || isRune('q') {
					l.closeOverlay(front)
					return nil
				}
				// Overlays are switchable in place: i <-> y.
				if front != pageHelp && (isRune('i') || isRune('y')) {
					if p, ok := l.processModel.ByID(l.detailID); ok {
						if isRune('i') {
							l.openDetail(pageDescribe, p.PM2ID, newDescribeView(p, l.history.Get(p.PM2ID)))
						} else {
							l.openDetail(pageRaw, p.PM2ID, newRawView(p))
						}
					}
					return nil
				}
				if isRune(':') {
					l.startCommand()
					return nil
				}
			}
			return event
		}

		if l.processView.Filtering {
			if isEsc {
				l.processView.ClearFilter()
				return nil
			}
			return event
		}
		if l.logsView.Searching {
			return event // search bar owns input; its capture handles Esc/Enter
		}

		logsVisible := l.logsFocused || l.split

		switch event.Key() {
		case tcell.KeyRune:
			switch event.Rune() {
			case ':':
				l.startCommand()
				return nil
			case '?':
				l.showHelp()
				return nil
			case 'v':
				l.toggleSplit()
				return nil
			case 'l':
				if !l.logsFocused {
					l.focusLogs()
					return nil
				}
			case 'f':
				l.toggleFullscreen()
				return nil
			}
			if logsVisible {
				if handled := l.logKey(event.Rune()); handled {
					return nil
				}
			}
		case tcell.KeyEsc:
			if l.handleEsc() {
				return nil
			}
		}
		return event
	})
}

// logKey handles log-panel shortcuts; they work from either pane while the
// logs are on screen.
func (l *Layout) logKey(r rune) bool {
	depth := map[rune]pm2.LogFilter{
		'0': {},
		'1': {Mode: pm2.FilterHead},
		'2': {Mode: pm2.FilterLastN, Lines: 50},
		'3': {Mode: pm2.FilterLastN, Lines: 100},
		'4': {Mode: pm2.FilterLastN, Lines: 200},
		'5': {Mode: pm2.FilterLastN, Lines: 500},
		'6': {Mode: pm2.FilterLastN, Lines: 1000},
	}
	if f, ok := depth[r]; ok {
		l.logsView.SetFilter(f)
		return true
	}
	switch r {
	case 'm':
		l.logsView.AddMark()
	case 'c':
		l.logsView.ClearPanel()
	case 'a':
		l.logsView.ToggleAutoScroll()
	case 'w':
		l.logsView.ToggleWordWrap()
	case 't':
		l.logsView.ToggleStream()
	case 'p':
		l.logsView.TogglePause()
	case 'T':
		l.logsView.ToggleTimestamps()
	case 'S':
		if !l.logsFocused {
			return false // table uses S for sort-by-status
		}
		l.saveLogs()
	case '/':
		if !l.logsFocused {
			return false // table handles '/' as process filter
		}
		l.logsView.StartSearch()
	default:
		return false
	}
	return true
}

// handleEsc walks back one level, k9s-style. Reports whether it acted.
func (l *Layout) handleEsc() bool {
	switch {
	case l.logsView.HasActiveSearch():
		l.logsView.ClearSearchUI()
	case l.logsFocused || l.fullscreen:
		l.backToTable()
	case l.logsView.Mode() == logModeSingle:
		l.syncLogsToSelection()
		l.updateCrumbs()
	case len(l.processView.SelectedProcesses()) > 0:
		l.processView.ClearSelections()
	case l.processModel.Filter() != "":
		l.processView.ClearFilter()
	default:
		return false
	}
	return true
}

// backToTable leaves the logs (and any single-service stream) for the table.
func (l *Layout) backToTable() {
	l.fullscreen = false
	l.syncLogsToSelection()
	l.focusTable()
}

// syncLogsToSelection returns the log stream to the merged view filtered by
// the current Space selection.
func (l *Layout) syncLogsToSelection() {
	l.logsView.ApplySelection(l.processModel.Raw(), l.processView.SelectedProcesses())
}

// applyPanes sizes the two panes for the current navigation state.
func (l *Layout) applyPanes() {
	if l.splitView == nil {
		return
	}
	showTable, showLogs := true, true
	switch {
	case !l.split:
		showTable, showLogs = !l.logsFocused, l.logsFocused
	case l.fullscreen:
		showTable = false
	}
	tableW, logsW := 0, 0
	if showTable {
		tableW = 1
	}
	if showLogs {
		logsW = 1
		if showTable {
			logsW = l.cfg.SplitRatio
		}
	}
	l.processView.SetLogoVisible(!l.split)
	l.splitView.ResizeItem(l.processView.Layout(), 0, tableW)
	l.splitView.ResizeItem(l.logsView.Layout(), 0, logsW)
	l.updateCrumbs()
}

// focusLogs and focusTable move keyboard focus; the SetFocusFunc callbacks
// update logsFocused, borders, hint dimming and pane sizes.
func (l *Layout) focusLogs()  { l.app.SetFocus(l.logsView.panel) }
func (l *Layout) focusTable() { l.app.SetFocus(l.processView.table) }

// toggleFullscreen: in split mode, collapses the table so logs take the full
// width; in drill-down mode, opens the logs.
func (l *Layout) toggleFullscreen() {
	if !l.split {
		if !l.logsFocused {
			l.focusLogs()
		}
		return
	}
	l.fullscreen = !l.fullscreen
	if l.fullscreen {
		l.focusLogs()
	}
	l.applyPanes()
}

func (l *Layout) toggleSplit() {
	l.split = !l.split
	l.fullscreen = false
	l.applyPanes()
	if l.split {
		l.Flash(ui.FlashInfo, "Split view (v toggles)")
	} else {
		l.Flash(ui.FlashInfo, "Drill-down view (v toggles)")
	}
}

// updateCrumbs renders the k9s-style breadcrumb trail. Event loop only.
func (l *Layout) updateCrumbs() {
	if l.crumbs == nil {
		return
	}
	crumbs := []string{"processes"}
	if ns := l.processModel.Namespace(); ns != "" {
		crumbs[0] = "processes(" + ns + ")"
	}
	if l.logsFocused || l.split {
		crumbs = append(crumbs, "logs:"+l.logsView.Target())
	}
	front, _ := l.app.Pages.GetFrontPage()
	switch front {
	case pageDescribe, pageRaw:
		name := strconv.Itoa(l.detailID)
		if p, ok := l.processModel.ByID(l.detailID); ok {
			name = procLabel(p, l.processModel.Raw())
		}
		crumbs = append(crumbs, front+":"+name)
	case pageHelp:
		crumbs = append(crumbs, "help")
	}
	var b strings.Builder
	for i, c := range crumbs {
		bg := "darkcyan"
		if i == len(crumbs)-1 {
			bg = "orange"
		}
		fmt.Fprintf(&b, "[black:%s:b] <%s> [-:-:-] ", bg, tview.Escape(c))
	}
	if l.cfg.ReadOnly {
		b.WriteString("[white:red:b] READ-ONLY [-:-:-]")
	}
	l.crumbs.SetText(b.String())
}

// --- overlays -------------------------------------------------------------

// openDetail shows a per-process overlay (describe or raw), replacing any
// open one.
func (l *Layout) openDetail(page string, id int, view *tview.TextView) {
	for _, p := range []string{pageDescribe, pageRaw} {
		l.app.Pages.RemovePage(p)
	}
	l.detailID = id
	l.detailPage = page
	l.detailView = view
	l.app.Pages.AddPage(page, view, true, true)
	l.app.SetFocus(view)
	l.updateCrumbs()
}

func (l *Layout) closeOverlay(page string) {
	if page == pageDescribe || page == pageRaw {
		l.detailPage = ""
		l.detailView = nil
	}
	l.app.Pages.RemovePage(page)
	if l.logsFocused {
		l.focusLogs()
	} else {
		l.focusTable()
	}
	l.updateCrumbs()
}

// refreshDetail re-renders the describe overlay with fresh data. The raw
// view is a snapshot (re-rendering would reset its scroll). Poll goroutine.
func (l *Layout) refreshDetail(procs []pm2.Process) {
	l.app.QueueUpdateDraw(func() {
		if l.detailPage != pageDescribe || l.detailView == nil {
			return
		}
		for _, p := range procs {
			if p.PM2ID == l.detailID {
				l.detailView.SetText(describeText(p, l.history.Get(p.PM2ID)))
				return
			}
		}
	})
}

func (l *Layout) showHelp() {
	if front, _ := l.app.Pages.GetFrontPage(); front == pageHelp {
		l.closeOverlay(pageHelp)
		return
	}
	helpView := newHelpView(l.cfg.ReadOnly)
	l.app.Pages.AddPage(pageHelp, helpView, true, true)
	l.app.SetFocus(helpView)
	l.updateCrumbs()
}

func (l *Layout) confirm(message string, onConfirm func()) {
	modal := ui.ConfirmDialog(message, onConfirm, func() {
		l.app.Pages.RemovePage(pageConfirm)
		if l.logsFocused {
			l.focusLogs()
		} else {
			l.focusTable()
		}
	})
	l.app.Pages.AddPage(pageConfirm, modal, true, true)
	l.app.SetFocus(modal)
}

// edit suspends the UI and opens the process's script in $VISUAL/$EDITOR
// (k9s `e`). Restarting afterwards is left to the user.
func (l *Layout) edit(p pm2.Process) {
	path := p.PM2Env.PMExecPath
	if path == "" {
		l.Flash(ui.FlashError, "No script path for "+p.Name)
		return
	}
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	var runErr error
	l.app.Suspend(func() {
		// Through the shell so EDITOR may carry arguments ("code -w").
		cmd := exec.Command("sh", "-c", editor+` "$1"`, "sh", path)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		runErr = cmd.Run()
	})
	if runErr != nil {
		l.Flash(ui.FlashError, fmt.Sprintf("Editor failed: %v", runErr))
		return
	}
	l.Flash(ui.FlashInfo, fmt.Sprintf("Edited %s — r restarts, ctrl+r reloads", p.Name))
}

func (l *Layout) saveLogs() {
	path, err := l.logsView.SaveBuffer()
	if err != nil {
		l.Flash(ui.FlashError, fmt.Sprintf("Save logs failed: %v", err))
		return
	}
	l.Flash(ui.FlashInfo, fmt.Sprintf("Logs saved to %s", path))
}

// Flash shows a flash message.
func (l *Layout) Flash(level ui.FlashLevel, msg string) {
	l.flashWidget.Show(level, tview.Escape(msg))
}

// --- poll-goroutine helpers -----------------------------------------------

// notifyStateChanges flashes when a process crashes or its restart count
// climbs, and reports whether the set of processes changed. Keyed by pm_id
// so cluster instances are tracked separately. Poll goroutine only.
func (l *Layout) notifyStateChanges(procs []pm2.Process) (setChanged bool) {
	next := make(map[int]procSnapshot, len(procs))
	for _, p := range procs {
		next[p.PM2ID] = procSnapshot{p.PM2Env.Status, p.PM2Env.RestartTime}
	}
	if l.prevProcs == nil {
		l.prevProcs = next
		return false
	}

	type note struct {
		level ui.FlashLevel
		msg   string
	}
	var notes []note
	for _, p := range procs {
		snap := next[p.PM2ID]
		prev, ok := l.prevProcs[p.PM2ID]
		if !ok {
			setChanged = true
			continue
		}
		label := procLabel(p, procs)
		switch {
		case snap.status == pm2.StatusErrored && prev.status != pm2.StatusErrored:
			notes = append(notes, note{ui.FlashError, fmt.Sprintf("%s errored", label)})
		case snap.restarts > prev.restarts:
			if msg, ok := l.throttleRestart(p.PM2ID, label, snap.restarts-prev.restarts, snap.restarts, time.Now()); ok {
				notes = append(notes, note{ui.FlashWarn, msg})
			}
		}
	}
	if len(next) != len(l.prevProcs) {
		setChanged = true
	}
	for id := range l.restartFlash {
		if _, ok := next[id]; !ok {
			delete(l.restartFlash, id)
		}
	}
	l.prevProcs = next

	if len(notes) > 0 {
		l.app.QueueUpdateDraw(func() {
			for _, n := range notes {
				l.Flash(n.level, n.msg)
			}
		})
	}
	return setChanged
}

// throttleRestart decides whether a restart of instance id gets a flash: at
// most one per restartFlashEvery, folding the restarts in between into the
// next message. Poll goroutine only.
func (l *Layout) throttleRestart(id int, label string, delta, total int, now time.Time) (string, bool) {
	if l.restartFlash == nil {
		l.restartFlash = make(map[int]restartThrottle)
	}
	t := l.restartFlash[id]
	t.suppressed += delta
	if !t.last.IsZero() && now.Sub(t.last) < restartFlashEvery {
		l.restartFlash[id] = t
		return "", false
	}
	msg := fmt.Sprintf("%s restarted (↺ %d)", label, total)
	if t.suppressed > 1 {
		msg = fmt.Sprintf("%s restarted %d× (↺ %d) — crash loop?", label, t.suppressed, total)
	}
	l.restartFlash[id] = restartThrottle{last: now}
	return msg, true
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// updateContext refreshes the header's k9s-style context line. Poll goroutine.
func (l *Layout) updateContext(procs []pm2.Process) {
	var cpu float64
	var mem int64
	for _, p := range procs {
		cpu += p.Monit.CPU
		mem += p.Monit.Memory
	}
	total := pm2.Process{Monit: pm2.Monit{Memory: mem}}
	transport := l.client.Transport()
	down := l.pm2Down
	l.app.QueueUpdateDraw(func() {
		ver := l.pm2Version
		if ver != "" && transport != "" {
			ver += " (" + transport + ")"
		}
		if down {
			ver = "unreachable"
		}
		l.processView.SetContext(contextLine(l.hostname, ver, l.version, cpu, total.FormatMemory(), l.cfg.ReadOnly))
		l.updateCrumbs()
	})
}

func contextLine(host, pm2Ver, uiVer string, cpu float64, mem string, readOnly bool) string {
	field := func(k, v string) string {
		if v == "" {
			v = "-"
		}
		return fmt.Sprintf("[orange]%s:[-] [white::b]%s[-::-]", k, tview.Escape(v))
	}
	pm2Field := field("PM2", pm2Ver)
	if pm2Ver == "unreachable" {
		pm2Field = "[orange]PM2:[-] [red::b]unreachable[-::-]"
	}
	parts := []string{
		field("Host", host),
		pm2Field,
		field("pm2ui", uiVer),
		field("CPU", fmt.Sprintf("%.1f%%", cpu)),
		field("MEM", mem),
	}
	s := " " + strings.Join(parts, "  ")
	if readOnly {
		s += "  [white:red:b] READ-ONLY [-:-:-]"
	}
	return s
}

// updateWindowTitle pushes a status summary to the terminal window/tab title
// so a glance at the tab bar shows what's up and what's down. It deliberately
// summarises every pm2 process, ignoring the table's filter and namespace
// scope — the tab is the at-a-glance view of the whole set. Poll goroutine only.
func (l *Layout) updateWindowTitle(procs []pm2.Process) {
	if !l.cfg.WindowTitle {
		return
	}
	title := ui.WindowTitle(procs)
	if title == l.windowTitle {
		return
	}
	l.windowTitle = title
	l.app.QueueUpdate(func() {
		l.app.SetTerminalTitle(title)
	})
}
