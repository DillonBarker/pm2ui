package cmd

import (
	"io"
	"testing"
	"time"

	"github.com/DillonBarker/pm2ui/internal/config"
)

func TestParseArgs(t *testing.T) {
	o, err := parseArgs([]string{"--readonly", "-n", "prod", "--refresh", "500ms", "--split", "--no-rpc"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	cfg := o.apply(config.Default())
	if !cfg.ReadOnly || !cfg.Split || cfg.Namespace != "prod" || cfg.RefreshInterval != 500*time.Millisecond || cfg.RPC {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestParseArgs_DefaultsKeepConfig(t *testing.T) {
	o, err := parseArgs(nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	base := config.Default()
	base.ReadOnly = true // from config file
	if got := o.apply(base); got != base {
		t.Errorf("no flags changed config: %+v", got)
	}
}

func TestParseArgs_Errors(t *testing.T) {
	for _, args := range [][]string{{"--bogus"}, {"extra"}, {"--refresh", "-1s"}} {
		if _, err := parseArgs(args, io.Discard); err == nil {
			t.Errorf("parseArgs(%v): expected error", args)
		}
	}
}

func TestParseArgs_Version(t *testing.T) {
	for _, a := range []string{"-v", "--version", "-version"} {
		o, err := parseArgs([]string{a}, io.Discard)
		if err != nil || !o.version {
			t.Errorf("%s: version=%v err=%v", a, o.version, err)
		}
	}
}
