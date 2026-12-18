package view

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/DillonBarker/pm2ui/internal/model"
	"github.com/DillonBarker/pm2ui/internal/pm2"
	"github.com/DillonBarker/pm2ui/internal/ui"
)

const pm2uiLogo = `[aqua::b]  ____  __  __ ____  _   _ ___ [-::-]
[aqua::b] |  _ \|  \/  |___ \| | | |_ _|[-::-]
[aqua::b] | |_) | |\/| | __) | | | || | [-::-]
[aqua::b] |  __/| |  | |/ __/| |_| || | [-::-]
[aqua::b] |_|   |_|  |_|____/ \___/|___|[-::-]`

// procColumn is one table column: its header, the sort key it shows an
// indicator for, and how to render a process into it.
type procColumn struct {
	ui.Column
	sort    model.SortColumn
	hasSort bool
	cell    func(p pm2.Process) string
}

var (
	colID = procColumn{Column: ui.Column{Title: "ID", AlignRight: true}, sort: model.SortByID, hasSort: true,
		cell: func(p pm2.Process) string { return fmt.Sprintf("[gray]%d[-]", p.PM2ID) }}
	colName = procColumn{Column: ui.Column{Title: "NAME", Expansion: 3}, sort: model.SortByName, hasSort: true,
		cell: func(p pm2.Process) string { return tview.Escape(p.Name) }}
	colNS = procColumn{Column: ui.Column{Title: "NAMESPACE", Expansion: 1},
		cell: func(p pm2.Process) string { return tview.Escape(orDash(p.PM2Env.Namespace)) }}
	colMode = procColumn{Column: ui.Column{Title: "MODE", Expansion: 1},
		cell: func(p pm2.Process) string { return p.ModeLabel() }}
	colStatus = procColumn{Column: ui.Column{Title: "STATUS", Expansion: 1}, sort: model.SortByStatus, hasSort: true,
		cell: func(p pm2.Process) string {
			return fmt.Sprintf("[%s]%s[-]", statusToColor(p.PM2Env.Status), p.PM2Env.Status)
		}}
	colPID = procColumn{Column: ui.Column{Title: "PID", Expansion: 1, AlignRight: true}, sort: model.SortByPID, hasSort: true,
		cell: func(p pm2.Process) string { return fmt.Sprintf("%d", p.PID) }}
	colCPU = procColumn{Column: ui.Column{Title: "CPU", Expansion: 1, AlignRight: true}, sort: model.SortByCPU, hasSort: true,
		cell: func(p pm2.Process) string { return fmt.Sprintf("%.1f%%", p.Monit.CPU) }}
	colMem = procColumn{Column: ui.Column{Title: "MEM", Expansion: 1, AlignRight: true}, sort: model.SortByMem, hasSort: true,
		cell: func(p pm2.Process) string { return p.FormatMemory() }}
	colRestarts = procColumn{Column: ui.Column{Title: "↺", Expansion: 1, AlignRight: true}, sort: model.SortByRestarts, hasSort: true,
		cell: func(p pm2.Process) string {
			color := "gray"
			switch {
			case p.PM2Env.Status == pm2.StatusErrored && p.PM2Env.RestartTime > 0:
				color = "red"
			case p.PM2Env.RestartTime > 0:
				color = "yellow"
			}
			return fmt.Sprintf("[%s]%d[-]", color, p.PM2Env.RestartTime)
		}}
	colUptime = procColumn{Column: ui.Column{Title: "UPTIME", Expansion: 1, AlignRight: true}, sort: model.SortByUptime, hasSort: true,
		cell: func(p pm2.Process) string { return p.FormatUptime() }}
)

// tableColumns picks the visible columns. NAMESPACE only appears when the
// view spans more than one namespace (k9s shows it for "all namespaces").
func tableColumns(showNS bool) []procColumn {
	cols := []procColumn{colID, colName}
	if showNS {
		cols = append(cols, colNS)
	}
	return append(cols, colMode, colStatus, colPID, colCPU, colMem, colRestarts, colUptime)
}

// showNamespaceColumn reports whether procs span more than one namespace.
func showNamespaceColumn(procs []pm2.Process) bool {
	if len(procs) == 0 {
		return false
	}
	first := procs[0].PM2Env.Namespace
	for _, p := range procs[1:] {
		if p.PM2Env.Namespace != first {
			return true
		}
	}
	return false
}

