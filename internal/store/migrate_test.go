package store

import "testing"

func TestMigrationFilesAreContiguousAndNonEmpty(t *testing.T) {
	if err := ValidateMigrationFiles(); err != nil {
		t.Fatal(err)
	}
}
