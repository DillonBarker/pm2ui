package ui

import "strings"

var sparkBlocks = []rune("▁▂▃▄▅▆▇█")

// Sparkline renders values as block characters scaled between lo and hi.
// When hi <= lo every value renders as the lowest block.
func Sparkline(values []float64, lo, hi float64) string {
	var b strings.Builder
	for _, v := range values {
		i := 0
		if hi > lo {
			f := (v - lo) / (hi - lo)
			i = int(f*float64(len(sparkBlocks)-1) + 0.5)
			i = min(max(i, 0), len(sparkBlocks)-1)
		}
		b.WriteRune(sparkBlocks[i])
	}
	return b.String()
}