// ProcessView displays the process table. Rows, the cursor and the Space
// selection are all keyed by pm_id: cluster instances share a name.
type ProcessView struct {
	table           *ui.Table
	tableFrame      *tview.Frame
	statusBar       *ui.StatusBar
	header          *tview.Flex
	logo            *tview.TextView
	filterBar       *tview.InputField
	filterContainer *tview.Flex
	layout          *tview.Flex
	model           *model.ProcessTable
	app             *ui.App
	cursorID        int   // pm_id under the cursor (-1 = none)
	rowIDs          []int // pm_id of each rendered data row
	selections      map[int]bool
	readOnly        bool
	Filtering       bool

	// callbacks; action callbacks receive the Space-selection when one is
	// active, otherwise the cursor row (k9s bulk semantics).
	onViewLogs        func(proc pm2.Process)
	onDescribe        func(proc pm2.Process)
	onRaw             func(proc pm2.Process)
	onEdit            func(proc pm2.Process)
	onRestart         func(procs []pm2.Process)
	onReload          func(procs []pm2.Process)
	onStop            func(procs []pm2.Process)
	onStart           func(procs []pm2.Process)
	onDelete          func(procs []pm2.Process)
	onSelectionChange func([]pm2.Process)
}

// NewProcessView creates a new process table view.
func NewProcessView(app *ui.App, m *model.ProcessTable, readOnly bool) *ProcessView {
	table := ui.NewTable(columnsOf(tableColumns(false)))
	statusBar := ui.NewStatusBar()

	filterBar := tview.NewInputField()
	filterBar.SetLabel(" Filter (regex, !inverts): ")
	filterBar.SetLabelColor(tcell.ColorAqua)
	filterBar.SetFieldBackgroundColor(tcell.ColorDefault)
	filterBar.SetFieldTextColor(tcell.ColorWhite)
	filterBar.SetBackgroundColor(tcell.ColorDefault)

	// Use a bordered Flex as the container so Focus() properly cascades to filterBar.
	filterContainer := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(filterBar, 1, 0, true)
	filterContainer.SetBorder(true)
	filterContainer.SetBorderColor(tcell.ColorOrange)
	filterContainer.SetTitle(" Filter ")
	filterContainer.SetTitleColor(tcell.ColorOrange)
	filterContainer.SetBackgroundColor(tcell.ColorDefault)

	asciiLogo := tview.NewTextView()
	asciiLogo.SetDynamicColors(true)
	asciiLogo.SetBackgroundColor(tcell.ColorDefault)
	asciiLogo.SetText(pm2uiLogo)

	headerFlex := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(statusBar, 0, 1, false).
		AddItem(asciiLogo, 32, 0, false)

	tableFrame := tview.NewFrame(table).
		SetBorders(0, 0, 0, 0, 1, 1)
	tableFrame.SetBorder(true)
	tableFrame.SetBorderColor(tcell.ColorDarkCyan)
	tableFrame.SetTitle(" Processes ")
	tableFrame.SetTitleColor(tcell.ColorAqua)
	tableFrame.SetBackgroundColor(tcell.ColorDefault)

	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(headerFlex, 5, 0, false).
		AddItem(filterContainer, 0, 0, false). // hidden by default; shown below the header when filtering
		AddItem(tableFrame, 0, 1, true)

	pv := &ProcessView{
		table:           table,
		tableFrame:      tableFrame,
		statusBar:       statusBar,
		header:          headerFlex,
		logo:            asciiLogo,
		filterBar:       filterBar,
		filterContainer: filterContainer,
		layout:          layout,
		model:           m,
		app:             app,
		cursorID:        -1,
	}
	pv.SetReadOnly(readOnly)
	pv.setupKeys()
	return pv
}

func columnsOf(cols []procColumn) []ui.Column {
	out := make([]ui.Column, len(cols))
	for i, c := range cols {
		out[i] = c.Column
	}
	return out
}

