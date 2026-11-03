package clientd

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/codemodify/comms-chat-team/clientapi"
)

// A cache made before data-sql kept its schema's version opens, its rows
// kept.
func TestCacheMadeBefore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{cacheSchema, `INSERT INTO meta (key, value) VALUES ('org', '{"name":"Acme"}')`} {
		if _, err := old.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()
	c, err := openCache(path, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	state, err := c.state(context.Background(), clientapi.Connection{})
	if err != nil || !state.Known || state.Org.Name != "Acme" {
		t.Fatalf("the state: %+v %v", state, err)
	}
}
