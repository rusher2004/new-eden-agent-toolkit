package cli

// Table names the CLI's commands: each operation's command path and each
// group's help. Build takes one, so tests can build their own without
// touching the real table.
type Table struct {
	// Paths links each operation name to its command path: one or more
	// groups, then the leaf. Build fails for a described operation with no
	// entry here, or when two operations share a path.
	Paths map[string][]string
	// Groups is each group's one-line help, keyed by its path joined with
	// spaces ("loyalty", or "market hub" for a nested group). Build fails for
	// a group in Paths with no entry here.
	Groups map[string]string
}

// DefaultTable returns the CLI's real command table, the only place command
// naming lives. Each call returns fresh maps.
func DefaultTable() Table {
	return Table{
		Paths: map[string][]string{
			"list_character_loyalty_points": {"loyalty", "points"},
			"list_loyalty_store_offers":     {"loyalty", "store-offers"},
		},
		Groups: map[string]string{
			"loyalty": "loyalty point balances and loyalty stores",
		},
	}
}