// SetReadOnly hides the mutating key hints (the layout blocks the actions).
func (pv *ProcessView) SetReadOnly(ro bool) {
	pv.readOnly = ro
	hints := []ui.KeyHint{
		{Key: "enter", Action: "logs"},
		{Key: "l", Action: "all logs"},
		{Key: "space", Action: "select"},
		{Key: "i", Action: "describe"},
		{Key: "y", Action: "raw/env"},
	}
	if !ro {
		hints = append(hints,
			ui.KeyHint{Key: "r", Action: "restart"},
			ui.KeyHint{Key: "ctrl+r", Action: "reload"},
			ui.KeyHint{Key: "u", Action: "start"},
			ui.KeyHint{Key: "s", Action: "stop"},
			ui.KeyHint{Key: "d", Action: "delete"},
			ui.KeyHint{Key: "e", Action: "edit"},
		)
	}
	hints = append(hints,
		ui.KeyHint{Key: "/", Action: "filter"},
		ui.KeyHint{Key: ":", Action: "cmd"},
		ui.KeyHint{Key: "v", Action: "split"},
		ui.KeyHint{Key: "?", Action: "help"},
	)
	pv.statusBar.SetKeyHints(hints)
}

// Layout returns the root flex layout.
func (pv *ProcessView) Layout() *tview.Flex { return pv.layout }

// SetLogoVisible shows or hides the logo; split view is too narrow for it.
func (pv *ProcessView) SetLogoVisible(on bool) {
	w := 0
	if on {
		w = 32
	}
	pv.header.ResizeItem(pv.logo, w, 0)
}

// SetContext sets the header's context line.
func (pv *ProcessView) SetContext(text string) { pv.statusBar.SetContext(text) }

func (pv *ProcessView) SetOnViewLogs(fn func(pm2.Process))          { pv.onViewLogs = fn }
func (pv *ProcessView) SetOnDescribe(fn func(pm2.Process))          { pv.onDescribe = fn }
func (pv *ProcessView) SetOnRaw(fn func(pm2.Process))               { pv.onRaw = fn }
func (pv *ProcessView) SetOnEdit(fn func(pm2.Process))              { pv.onEdit = fn }
func (pv *ProcessView) SetOnSelectionChange(fn func([]pm2.Process)) { pv.onSelectionChange = fn }
func (pv *ProcessView) SetOnRestart(fn func([]pm2.Process))         { pv.onRestart = fn }
func (pv *ProcessView) SetOnReload(fn func([]pm2.Process))          { pv.onReload = fn }
func (pv *ProcessView) SetOnStop(fn func([]pm2.Process))            { pv.onStop = fn }
func (pv *ProcessView) SetOnStart(fn func([]pm2.Process))           { pv.onStart = fn }
func (pv *ProcessView) SetOnDelete(fn func([]pm2.Process))          { pv.onDelete = fn }

// SelectedProcesses returns the processes currently toggled via Space that
// are visible under the current filter and namespace.
func (pv *ProcessView) SelectedProcesses() []pm2.Process {
	if len(pv.selections) == 0 {
		return nil
	}
	var result []pm2.Process
	for _, p := range pv.model.Processes() {
		if pv.selections[p.PM2ID] {
			result = append(result, p)
		}
	}
	return result
}

// actionTargets returns what an action key should operate on: the Space
// selection when one exists, else the cursor row.
func (pv *ProcessView) actionTargets() []pm2.Process {
	if selected := pv.SelectedProcesses(); len(selected) > 0 {
		return selected
	}
	if p, ok := pv.selectedProcess(); ok {
		return []pm2.Process{p}
	}
	return nil
}

// DeselectIDs removes the given pm_ids from the Space selection. Event-loop only.
func (pv *ProcessView) DeselectIDs(ids []int) {
	changed := false
	for _, id := range ids {
		if pv.selections[id] {
			delete(pv.selections, id)
			changed = true
		}
	}
	if !changed {
		return
	}
	pv.refreshFromFilter()
	if pv.onSelectionChange != nil {
		pv.onSelectionChange(pv.SelectedProcesses())
	}
}

// SetFocused highlights or dims the table frame border.
func (pv *ProcessView) SetFocused(on bool) {
	if on {
		pv.tableFrame.SetBorderColor(tcell.ColorAqua)
	} else {
		pv.tableFrame.SetBorderColor(tcell.ColorDarkCyan)
	}
}

