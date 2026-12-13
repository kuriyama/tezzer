package main

// handover.go: 無停止再起動（self re-exec）の tezzerd 側。
// 状態のシリアライズ・復元は internal/session/handover.go、ここは
// 「一時ファイルへの書き出し → fd 継承の準備 → execve」のオーケストレーション。
//
// トリガーは SIGUSR2。exec はプロセス置き換えなので PID・子プロセスの親子関係が
// 維持される（exit code 回収が壊れない）。UDS リスナーは CLOEXEC で exec 時に閉じ、
// 新プロセスの通常起動パス（stale socket 検出 → 再 bind）がそのまま面倒を見る。
// 接続中クライアントの QUIC 接続は一度切れるが、ポートと共有鍵は継承されるため
// クライアントの既存 reconnect 機構で自動復旧する。

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kuriyama/tezzer/internal/session"
)

// selfExecutable は re-exec すべきバイナリのパス。SIGUSR2 時点の cwd / PATH に
// 依存すると意図しないパスへ解決されうる（相対パス起動 + chdir 後など）ため、
// 起動直後（パッケージ初期化時）に一度だけ解決してキャッシュする。
// パス文字列を保持する（inode ではない）ので、同じパスに新バイナリを置いてからの
// SIGUSR2 はアップグレードとして機能する。
var selfExecutable = resolveSelfExecutable()

// performHandover は状態を書き出して自分自身を exec で置き換える。
// 成功時はこの関数から戻らない（プロセスが置き換わる）。失敗時はロック・fd を
// 解放して err を返し、呼び出し元は通常運転を継続できる。
func performHandover(mgr *session.Manager) error {
	exe := selfExecutable

	// 引き継ぎ状態の形式が違うバイナリへ exec すると、新プロセスは復元できないうえ、
	// 継承させた PTY・UDP ソケットの fd が閉じられずに残る（旧セッションのシェルが
	// 見えないまま生き残り、--udp-port では bind に失敗して終了する）。exec する前、
	// 状態を書き出す前（ロックを取る前）に新バイナリの形式を確かめ、違えば中止する。
	if err := checkHandoverCompat(exe, session.HandoverVersion); err != nil {
		return err
	}

	// 状態ファイルは tmpfs（XDG_RUNTIME_DIR）優先。作成後すぐ unlink して fd だけで持つ。
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.CreateTemp(dir, "tezzerd-handover-*")
	if err != nil {
		return fmt.Errorf("create state file: %w", err)
	}
	_ = os.Remove(f.Name())

	// ここから先、成功パスでは全セッションのロックを保持したまま exec する
	// （シリアライズ後に PTY 出力が進んで seq がずれるのを防ぐ world stop）。
	abort, err := mgr.WriteHandover(f)
	if err != nil {
		f.Close()
		return fmt.Errorf("serialize state: %w", err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		abort()
		f.Close()
		return fmt.Errorf("seek state file: %w", err)
	}
	// dup で CLOEXEC を外した継承用 fd を作る（f 自体は CLOEXEC 付きなので exec で閉じる）。
	stateFd, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		abort()
		f.Close()
		return fmt.Errorf("dup state fd: %w", err)
	}

	env := append(os.Environ(), fmt.Sprintf("%s=%d", session.HandoverEnvVar, stateFd))
	log.Printf("handover: exec %s (state fd=%d)", exe, stateFd)
	err = syscall.Exec(exe, os.Args, env)
	// ここに到達するのは exec 失敗時のみ。
	_ = syscall.Close(stateFd)
	f.Close()
	abort()
	return fmt.Errorf("exec %s: %w", exe, err)
}

// resolveSelfExecutable は re-exec すべきバイナリのパスを返す。
// /proc/self/exe（os.Executable）は「起動時の inode」を指すため、ディスク上の
// バイナリが更新されている場合に旧バイナリ（deleted）へ解決されてしまう。
// アップグレード目的の再起動では新バイナリを実行したいので、argv[0] を
// パス解決した結果を優先する。
func resolveSelfExecutable() string {
	arg0 := os.Args[0]
	if strings.Contains(arg0, "/") {
		if abs, err := filepath.Abs(arg0); err == nil {
			return abs
		}
		return arg0
	}
	if p, err := exec.LookPath(arg0); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	// 最終フォールバックはリテラルの /proc/self/exe。os.Executable() の返す
	// パス文字列だと、バイナリが rename で置き換え済みの場合に「... (deleted)」と
	// なって exec に失敗するが、/proc/self/exe そのものはカーネルが旧 inode を
	// 解決するため exec できる（アップグレードにはならないが、handover 自体は
	// 旧バイナリの再実行として完遂できる）。
	return "/proc/self/exe"
}

// handoverCheckTimeout は新バイナリへの -handover-version 問い合わせの上限。
const handoverCheckTimeout = 5 * time.Second

// checkHandoverCompat は exe を -handover-version 付きで実行し、引き継ぎ状態の形式が
// want と一致するかを確かめる。-handover-version を知らない旧版（フラグエラーで終了する）、
// 実行できない、応答が読めない、形式が違う、のいずれも中止理由としてエラーを返す。
// エラー文はそのまま "handover failed, continuing without restart: ..." としてログに出る。
func checkHandoverCompat(exe string, want int) error {
	ctx, cancel := context.WithTimeout(context.Background(), handoverCheckTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "-handover-version").Output()
	if err != nil {
		return fmt.Errorf("%s did not report its handover format (%v); it may predate this check. Restart tezzerd instead (sessions will be lost)", exe, err)
	}
	got, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return fmt.Errorf("%s reported an unreadable handover format %q. Restart tezzerd instead (sessions will be lost)", exe, strings.TrimSpace(string(out)))
	}
	if got != want {
		return fmt.Errorf("%s uses handover format %d, the running tezzerd uses %d. Restart tezzerd instead (sessions will be lost)", exe, got, want)
	}
	return nil
}
