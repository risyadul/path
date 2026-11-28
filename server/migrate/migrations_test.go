package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadMigrations(t *testing.T) {
	tests := []struct {
		name    string
		files   []string
		want    string
		wantErr string
	}{
		{"sorted files", []string{"0002_second.sql", "README.md", "0001_first.sql"}, "0001_first.sql,0002_second.sql", ""},
		{"missing first", []string{"0002_second.sql"}, "", "expected migration version 0001"},
		{"numbering gap", []string{"0001_first.sql", "0003_third.sql"}, "", "expected migration version 0002"},
		{"duplicate version", []string{"0001_first.sql", "0001_other.sql"}, "", "expected migration version 0002"},
		{"invalid name", []string{"1_first.sql"}, "", "invalid migration filename"},
		{"no files", []string{"README.md"}, "", "no migrations found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range tt.files {
				if err := os.WriteFile(filepath.Join(dir, file), []byte("SELECT 1;\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := loadMigrations(dir)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got %v, want error containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for i, m := range got {
				if m.version != i+1 {
					t.Fatalf("migration %s has version %d", m.name, m.version)
				}
				names = append(names, m.name)
			}
			if strings.Join(names, ",") != tt.want {
				t.Fatalf("got %v, want %s", names, tt.want)
			}
		})
	}
}

func TestSplitStatements(t *testing.T) {
	tests := []struct {
		sql  string
		want []string
	}{
		{"SELECT ';', '-- path:statement';\n\n-- path:statement\nSELECT 2;\n", []string{"SELECT ';', '-- path:statement';", "SELECT 2;"}},
		{"SELECT 1;\r\n  -- path:statement\r\nSELECT 2;", []string{"SELECT 1;", "SELECT 2;"}},
		{"SELECT 1;", []string{"SELECT 1;"}},
		{"-- path:statement\nSELECT 2;", nil},
		{"SELECT 1;\n-- path:statement\n-- path:statement\nSELECT 2;", nil},
		{"SELECT 1;\n-- path:statement\n", nil},
	}
	for i, tt := range tests {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			got, err := splitStatements(tt.sql)
			if (err != nil) != (tt.want == nil) || !slices.Equal(got, tt.want) {
				t.Fatalf("got %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

func TestMigrationChecksum(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "0001_first.sql")
	write := func(s string) migration {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		migrations, err := loadMigrations(dir)
		if err != nil {
			t.Fatal(err)
		}
		return migrations[0]
	}
	original := write("SELECT 1;\n")
	const wantHash = "b4e0497804e46e0a0b0b8c31975b062152d551bac49c3c2e80932567b4085dcd"
	if original.sha256 != wantHash {
		t.Fatalf("got hash %s, want %s", original.sha256, wantHash)
	}
	if err := checkChecksum(original, original.sha256); err != nil {
		t.Fatal(err)
	}
	edited := write("SELECT 1;\r\n")
	if err := checkChecksum(edited, original.sha256); err == nil || !strings.Contains(err.Error(), "0001_first.sql SHA-256 mismatch") {
		t.Fatalf("got %v, want checksum mismatch", err)
	}
	if err := checkChecksum(original, ""); err == nil || !strings.Contains(err.Error(), "no recorded SHA-256") {
		t.Fatalf("got %v, want missing checksum error", err)
	}
}

func TestCheckLedgerVersion(t *testing.T) {
	files := []migration{{version: 1}, {version: 2}}
	for _, highest := range []int64{0, 1, 2} {
		if err := checkLedgerVersion(files, highest); err != nil {
			t.Fatalf("applied version %d: %v", highest, err)
		}
	}
	if err := checkLedgerVersion(files, 3); err == nil || !strings.Contains(err.Error(), "applied version 0003 exceeds highest file version 0002") {
		t.Fatalf("got %v, want ledger-ahead error", err)
	}
}