// UpdateProcesses updates the table with the given process list.
func (pv *ProcessView) UpdateProcesses(procs []pm2.Process) {
	pv.app.QueueUpdateDraw(func() {
		pv.renderTable(procs)
		pv.statusBar.Update(procs, pv.model.TotalCount(), pv.model.Filter(), pv.model.Namespace())
	})
}

// Refresh re-renders the table from current model state. Event-loop only.
func (pv *ProcessView) Refresh() { pv.refreshFromFilter() }

// ClearSelections deselects all toggled processes and updates the log view.
func (pv *ProcessView) ClearSelections() {
	pv.selections = nil
	pv.refreshFromFilter()
	if pv.onSelectionChange != nil {
		pv.onSelectionChange(nil)
	}
}

// ClearFilter clears the active filter and hides the filter bar.
func (pv *ProcessView) ClearFilter() {
	pv.model.SetFilter("")
	pv.filterBar.SetText("")
	pv.refreshFromFilter()
	pv.stopFilter()
}

// refreshFromFilter re-renders from the current model state. Call it from
// the event loop instead of UpdateProcesses (which would deadlock).
func (pv *ProcessView) refreshFromFilter() {
	filtered := pv.model.Processes()
	pv.renderTable(filtered)
	pv.statusBar.Update(filtered, pv.model.TotalCount(), pv.model.Filter(), pv.model.Namespace())
}

func (pv *ProcessView) renderTable(procs []pm2.Process) {
	// Remember the cursor by pm_id from the previous render.
	if row := pv.table.SelectedDataRow(); row >= 0 && row < len(pv.rowIDs) {
		pv.cursorID = pv.rowIDs[row]
	}

	cols := tableColumns(showNamespaceColumn(procs))
	pv.table.SetColumns(columnsOf(cols))
	pv.table.ClearRows()
	pv.rowIDs = pv.rowIDs[:0]

	title := fmt.Sprintf(" Processes[[white]%d[-]] ", len(procs))
	if ns := pv.model.Namespace(); ns != "" {
		title = fmt.Sprintf(" Processes([aqua]%s[-])[[white]%d[-]] ", tview.Escape(ns), len(procs))
	}
	if n := len(pv.SelectedProcesses()); n > 0 {
		title += fmt.Sprintf("[orange]%d selected[-] ", n)
	}
	pv.tableFrame.SetTitle(title)

	if len(procs) == 0 {
		empty := make([]string, len(cols))
		empty[0] = "[gray]No processes found[-]"
		pv.table.SetRow(0, empty...)
		return
	}

	sortCol, asc := pv.model.SortInfo()
	indicator := -1
	for i, c := range cols {
		if c.hasSort && c.sort == sortCol {
			indicator = i
		}
	}
	pv.table.SetSortIndicator(indicator, asc)

	newRow := -1
	for i, p := range procs {
		cells := make([]string, len(cols))
		for j, c := range cols {
			cells[j] = c.cell(p)
		}
		if pv.selections[p.PM2ID] {
			cells[1] = "[orange::b]✓ " + cells[1] + "[-::-]"
		}
		pv.table.SetRow(i, cells...)
		pv.rowIDs = append(pv.rowIDs, p.PM2ID)
		if p.PM2ID == pv.cursorID {
			newRow = i + 1 // +1 for header
		}
	}

	if newRow > 0 {
		pv.table.Select(newRow, 0)
	} else {
		pv.table.Select(1, 0)
	}
}

// selectedProcess returns the process under the cursor.
func (pv *ProcessView) selectedProcess() (pm2.Process, bool) {
	row := pv.table.SelectedDataRow()
	if row < 0 || row >= len(pv.rowIDs) {
		return pm2.Process{}, false
	}
	return pv.model.ByID(pv.rowIDs[row])
}

// CursorProcess is the exported form of selectedProcess.
func (pv *ProcessView) CursorProcess() (pm2.Process, bool) { return pv.selectedProcess() }

