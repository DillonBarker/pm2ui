package ui

import "testing"

func TestSparkline(t *testing.T) {
	if got := Sparkline([]float64{0, 50, 100}, 0, 100); got != "▁▅█" {
		t.Errorf("got %q", got)
	}
	if got := Sparkline([]float64{5, 5}, 5, 5); got != "▁▁" {
		t.Errorf("flat series: %q", got)
	}
	if got := Sparkline([]float64{-10, 200}, 0, 100); got != "▁█" {
		t.Errorf("clamping: %q", got)
	}
	if Sparkline(nil, 0, 1) != "" {
		t.Error("empty input should render empty")
	}
}
