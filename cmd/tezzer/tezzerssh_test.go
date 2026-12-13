package main

// scripts/tezzer-ssh の引数組み立ての回帰テスト。
// 偽の ssh（PATH 先頭に置く sh スクリプト）と、受け取った引数を NUL 区切りで書き出す
// 偽クライアント（TEZZER_CLIENT）を使い、tezzer-ssh が tezzer に渡す引数を検証する。
// ネットワーク・本物の ssh は不要。
//
// 偽 ssh は -L のローカル側に Unix ソケットを作る必要がある（tezzer-ssh が -S で待つ）。
// 外部ツールに頼らず、このテストバイナリ自身をヘルパーとして呼んで bind させる
// （TestTezzerSSHHelperBindSocket）。
//
// 実行する bash は TEZZER_SSH_TEST_BASH（既定: PATH 上の bash）、スクリプトは
// TEZZER_SSH_TEST_SCRIPT（既定: ../../scripts/tezzer-ssh）で差し替えられる。
// macOS 標準の bash 3.2 での確認は make test-tezzer-ssh-bash32（コンテナで実行）。

import (
	"bytes"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const fakeSSH = `#!/bin/sh
# 偽 ssh: -O check は失敗（ControlMaster なし）、-O exit/cancel は成功、
# -L local:remote があれば local に Unix ソケットを作る、それ以外（リモートでの
# tezzerd 起動確認）はリモートソケットパスを返す。
for a in "$@"; do
	case "$a" in
	check) exit 1 ;;
	exit|cancel) exit 0 ;;
	esac
done
prev=""
for a in "$@"; do
	if [ "$prev" = "-L" ]; then
		TEZZER_SSH_TEST_SOCK="${a%%:*}" exec "$TEZZER_SSH_TEST_HELPER" -test.run='^TestTezzerSSHHelperBindSocket$'
	fi
	prev="$a"
done
echo /nonexistent/remote/tezzer.sock
`

const fakeClient = `#!/bin/sh
for a in "$@"; do printf '%s\000' "$a"; done > "$TEZZER_SSH_TEST_OUT"
`

// TestTezzerSSHHelperBindSocket は偽 ssh から呼ばれるヘルパー。通常のテスト実行では何もしない。
// bind したまま os.Exit するので、ソケットファイルが残る（Close すると unlink される）。
func TestTezzerSSHHelperBindSocket(t *testing.T) {
	path := os.Getenv("TEZZER_SSH_TEST_SOCK")
	if path == "" {
		return
	}
	if _, err := net.Listen("unix", path); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestTezzerSSHArgs(t *testing.T) {
	bash := os.Getenv("TEZZER_SSH_TEST_BASH")
	if bash == "" {
		var err error
		if bash, err = exec.LookPath("bash"); err != nil {
			t.Skip("bash not found")
		}
	}
	script := os.Getenv("TEZZER_SSH_TEST_SCRIPT")
	if script == "" {
		script = filepath.Join("..", "..", "scripts", "tezzer-ssh")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	// Unix ソケットのパス長制限（~104 バイト）に収めるため、t.TempDir ではなく短いパスを使う
	dir, err := os.MkdirTemp("", "tssh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	binDir := filepath.Join(dir, "bin")
	if err := os.Mkdir(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "ssh"), []byte(fakeSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	client := filepath.Join(binDir, "fakeclient")
	if err := os.WriteFile(client, []byte(fakeClient), 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		args []string // tezzer-ssh myserver 以降
		want []string // tezzer に渡るべき引数
	}{
		{"run: login shell", []string{"run"}, nil},
		{"run --: same as no command", []string{"run", "--"}, nil},
		{"run --name: attach-or-create with login shell", []string{"run", "--name", "work"}, []string{"--name", "work"}},
		{"run -- cmd", []string{"run", "--", "zsh"}, []string{"-cmd", "zsh", "--"}},
		{"run --name -- cmd", []string{"run", "--name", "work", "--", "zsh"}, []string{"--name", "work", "-cmd", "zsh", "--"}},
		{"run keeps argument boundaries", []string{"run", "--", "sh", "-c", "echo hello"}, []string{"-cmd", "sh", "--", "-c", "echo hello"}},
		{"run passes options through", []string{"run", "-A", "-L", "8080:localhost:3000", "--name", "agent", "--", "claude", "-p", "a b"},
			[]string{"-A", "-L", "8080:localhost:3000", "--name", "agent", "-cmd", "claude", "--", "-p", "a b"}},
		{"resume --name", []string{"resume", "--name", "work", "-A"}, []string{"-name", "work", "-A"}},
		{"resume: most recent", []string{"resume"}, []string{"-resume"}},
		{"forward", []string{"forward", "--name", "work", "-L", "8080:localhost:3000"}, []string{"-N", "-name", "work", "-L", "8080:localhost:3000"}},
		{"wait", []string{"wait", "--name", "build"}, []string{"-wait", "-name", "build"}},
		{"peek: most recent", []string{"peek"}, []string{"-peek", "-resume"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := filepath.Join(dir, "out")
			os.Remove(out)
			cmd := exec.Command(bash, append([]string{script, "myserver"}, tt.args...)...)
			cmd.Env = append(os.Environ(),
				"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"XDG_RUNTIME_DIR="+dir,
				"TEZZER_CLIENT="+client,
				"TEZZER_SSH_TEST_HELPER="+self,
				"TEZZER_SSH_TEST_OUT="+out,
			)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("tezzer-ssh %s: %v\n%s", strings.Join(tt.args, " "), err, stderr.String())
			}
			raw, err := os.ReadFile(out)
			if err != nil {
				t.Fatalf("client was not run: %v\n%s", err, stderr.String())
			}
			var got []string
			if len(raw) > 0 {
				got = strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("tezzer-ssh %q passed %q to tezzer; want %q", tt.args, got, tt.want)
			}
		})
	}
}
