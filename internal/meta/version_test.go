package meta

import (
	"context"
	"path/filepath"
	"testing"
)

func TestLess(t *testing.T) {
	// Each version is older than the one after it.
	ordered := []Version{
		{Time: 100, Counter: 0, Node: "node-1"},
		{Time: 100, Counter: 0, Node: "node-2"}, // node breaks a full tie
		{Time: 100, Counter: 1, Node: "node-1"}, // counter beats node
		{Time: 100, Counter: 2, Node: "node-1"},
		{Time: 101, Counter: 0, Node: "node-1"}, // time beats counter
	}
	for i, a := range ordered {
		for j, b := range ordered {
			if got, want := a.Less(b), i < j; got != want {
				t.Errorf("%+v.Less(%+v) = %v, want %v", a, b, got, want)
			}
		}
	}
}

func TestHybridClockNext(t *testing.T) {
	last := Version{Time: 100, Counter: 3, Node: "node-1"}
	tests := []struct {
		name string
		now  int64
		want Version
	}{
		{"clock ahead", 105, Version{Time: 105, Counter: 0, Node: "node-2"}},
		{"same millisecond", 100, Version{Time: 100, Counter: 4, Node: "node-2"}},
		{"clock behind", 96, Version{Time: 100, Counter: 4, Node: "node-2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := hybridClock{node: "node-2", now: func() int64 { return tt.now }}
			got := c.Next(last)
			if got != tt.want {
				t.Errorf("Next = %+v, want %+v", got, tt.want)
			}
			if !last.Less(got) {
				t.Errorf("%+v is not newer than %+v", got, last)
			}
		})
	}
}

// The newest write must win even if the clock goes backwards and the server
// restarts in between.
func TestClockGoesBackwardsAcrossRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "meta.db")
	add := func(now int64, contentType string) Object {
		t.Helper()
		db, err := Open(path, "node-1")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		db.clock = hybridClock{node: "node-1", now: func() int64 { return now }}
		if _, err := db.Add(ctx, Object{Bucket: "b", Key: "k", ContentType: contentType}); err != nil {
			t.Fatal(err)
		}
		current, err := db.Current(ctx, "b", "k")
		if err != nil {
			t.Fatal(err)
		}
		return current
	}
	add(100, "first")
	got := add(50, "second")
	if got.ContentType != "second" {
		t.Errorf("current is %q, want the later write", got.ContentType)
	}
	if want := (Version{Time: 100, Counter: 1, Node: "node-1"}); got.Version != want {
		t.Errorf("version = %+v, want %+v", got.Version, want)
	}
}
