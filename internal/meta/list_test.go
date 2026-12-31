package meta

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

func TestList(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "meta.db"))
	for _, key := range []string{"cat/2.jpg", "cat/1.jpg", "cab", "cau", "dog.jpg", "gone", "100%", "100x", "é", "\U0010ffff"} {
		add(t, db, Object{Bucket: "photos", Key: key, Hash: [32]byte{1}, Size: 1})
	}
	add(t, db, Object{Bucket: "photos", Key: "cat/1.jpg", Hash: [32]byte{2}, Size: 2}) // a newer version
	add(t, db, Object{Bucket: "photos", Key: "gone", Deleted: true})
	add(t, db, Object{Bucket: "other", Key: "cat/3.jpg", Hash: [32]byte{1}})

	tests := []struct {
		name, prefix, after string
		limit               int
		want                []string
	}{
		{"everything", "", "", 100, []string{"100%", "100x", "cab", "cat/1.jpg", "cat/2.jpg", "cau", "dog.jpg", "é", "\U0010ffff"}},
		{"prefix", "cat", "", 100, []string{"cat/1.jpg", "cat/2.jpg"}},
		{"prefix is plain text, not a pattern", "100%", "", 100, []string{"100%"}},
		{"first page", "", "", 2, []string{"100%", "100x"}},
		{"next page", "", "100x", 2, []string{"cab", "cat/1.jpg"}},
		{"prefix and after", "cat", "cat/1.jpg", 100, []string{"cat/2.jpg"}},
		{"after is before the prefix", "cat", "a", 100, []string{"cat/1.jpg", "cat/2.jpg"}},
		{"highest character", "\U0010ffff", "", 100, []string{"\U0010ffff"}},
		{"nothing", "zebra", "", 100, nil},
	}
	for _, tt := range tests {
		got, err := db.List(context.Background(), "photos", tt.prefix, tt.after, tt.limit)
		if err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, o := range got {
			keys = append(keys, o.Key)
			if o.Key == "cat/1.jpg" && o.Size != 2 {
				t.Errorf("%s: listed an old version: %+v", tt.name, o)
			}
		}
		if !slices.Equal(keys, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, keys, tt.want)
		}
	}
}
