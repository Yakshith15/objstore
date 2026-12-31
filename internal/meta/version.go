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

// hybridClock makes versions from the computer's time.
type hybridClock struct {
	node string
	now  func() int64 // current time in milliseconds
}

func (c hybridClock) Next(last Version) Version {
	// 1. read the time
	// 2. ahead of last?  use my time, counter 0
	// 3. otherwise:      last's time, counter + 1
	currtime := c.now()
	if currtime > last.Time {
		return Version{Time: currtime, Counter: 0, Node: c.node}
	} else {
		return Version{Time: last.Time, Counter: last.Counter + 1, Node: c.node}
	}
}

// Less reports whether v is older than other.
func (v Version) Less(other Version) bool {
	// compare time, then counter, then node
	if v.Time != other.Time {
		return v.Time < other.Time
	}
	if v.Counter != other.Counter {
		return v.Counter < other.Counter
	}
	return v.Node < other.Node
}
