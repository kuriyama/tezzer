package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuriyama/tezzer/internal/session"
)

// fakeTezzerd は -handover-version に script の動作で応える偽バイナリを作る。
func fakeTezzerd(t *testing.T, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tezzerd")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckHandoverCompat(t *testing.T) {
	tests := []struct {
		name    string
		script  string
		wantErr string // 空なら成功を期待
	}{
		{"same format", `echo 1`, ""},
		{"same format with surrounding space", `printf ' 1\n\n'`, ""},
		{"different format", `echo 2`, "uses handover format 2, the running tezzerd uses 1"},
		// -handover-version を知らない旧版: flag パッケージが usage を出して exit 2
		{"older binary without the flag", `echo 'flag provided but not defined: -handover-version' >&2; exit 2`, "did not report its handover format"},
		{"unreadable output", `echo tezzerd 0.3.0`, "unreadable handover format"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkHandoverCompat(fakeTezzerd(t, tt.script), 1)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
			if !strings.Contains(err.Error(), "Restart tezzerd instead") {
				t.Errorf("error should tell what to do instead: %v", err)
			}
		})
	}

	t.Run("missing binary", func(t *testing.T) {
		err := checkHandoverCompat(filepath.Join(t.TempDir(), "nonexistent"), 1)
		if err == nil || !strings.Contains(err.Error(), "did not report its handover format") {
			t.Fatalf("error = %v", err)
		}
	})
}

// TestHandoverVersionFlag は実バイナリの -handover-version が HandoverVersion を出すことを確かめる
// （checkHandoverCompat が読む側と、出す側の形式を揃えておくため）。
func TestHandoverVersionFlag(t *testing.T) {
	if testing.Short() {
		t.Skip("builds tezzerd")
	}
	bin := filepath.Join(t.TempDir(), "tezzerd")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	if err := checkHandoverCompat(bin, session.HandoverVersion); err != nil {
		t.Fatal(err)
	}
}
