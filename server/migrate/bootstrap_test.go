package main

import (
	"strings"
	"testing"
)

func TestLoadBootstrapAdmin(t *testing.T) {
	const strong = "a-fake-but-long-password"
	tests := []struct {
		name, email, password, wantEmail, wantErr string
	}{
		{name: "unset"},
		{name: "normalized", email: "  Owner@Example.com ", password: strong, wantEmail: "owner@example.com"},
		{name: "email only", email: "owner@example.com", wantErr: "both"},
		{name: "password only", password: strong, wantErr: "both"},
		{name: "display name", email: "Owner <owner@example.com>", password: strong, wantErr: "plain email"},
		{name: "not an email", email: "owner", password: strong, wantErr: "plain email"},
		{name: "short password", email: "owner@example.com", password: "short", wantErr: "12 to 1024"},
		{name: "long password", email: "owner@example.com", password: strings.Repeat("x", 1025), wantErr: "12 to 1024"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{"PATH_BOOTSTRAP_ADMIN_EMAIL": test.email, "PATH_BOOTSTRAP_ADMIN_PASSWORD": test.password}
			admin, err := loadBootstrapAdmin(func(key string) string { return env[key] })
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) || strings.Contains(err.Error(), strong) {
					t.Fatalf("got %v, want redacted error containing %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if test.wantEmail == "" {
				if admin != nil {
					t.Fatal("admin configured without variables")
				}
				return
			}
			if admin == nil || admin.email != test.wantEmail || admin.password != test.password {
				t.Fatalf("got %+v", admin)
			}
		})
	}
}
