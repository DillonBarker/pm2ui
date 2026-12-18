package view

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/DillonBarker/pm2ui/internal/model"
	"github.com/DillonBarker/pm2ui/internal/pm2"
	"github.com/DillonBarker/pm2ui/internal/ui"
)

// newDescribeView renders full details for a process, k9s `describe` style.
// The view's text is refreshed on every watcher poll while open.
func newDescribeView(p pm2.Process, hist []model.Sample) *tview.TextView {
	tv := tview.NewTextView()
	tv.SetDynamicColors(true)
	tv.SetBackgroundColor(tcell.ColorDefault)
	tv.SetTextColor(tcell.ColorDefault)
	tv.SetBorderPadding(1, 1, 2, 2)
	tv.SetBorder(true)
	tv.SetBorderColor(tcell.ColorAqua)
	tv.SetTitle(fmt.Sprintf(" Describe — %s ", p.Name))
	tv.SetTitleColor(tcell.ColorAqua)
	tv.SetText(describeText(p, hist))
	return tv
}

// describeText builds the describe page body for a process.
func describeText(p pm2.Process, hist []model.Sample) string {
	env := p.PM2Env

	created := "-"
	if env.CreatedAt > 0 {
		created = time.UnixMilli(env.CreatedAt).Format("2006-01-02 15:04:05")
	}

	restarts := fmt.Sprintf("%d", env.RestartTime)
	if env.UnstableRestarts > 0 {
		restarts += fmt.Sprintf(" ([red]%d unstable[-])", env.UnstableRestarts)
	}

	autorestart := "off"
	if env.Autorestart {
		autorestart = "on"
	}

	esc := tview.Escape // user-controlled strings must not read as color tags
	rows := []struct {
		label string
		value string
	}{
		{"Name", esc(p.Name)},
		{"Namespace", orDash(esc(env.Namespace))},
		{"Status", fmt.Sprintf("[%s]%s[-]", statusToColor(env.Status), env.Status)},
		{"PID", fmt.Sprintf("%d", p.PID)},
		{"PM2 ID", fmt.Sprintf("%d", p.PM2ID)},
		{"Exec Mode", orDash(env.ExecMode)},
		{"Instances", instancesLabel(env.Instances)},
		{"Interpreter", orDash(esc(env.ExecInterpreter))},
		{"Node Version", orDash(esc(env.NodeVersion))},
		{"App Version", orDash(esc(env.Version))},
		{"Script", orDash(esc(env.PMExecPath))},
		{"CWD", orDash(esc(env.PMCwd))},
		{"Out Log", orDash(esc(env.PMOutLogPath))},
		{"Err Log", orDash(esc(env.PMErrLogPath))},
		{"Uptime", p.FormatUptime()},
		{"Created", created},
		{"Restarts", restarts},
		{"Autorestart", autorestart},
		{"Exit Code", exitCode(env.ExitCode)},
		{"CPU", fmt.Sprintf("%.1f%%", p.Monit.CPU)},
		{"Memory", p.FormatMemory()},
	}

	var b strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&b, "[yellow]%-14s[-] %s\n", r.label, r.value)
	}
	b.WriteString(trendText(hist))
	b.WriteString("\n[gray]Live — refreshes with each poll. y shows the raw pm2 entry (incl. env). Esc or i closes.[-]")
	return b.String()
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// instancesLabel renders pm2_env.instances, which is a number or "max".
func instancesLabel(v any) string {
	switch n := v.(type) {
	case nil:
		return "-"
	case float64:
		return fmt.Sprintf("%d", int(n))
	default:
		return tview.Escape(fmt.Sprint(n))
	}
}

func exitCode(c *int) string {
	if c == nil {
		return "-"
	}
	if *c != 0 {
		return fmt.Sprintf("[red]%d[-]", *c)
	}
	return "0"
}

// trendText renders CPU and memory sparklines over the recent polls
// (k9s "pulses" for one process). Empty until there are two samples.
func trendText(hist []model.Sample) string {
	if len(hist) < 2 {
		return ""
	}
	cpus := make([]float64, len(hist))
	mems := make([]float64, len(hist))
	var peakCPU float64
	lo, hi := hist[0].Mem, hist[0].Mem
	for i, s := range hist {
		cpus[i], mems[i] = s.CPU, float64(s.Mem)
		peakCPU = max(peakCPU, s.CPU)
		lo, hi = min(lo, s.Mem), max(hi, s.Mem)
	}
	memStr := func(v int64) string { return (&pm2.Process{Monit: pm2.Monit{Memory: v}}).FormatMemory() }
	last := hist[len(hist)-1]
	var b strings.Builder
	fmt.Fprintf(&b, "\n[yellow]%-14s[-] [aqua]%s[-]  now %.1f%%, peak %.1f%%\n", "CPU trend",
		ui.Sparkline(cpus, 0, max(peakCPU, 1)), last.CPU, peakCPU)
	fmt.Fprintf(&b, "[yellow]%-14s[-] [aqua]%s[-]  now %s, range %s–%s\n", "MEM trend",
		ui.Sparkline(mems, float64(lo), float64(hi)), memStr(last.Mem), memStr(lo), memStr(hi))
	fmt.Fprintf(&b, "[gray]%-14s last %d polls[-]\n", "", len(hist))
	return b.String()
}
