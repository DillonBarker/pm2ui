package view

import "testing"

func TestParseCommand(t *testing.T) {
	cases := []struct {
		in   string
		want command
		err  bool
	}{
		{in: "q!", want: command{verb: "quit"}},
		{in: "ns", want: command{verb: "ns"}},
		{in: "ns prod", want: command{verb: "ns", arg: "prod"}},
		{in: "pr", want: command{verb: "procs"}},
		{in: "logs", want: command{verb: "logs"}},
		{in: "logs api", want: command{verb: "logs", arg: "api"}},
		{in: "restart all", want: command{verb: "restart", arg: "all"}},
		{in: "reload 3", want: command{verb: "reload", arg: "3"}},
		{in: "del api", want: command{verb: "delete", arg: "api"}},
		{in: "  stop   web ", want: command{verb: "stop", arg: "web"}},
		{in: "scale api 4", want: command{verb: "scale", arg: "api", n: 4}},
		{in: "save", want: command{verb: "save"}},
		{in: "restart", err: true},
		{in: "restart a b", err: true},
		{in: "scale api", err: true},
		{in: "scale api zero", err: true},
		{in: "scale api 0", err: true},
		{in: "flush now", err: true},
		{in: "bogus", err: true},
		{in: "   ", err: true},
	}
	for _, c := range cases {
		got, err := parseCommand(c.in)
		if (err != nil) != c.err {
			t.Errorf("parseCommand(%q) err = %v, want err=%v", c.in, err, c.err)
			continue
		}
		if !c.err && got != c.want {
			t.Errorf("parseCommand(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

func TestCommandMutating(t *testing.T) {
	for verb, want := range map[string]bool{
		"restart": true, "stop": true, "delete": true, "scale": true, "save": true, "flush": true,
		"logs": false, "ns": false, "quit": false, "procs": false, "help": false,
	} {
		if got := (command{verb: verb}).mutating(); got != want {
			t.Errorf("%s mutating = %v, want %v", verb, got, want)
		}
	}
}

func TestCommandCompletion(t *testing.T) {
	cands := commandCandidates([]string{"api", "web"}, []string{"prod"})
	cases := map[string]string{
		"rest":        "art ",
		"restart a":   "ll",
		"restart w":   "eb",
		"ns p":        "rod",
		"logs a":      "pi",
		"scale a":     "pi ",
		"restart web": "",
		"zzz":         "",
	}
	for in, want := range cases {
		if got := cmdHintSuffix(in, cands); got != want {
			t.Errorf("suffix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHistory(t *testing.T) {
	var h history
	h.add("restart api")
	h.add("logs web")
	h.add("logs web") // consecutive duplicate collapsed
	h.reset()

	if s, ok := h.prev(); !ok || s != "logs web" {
		t.Fatalf("prev = %q %v", s, ok)
	}
	if s, ok := h.prev(); !ok || s != "restart api" {
		t.Fatalf("prev = %q %v", s, ok)
	}
	if _, ok := h.prev(); ok {
		t.Fatal("prev past oldest should stop")
	}
	if s := h.next(); s != "logs web" {
		t.Fatalf("next = %q", s)
	}
	if s := h.next(); s != "" {
		t.Fatalf("next past newest = %q, want fresh line", s)
	}
}