func (pv *ProcessView) setupKeys() {
	each := func(fn func([]pm2.Process)) {
		if targets := pv.actionTargets(); len(targets) > 0 && fn != nil {
			fn(targets)
		}
	}
	one := func(fn func(pm2.Process)) {
		if p, ok := pv.selectedProcess(); ok && fn != nil {
			fn(p)
		}
	}
	sorts := map[rune]model.SortColumn{
		'N': model.SortByName, 'S': model.SortByStatus, 'P': model.SortByPID,
		'C': model.SortByCPU, 'M': model.SortByMem, 'R': model.SortByRestarts,
		'U': model.SortByUptime, 'I': model.SortByID,
	}

	pv.table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyCtrlR:
			each(pv.onReload)
			return nil
		case tcell.KeyEnter:
			one(pv.onViewLogs)
			return nil
		case tcell.KeyRune:
			r := event.Rune()
			if col, ok := sorts[r]; ok {
				pv.model.SetSort(col)
				pv.refreshFromFilter()
				return nil
			}
			switch r {
			case 'j':
				row, col := pv.table.GetSelection()
				if row < pv.table.GetRowCount()-1 {
					pv.table.Select(row+1, col)
				}
			case 'k':
				row, col := pv.table.GetSelection()
				if row > 1 { // skip header
					pv.table.Select(row-1, col)
				}
			case '/':
				pv.startFilter()
			case ' ':
				if p, ok := pv.selectedProcess(); ok {
					pv.toggleSelection(p)
					// Advance like k9s so Space can sweep a range.
					if row, col := pv.table.GetSelection(); row < pv.table.GetRowCount()-1 {
						pv.table.Select(row+1, col)
					}
				}
			case 'u':
				each(pv.onStart)
			case 'r':
				each(pv.onRestart)
			case 's':
				each(pv.onStop)
			case 'd':
				each(pv.onDelete)
			case 'i':
				one(pv.onDescribe)
			case 'y':
				one(pv.onRaw)
			case 'e':
				one(pv.onEdit)
			default:
				return event
			}
			return nil
		}
		return event
	})

	// Handle filter bar keys explicitly via SetInputCapture so they fire
	// reliably regardless of tview's internal done/finish routing.
	pv.filterBar.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEscape:
			pv.ClearFilter()
			return nil
		case tcell.KeyEnter:
			pv.stopFilter()
			return nil
		}
		return event
	})

	pv.filterBar.SetChangedFunc(func(text string) {
		pv.model.SetFilter(text)
		pv.refreshFromFilter()
	})
}

func (pv *ProcessView) toggleSelection(p pm2.Process) {
	if pv.selections == nil {
		pv.selections = make(map[int]bool)
	}
	if pv.selections[p.PM2ID] {
		delete(pv.selections, p.PM2ID)
	} else {
		pv.selections[p.PM2ID] = true
	}
	pv.refreshFromFilter()
	if pv.onSelectionChange != nil {
		pv.onSelectionChange(pv.SelectedProcesses())
	}
}

func (pv *ProcessView) startFilter() {
	if pv.Filtering {
		return
	}
	pv.Filtering = true
	pv.layout.ResizeItem(pv.filterContainer, 3, 0) // border + 1 content row + border
	pv.filterBar.SetText(pv.model.Filter())
	pv.app.SetFocus(pv.filterContainer)
}

func (pv *ProcessView) stopFilter() {
	pv.Filtering = false
	// Keep the bar visible while a filter is active; hide it when cleared.
	if pv.model.Filter() == "" {
		pv.layout.ResizeItem(pv.filterContainer, 0, 0)
	}
	pv.app.SetFocus(pv.table)
}

// procLabel names a process for messages: its name, plus "#id" when other
// instances share the name.
func procLabel(p pm2.Process, all []pm2.Process) string {
	for _, o := range all {
		if o.Name == p.Name && o.PM2ID != p.PM2ID {
			return fmt.Sprintf("%s#%d", p.Name, p.PM2ID)
		}
	}
	return p.Name
}

func statusToColor(status string) string {
	switch status {
	case pm2.StatusOnline:
		return "green"
	case pm2.StatusErrored:
		return "red"
	case pm2.StatusStopped:
		return "gray"
	case pm2.StatusStopping:
		return "yellow"
	case pm2.StatusLaunching:
		return "blue"
	case pm2.StatusWaitingRestart:
		return "orange"
	case pm2.StatusOneLaunch:
		return "gray"
	default:
		return "white"
	}
}

// joinLabels joins process labels for flash messages, truncating long lists.
func joinLabels(labels []string) string {
	if len(labels) > 4 {
		return strings.Join(labels[:4], ", ") + fmt.Sprintf(" +%d", len(labels)-4)
	}
	return strings.Join(labels, ", ")
}
