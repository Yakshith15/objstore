package meta

// Version orders the versions of an object: by Time, then Counter, then Node.
type Version struct {
	Time    int64 // milliseconds
	Counter int64
	Node    string
}

// Clock picks the version of a new write. last is the highest version this node
// has made or received; the result must be higher.
type Clock interface {
	Next(last Version) Version
}

// counterClock numbers versions 1, 2, 3... That is only safe with one node: two
// nodes would both create "3". Step 4 replaces it with the hybrid logical clock.
type counterClock struct{ node string }

func (c counterClock) Next(last Version) Version {
	return Version{Time: last.Time, Counter: last.Counter + 1, Node: c.node}
}
