// SPDX-License-Identifier: MPL-2.0
package upgrade

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRestartArgs(t *testing.T) {
	const cfg = "/test dir/config.yaml"
	for _, local := range []bool{false, true} {
		want := []string{"-config=" + cfg}
		if local {
			want = append(want, "-loopback")
		}
		if got := restartArgs(cfg, local); !slices.Equal(got, want) {
			t.Fatalf("unexpected restart args: %v", got)
		}
	}
}

func TestInstallFailurePreservesProgram(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "tv-shuttle")
	if err := os.WriteFile(current, []byte("previous"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := installProgram(filepath.Join(dir, "missing"), current); err == nil {
		t.Fatal("expected install error")
	}
	if data, err := os.ReadFile(current); err != nil || string(data) != "previous" {
		t.Fatal("lost previous program")
	}
	incoming := filepath.Join(dir, "incoming")
	if err := os.WriteFile(incoming, []byte("next"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := installProgram(incoming, current); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(current); err != nil || string(data) != "next" {
		t.Fatal("new program missing")
	}
}
