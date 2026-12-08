package db

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/hackerank/dopamine-chess/server/internal/testdb"
)

var discard = slog.New(slog.DiscardHandler)

func file(sql string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(sql)} }

// Two migrations where the second only works after the first.
var twoSteps = fstest.MapFS{
	"0002_add_colour.sql": file("ALTER TABLE pieces ADD COLUMN colour text;"),
	"0001_create.sql":     file("CREATE TABLE pieces (id int PRIMARY KEY); INSERT INTO pieces VALUES (1);"),
}

func TestLoadMigrations(t *testing.T) {
	tests := []struct {
		name    string
		fsys    fstest.MapFS
		want    []string
		wantErr bool
	}{
		{name: "ordered by number, not by listing", fsys: twoSteps, want: []string{"0001_create", "0002_add_colour"}},
		{name: "no migrations", fsys: fstest.MapFS{}, want: []string{}},
		{name: "number must have four digits", fsys: fstest.MapFS{"1_init.sql": file("")}, wantErr: true},
		{name: "name must be lower case", fsys: fstest.MapFS{"0001_Init.sql": file("")}, wantErr: true},
		{name: "only .sql files", fsys: fstest.MapFS{"0001_init.txt": file("")}, wantErr: true},
		{name: "version 0 is not allowed", fsys: fstest.MapFS{"0000_init.sql": file("")}, wantErr: true},
		{
			name:    "duplicate number",
			fsys:    fstest.MapFS{"0001_a.sql": file(""), "0001_b.sql": file("")},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := loadMigrations(tt.fsys)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			names := []string{}
			for _, m := range got {
				names = append(names, m.name)
			}
			if !slices.Equal(names, tt.want) {
				t.Errorf("names = %v, want %v", names, tt.want)
			}
		})
	}
}

func TestMigrateAppliesInOrderOnce(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)

	applied, err := Migrate(ctx, pool, twoSteps, discard)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	if want := []string{"0001_create", "0002_add_colour"}; !slices.Equal(applied, want) {
		t.Errorf("first run applied %v, want %v", applied, want)
	}

	applied, err = Migrate(ctx, pool, twoSteps, discard)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(applied) != 0 {
		t.Errorf("second run applied %v, want nothing", applied)
	}

	var versions []int
	rows, _ := pool.Query(ctx, "SELECT version FROM schema_migrations ORDER BY version")
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		versions = append(versions, v)
	}
	if !slices.Equal(versions, []int{1, 2}) {
		t.Errorf("schema_migrations = %v, want [1 2]", versions)
	}
}

func TestMigrateNewFileLaterIsApplied(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	first := fstest.MapFS{"0001_create.sql": twoSteps["0001_create.sql"]}

	if _, err := Migrate(ctx, pool, first, discard); err != nil {
		t.Fatal(err)
	}
	applied, err := Migrate(ctx, pool, twoSteps, discard)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(applied, []string{"0002_add_colour"}) {
		t.Errorf("applied %v, want only the new migration", applied)
	}
}

func TestMigrateFailureRollsBackThatMigration(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	broken := fstest.MapFS{
		"0001_create.sql": twoSteps["0001_create.sql"],
		// The first statement works, the second fails: neither may stay.
		"0002_broken.sql": file("CREATE TABLE half_done (id int); SELECT * FROM no_such_table;"),
	}

	_, err := Migrate(ctx, pool, broken, discard)
	if err == nil {
		t.Fatal("Migrate succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "0002_broken") {
		t.Errorf("error %q should name the failing migration", err)
	}

	var halfDone bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('half_done') IS NOT NULL").Scan(&halfDone); err != nil {
		t.Fatal(err)
	}
	if halfDone {
		t.Error("table half_done exists: the failed migration was not rolled back")
	}
	var recorded int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations WHERE version = 2").Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if recorded != 0 {
		t.Error("the failed migration was recorded as applied")
	}
}

// Two servers starting at once: the advisory lock lets only one migrate; the
// other then finds nothing to do. Without the lock, CREATE TABLE would fail.
func TestMigrateConcurrentRunsApplyOnce(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)

	var wg sync.WaitGroup
	results := make([][]string, 4)
	errs := make([]error, 4)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = Migrate(ctx, pool, twoSteps, discard)
		}()
	}
	wg.Wait()

	total := 0
	for i, err := range errs {
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		total += len(results[i])
	}
	if total != 2 {
		t.Errorf("migrations applied %d times in total across runs, want 2", total)
	}
}
