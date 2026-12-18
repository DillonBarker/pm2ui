package cmd

import (
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/DillonBarker/pm2ui/internal/config"
	"github.com/DillonBarker/pm2ui/internal/view"
)

var Version = "dev"

// options are the command-line overrides, applied on top of the config file.
type options struct {
	version   bool
	readOnly  bool
	split     bool
	noRPC     bool
	namespace string
	refresh   time.Duration
}

func parseArgs(args []string, stderr io.Writer) (options, error) {
	var o options
	fs := flag.NewFlagSet("pm2ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&o.version, "version", false, "print the version and exit")
	fs.BoolVar(&o.version, "v", false, "print the version and exit (shorthand)")
	fs.BoolVar(&o.readOnly, "readonly", false, "disable every action that changes pm2 state")
	fs.BoolVar(&o.split, "split", false, "show table and logs side by side (layout: split)")
	fs.BoolVar(&o.noRPC, "no-rpc", false, "always poll via `pm2 jlist` instead of the daemon socket")
	fs.StringVar(&o.namespace, "namespace", "", "start scoped to a pm2 namespace")
	fs.StringVar(&o.namespace, "n", "", "start scoped to a pm2 namespace (shorthand)")
	fs.DurationVar(&o.refresh, "refresh", 0, "process list poll interval, e.g. 1s (overrides config)")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: pm2ui [flags]\n\nA k9s-style terminal UI for PM2.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if o.refresh < 0 {
		return o, fmt.Errorf("--refresh must be positive")
	}
	return o, nil
}

// apply layers the flags over the loaded config.
func (o options) apply(cfg config.Config) config.Config {
	if o.readOnly {
		cfg.ReadOnly = true
	}
	if o.split {
		cfg.Split = true
	}
	if o.noRPC {
		cfg.RPC = false
	}
	if o.namespace != "" {
		cfg.Namespace = o.namespace
	}
	if o.refresh > 0 {
		cfg.RefreshInterval = o.refresh
	}
	return cfg
}

// Execute is the entry point for the application.
func Execute() {
	opts, err := parseArgs(os.Args[1:], os.Stderr)
	if err != nil {
		if err == flag.ErrHelp {
			return
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(2)
	}
	if opts.version {
		fmt.Printf("pm2ui %s\n", Version)
		return
	}

	cfg, cfgErr := config.Load()
	cfg = opts.apply(cfg)
	layout := view.NewLayout(cfg, cfgErr, Version)
	if err := layout.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
