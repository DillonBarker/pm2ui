package view

import (
	"strings"
	"testing"

	"github.com/DillonBarker/pm2ui/internal/pm2"
)

func nsProc(id int, name, ns string) pm2.Process {
	p := pm2.Process{Name: name, PM2ID: id}
	p.PM2Env.Namespace = ns
	return p
}

func TestTableColumnsNamespaceOnlyWhenMixed(t *testing.T) {
	same := []pm2.Process{nsProc(0, "a", "default"), nsProc(1, "b", "default")}
	mixed := []pm2.Process{nsProc(0, "a", "default"), nsProc(1, "b", "jobs")}
	if showNamespaceColumn(same) || showNamespaceColumn(nil) {
		t.Error("NAMESPACE column shown for a single namespace")
	}
	if !showNamespaceColumn(mixed) {
		t.Error("NAMESPACE column hidden for mixed namespaces")
	}
	titles := func(cols []procColumn) (out []string) {
		for _, c := range cols {
			out = append(out, c.Title)
		}
		return
	}
	if got := titles(tableColumns(true)); got[2] != "NAMESPACE" || got[0] != "ID" || got[3] != "MODE" {
		t.Errorf("columns = %v", got)
	}
	if len(tableColumns(true)) != len(tableColumns(false))+1 {
		t.Error("namespace column should add exactly one column")
	}
}

func TestProcLabel(t *testing.T) {
	all := []pm2.Process{nsProc(0, "web", ""), nsProc(1, "api", ""), nsProc(2, "api", "")}
	if got := procLabel(all[0], all); got != "web" {
		t.Errorf("unique name label = %q", got)
	}
	if got := procLabel(all[2], all); got != "api#2" {
		t.Errorf("cluster label = %q, want api#2", got)
	}
}

func TestMatchTarget(t *testing.T) {
	all := []pm2.Process{nsProc(0, "web", ""), nsProc(1, "api", ""), nsProc(2, "api", "")}
	if got := matchTarget(all, "api"); len(got) != 2 {
		t.Errorf("name matched %d, want 2", len(got))
	}
	if got := matchTarget(all, "2"); len(got) != 1 || got[0].PM2ID != 2 {
		t.Errorf("id match = %+v", got)
	}
	if got := matchTarget(all, "nope"); len(got) != 0 {
		t.Errorf("unknown matched %d", len(got))
	}
}

func TestContextLine(t *testing.T) {
	got := contextLine("box", "6.0.8", "dev", 12.5, "1.2 GB", true)
	for _, want := range []string{"box", "6.0.8", "12.5%", "1.2 GB", "READ-ONLY"} {
		if !contains(got, want) {
			t.Errorf("context line missing %q: %s", want, got)
		}
	}
	if contains(contextLine("box", "", "dev", 0, "0 B", false), "READ-ONLY") {
		t.Error("READ-ONLY shown when not read-only")
	}
}

func contains(s, sub string) bool {
	return strings.Contains(s, sub)
}
