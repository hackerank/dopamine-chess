package testdb

import (
	"context"
	"testing"
)

func TestConfigForRefusesNonTestDatabases(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{name: "test database", url: "postgres://u:p@127.0.0.1:5434/dopamine_test?sslmode=disable"},
		{name: "dev database", url: "postgres://u:p@127.0.0.1:5434/dopamine?sslmode=disable", wantErr: true},
		{name: "name only contains _test", url: "postgres://u:p@127.0.0.1:5434/dopamine_testing", wantErr: true},
		{name: "no database name", url: "postgres://u:p@127.0.0.1:5434", wantErr: true},
		{name: "not a URL", url: "::::", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := configFor(tt.url)
			if (err != nil) != tt.wantErr {
				t.Errorf("configFor(%q) error = %v, wantErr %v", tt.url, err, tt.wantErr)
			}
		})
	}
}

// Two pools from New must not see each other's tables.
func TestNewGivesEachTestItsOwnSchema(t *testing.T) {
	ctx := context.Background()
	a, b := New(t), New(t)

	if _, err := a.Exec(ctx, "CREATE TABLE widgets (id int)"); err != nil {
		t.Fatalf("create in schema a: %v", err)
	}
	if _, err := b.Exec(ctx, "CREATE TABLE widgets (id int)"); err != nil {
		t.Fatalf("create the same table in schema b should work, got: %v", err)
	}
}
