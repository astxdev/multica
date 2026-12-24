// Which nodes of a flow can start, and which will never run, given the steps
// recorded so far (RF-31). Pure logic, no I/O.
package ext

// Statuses of one step of a run.
const (
	stepRunning   = "running"
	stepWaiting   = "waiting_approval"
	stepCompleted = "completed"
	stepFailed    = "failed"
	stepSkipped   = "skipped"
	stepCancelled = "cancelled"
)

// reachable is the set of nodes with a path from the trigger. Loose nodes of a
// draft are left out so their edges do not hold a join open forever.
func (g FlowGraph) reachable() map[string]bool {
	return g.walk(g.trigger(), func(e FlowEdge) (string, string) { return e.Source, e.Target })
}

// ancestors is the set of nodes that come before id, without id itself.
func (g FlowGraph) ancestors(id string) map[string]bool {
	found := g.walk(id, func(e FlowEdge) (string, string) { return e.Target, e.Source })
	delete(found, id)
	return found
}

// descendants is the set of nodes that come after id, including id.
func (g FlowGraph) descendants(id string) map[string]bool {
	return g.walk(id, func(e FlowEdge) (string, string) { return e.Source, e.Target })
}

// walk collects every node found from start, following each edge in the
// direction that ends returns.
func (g FlowGraph) walk(start string, ends func(FlowEdge) (from, to string)) map[string]bool {
	found := map[string]bool{start: true}
	pending := []string{start}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		for _, e := range g.Edges {
			from, to := ends(e)
			if from == id && !found[to] {
				found[to] = true
				pending = append(pending, to)
			}
		}
	}
	return found
}

// frontier returns the nodes that can start now and the ones that will never
// run. status is the status of each recorded step; branch is the handle each
// completed condition took.
//
// An incoming edge is live when its source completed (through the matching
// handle, for a condition) and dead when the source was skipped or took the
// other handle. A node starts once every incoming edge is decided and at least
// one is live; with all of them dead it is skipped, which may in turn decide
// the nodes after it.
func (g FlowGraph) frontier(status, branch map[string]string) (ready, skipped []string) {
	reachable := g.reachable()
	known := make(map[string]string, len(status))
	for id, s := range status {
		known[id] = s
	}
	for changed := true; changed; {
		changed = false
		ready = ready[:0]
		for _, n := range g.Nodes {
			if !reachable[n.ID] || known[n.ID] != "" {
				continue
			}
			decided, live := true, n.Type == NodeTrigger
			for _, e := range g.Edges {
				if e.Target != n.ID || !reachable[e.Source] {
					continue
				}
				switch known[e.Source] {
				case stepCompleted:
					live = live || g.takes(e, branch)
				case stepSkipped:
				default:
					decided = false
				}
			}
			switch {
			case !decided:
			case live:
				ready = append(ready, n.ID)
			default:
				known[n.ID] = stepSkipped
				skipped = append(skipped, n.ID)
				changed = true
			}
		}
	}
	return ready, skipped
}

// takes reports whether a completed source sends the run through the edge.
func (g FlowGraph) takes(e FlowEdge, branch map[string]string) bool {
	src, ok := g.node(e.Source)
	if !ok {
		return false
	}
	// A node with an error output goes one way or the other; branch says which.
	if branchHandles(src) == nil && !g.catches(e.Source) {
		return true
	}
	return branch[e.Source] == e.Handle
}
