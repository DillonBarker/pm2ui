package pm2

import "strconv"

// LogSource is one pair of log files to tail, labelled for display.
type LogSource struct {
	Label   string
	OutPath string
	ErrPath string
}

// LogSources maps processes to the log files to tail, deduplicated.
//
// A name that appears once is labelled by its name. Cluster instances (or
// duplicate fork processes) share a name: if they write to the same files
// (merge_logs) they become one source labelled by the name; otherwise each
// gets "name#pm_id" so their lines stay distinguishable and no tailer is
// lost. labels maps every pm_id to the label of the source carrying its logs.
func LogSources(procs []Process) (sources []LogSource, labels map[int]string) {
	labels = make(map[int]string, len(procs))
	byName := make(map[string][]Process)
	var order []string
	for _, p := range procs {
		if _, ok := byName[p.Name]; !ok {
			order = append(order, p.Name)
		}
		byName[p.Name] = append(byName[p.Name], p)
	}

	for _, name := range order {
		group := byName[name]
		type paths struct{ out, err string }
		distinct := map[paths]string{} // paths -> label already emitted
		var pathOrder []paths
		for _, p := range group {
			k := paths{p.PM2Env.PMOutLogPath, p.PM2Env.PMErrLogPath}
			if _, ok := distinct[k]; !ok {
				distinct[k] = ""
				pathOrder = append(pathOrder, k)
			}
		}
		shared := len(pathOrder) == 1
		for _, p := range group {
			k := paths{p.PM2Env.PMOutLogPath, p.PM2Env.PMErrLogPath}
			if lbl := distinct[k]; lbl != "" {
				labels[p.PM2ID] = lbl
				continue
			}
			lbl := name
			if !shared {
				lbl = name + "#" + strconv.Itoa(p.PM2ID)
			}
			distinct[k] = lbl
			labels[p.PM2ID] = lbl
			sources = append(sources, LogSource{Label: lbl, OutPath: k.out, ErrPath: k.err})
		}
	}
	return sources, labels
}
