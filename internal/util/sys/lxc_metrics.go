package sys

type LXCStats struct {
	Scope       string
	CPU         float64
	CPUs        int
	Uptime      uint64
	Unavailable []string
}
