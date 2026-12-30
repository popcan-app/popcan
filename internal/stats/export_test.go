package stats

func KeyNames() (flags, counts, gauges []string) {
	for f := range flagEnd {
		name, _ := f.key()
		flags = append(flags, name)
	}
	for c := range countEnd {
		name, _ := c.key()
		counts = append(counts, name)
	}
	for g := range gaugeEnd {
		name, _ := g.key()
		gauges = append(gauges, name)
	}
	return flags, counts, gauges
}
