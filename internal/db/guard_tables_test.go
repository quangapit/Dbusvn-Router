package db

import (
	"database/sql"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestEnsureGuardTables(t *testing.T) {
	raw, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	if err := EnsureGuardTables(raw); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"guard_states", "guard_events"} {
		var got string
		if err := raw.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&got); err != nil {
			t.Fatalf("table %s missing: %v", name, err)
		}
	}
}

func TestGuardTableParityBetweenEngines(t *testing.T) {
	sqliteCols := map[string][]string{}
	for _, tbl := range guardTables {
		cols := make([]string, 0, len(tbl.columns))
		for _, c := range tbl.columns {
			cols = append(cols, strings.ToLower(c[0]))
		}
		sqliteCols[strings.ToLower(tbl.name)] = cols
	}
	pgCols := map[string][]string{}
	for _, tbl := range guardPGTables {
		cols := make([]string, 0, len(tbl.columns))
		for _, c := range tbl.columns {
			cols = append(cols, strings.ToLower(c.name))
		}
		pgCols[strings.ToLower(tbl.name)] = cols
	}
	if len(sqliteCols) != len(pgCols) {
		t.Fatalf("table count differs: sqlite=%d pg=%d", len(sqliteCols), len(pgCols))
	}
	for name, sc := range sqliteCols {
		pc, ok := pgCols[name]
		if !ok {
			t.Fatalf("PG missing table %s", name)
		}
		if strings.Join(sc, ",") != strings.Join(pc, ",") {
			t.Fatalf("columns differ for %s: sqlite=%v pg=%v", name, sc, pc)
		}
	}
}
