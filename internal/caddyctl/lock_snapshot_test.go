package caddyctl

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestWithLockContentionAndSafetyChecks(t *testing.T) {
	app, _, _ := newTestApp(t, "")
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	// 持有锁超过等待阈值时返回超时且不执行回调。
	fd, err := syscall.Open(app.Paths.Lock, syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	holder := os.NewFile(uintptr(fd), app.Paths.Lock)
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = holder.Close()
		t.Fatal(err)
	}
	t.Setenv("CADDYCTL_LOCK_WAIT_SECONDS", "1")
	called := false
	lockErr := app.withLock(func() error {
		called = true
		return nil
	})
	if lockErr == nil || !strings.Contains(lockErr.Error(), "获取全局操作锁超时（1s）") || called {
		_ = holder.Close()
		t.Fatalf("expected lock timeout without calling fn, err=%v called=%v", lockErr, called)
	}

	// 锁在超时前释放时可以顺利拿到锁并执行回调。
	go func() {
		time.Sleep(200 * time.Millisecond)
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		_ = holder.Close()
	}()
	if err := app.withLock(func() error {
		called = true
		return nil
	}); err != nil || !called {
		t.Fatalf("expected lock acquisition after release, err=%v called=%v", err, called)
	}

	// 组/其他可写锁目录必须被拒绝。
	lockDir := filepath.Dir(app.Paths.Lock)
	if err := os.Chmod(lockDir, 0o775); err != nil {
		t.Fatal(err)
	}
	if err := app.withLock(func() error { return nil }); err == nil || !strings.Contains(err.Error(), "锁目录不安全") {
		t.Fatalf("writable lock dir was not rejected: %v", err)
	}
	if err := os.Chmod(lockDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 符号链接锁文件必须被拒绝（O_NOFOLLOW）。
	victim := filepath.Join(app.Paths.Root, "victim")
	if err := os.WriteFile(victim, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(app.Paths.Lock)
	if err := os.Symlink(victim, app.Paths.Lock); err != nil {
		t.Fatal(err)
	}
	if err := app.withLock(func() error { return nil }); err == nil || !strings.Contains(err.Error(), "打开操作锁") {
		t.Fatalf("symlinked lock file was not rejected: %v", err)
	}

	// 符号链接锁目录必须被拒绝。
	app2, _, _ := newTestApp(t, "")
	realDir := filepath.Join(app2.Paths.Root, "real-lock-dir")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Dir(app2.Paths.Lock)
	if err := os.MkdirAll(filepath.Dir(linkDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	if err := app2.withLock(func() error { return nil }); err == nil || !strings.Contains(err.Error(), "锁目录不安全") {
		t.Fatalf("symlinked lock dir was not rejected: %v", err)
	}
}

func TestSnapshotPruneAndListBoundaries(t *testing.T) {
	app, out, _ := newTestApp(t, "")
	if err := app.listSnapshots(""); err != nil || !strings.Contains(out.String(), "暂无回滚快照") {
		t.Fatalf("missing snapshot dir output mismatch: out=%q err=%v", out.String(), err)
	}
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := app.listSnapshots(""); err != nil || !strings.Contains(out.String(), "暂无回滚快照") {
		t.Fatalf("empty snapshot dir output mismatch: out=%q err=%v", out.String(), err)
	}
	if _, err := app.snapshotPath("latest"); err == nil || !strings.Contains(err.Error(), "没有可回滚的快照") {
		t.Fatalf("empty latest snapshot error mismatch: %v", err)
	}
	for _, bad := range []string{"../evil", "a/b"} {
		if _, err := app.snapshotPath(bad); err == nil || !strings.Contains(err.Error(), "快照ID格式不合法") {
			t.Errorf("snapshotPath(%q) error mismatch: %v", bad, err)
		}
	}

	// 创建 33 份快照后应自动裁剪为 30 份并删除最旧的 3 份。
	var created []string
	for i := 0; i < 33; i++ {
		path, err := app.createSnapshot(fmt.Sprintf("act-%02d", i))
		if err != nil {
			t.Fatal(err)
		}
		created = append(created, filepath.Base(path))
	}
	entries, err := os.ReadDir(app.Paths.Snapshots)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != defaultSnapshotKeep {
		t.Fatalf("expected %d snapshots after prune, got %d", defaultSnapshotKeep, len(entries))
	}
	for _, removed := range created[:3] {
		if _, err := os.Stat(filepath.Join(app.Paths.Snapshots, removed)); !os.IsNotExist(err) {
			t.Errorf("oldest snapshot %s should have been pruned", removed)
		}
	}
	// 隐藏目录不应出现在列表输出中。
	if err := os.MkdirAll(filepath.Join(app.Paths.Snapshots, ".partial-hidden"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 默认上限 20。
	out.Reset()
	if err := app.listSnapshots(""); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 21 || !strings.Contains(lines[0], "快照ID") || strings.Contains(out.String(), ".partial-hidden") {
		t.Fatalf("default listSnapshots expected header+20 rows, got %d lines:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[1], created[32]) {
		t.Errorf("listSnapshots should be newest first: first row=%q want %q", lines[1], created[32])
	}

	// 数字上限与 all / 0。
	out.Reset()
	if err := app.listSnapshots("2"); err != nil {
		t.Fatal(err)
	}
	if got := len(strings.Split(strings.TrimSpace(out.String()), "\n")); got != 3 {
		t.Errorf("listSnapshots(2) expected 3 lines, got %d", got)
	}
	for _, all := range []string{"all", "0"} {
		out.Reset()
		if err := app.listSnapshots(all); err != nil {
			t.Fatal(err)
		}
		if got := len(strings.Split(strings.TrimSpace(out.String()), "\n")); got != 31 {
			t.Errorf("listSnapshots(%q) expected 31 lines, got %d", all, got)
		}
	}
	for _, bad := range []string{"-1", "abc"} {
		if err := app.listSnapshots(bad); err == nil || !strings.Contains(err.Error(), "整数或 all") {
			t.Errorf("listSnapshots(%q) error mismatch: %v", bad, err)
		}
	}
}

func TestValidateSnapshotManifestAndUndoGuardRollback(t *testing.T) {
	app, out, _ := newTestApp(t, "")
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := app.validateSnapshot(filepath.Join(app.Paths.Root, "outside")); err == nil || !strings.Contains(err.Error(), "快照路径不合法") {
		t.Fatalf("outside snapshot path not rejected: %v", err)
	}

	// 非法 FORMAT 与非法的 STATE_PRESENT。
	snap, err := app.createSnapshot("check")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snap, "manifest"), []byte("FORMAT=2\nSTATE_PRESENT=0\nCADDYFILE_PRESENT=0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.validateSnapshot(snap); err == nil || !strings.Contains(err.Error(), "manifest 不合法") {
		t.Fatalf("invalid FORMAT not rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(snap, "manifest"), []byte("FORMAT=1\nSTATE_PRESENT=2\nCADDYFILE_PRESENT=0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.validateSnapshot(snap); err == nil || !strings.Contains(err.Error(), "manifest 字段不合法") {
		t.Fatalf("invalid STATE_PRESENT not rejected: %v", err)
	}

	// 旧版快照缺 state.conf 时拒绝恢复。
	legacySnap, err := app.createSnapshot("legacy-bad")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(legacySnap, "manifest"))
	_ = os.Remove(filepath.Join(legacySnap, "state.conf"))
	if err := app.validateSnapshot(legacySnap); err == nil {
		t.Fatal("legacy snapshot without state.conf was accepted")
	}

	// undo 目标快照触发 apply 失败时：通过保护快照恢复回滚前文件与状态，且保留目标快照。
	app2, out2, _ := newTestApp(t, "")
	if err := app2.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	badSite := filepath.Join(app2.Paths.Sites, "bad.example.com.conf")
	if err := os.WriteFile(badSite, []byte("bad.example.com {\n    INVALID\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	badSnap, err := app2.createSnapshot("bad-target")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(badSite)
	runOK(t, app2, "email", "stay@example.com")
	runOK(t, app2, "add", "good.example.com", "3000", "--skip-dns-check")

	runErr(t, app2, "已恢复回滚前状态", "undo", filepath.Base(badSnap))
	if _, err := os.Stat(filepath.Join(app2.Paths.Sites, "good.example.com.conf")); err != nil {
		t.Fatalf("undo guard did not restore good site: %v", err)
	}
	if app2.State.Email != "stay@example.com" {
		t.Fatalf("undo guard did not restore email: %q", app2.State.Email)
	}
	if _, err := os.Stat(badSnap); err != nil {
		t.Fatalf("failed undo should preserve target snapshot: %v", err)
	}
	// 成功的显式 ID undo 应清理目标快照并打印提示。
	_ = os.RemoveAll(badSnap)
	runOK(t, app2, "add", "second.example.com", "3001", "--skip-dns-check")
	out2.Reset()
	runOK(t, app2, "undo", "latest")
	if !strings.Contains(out2.String(), "已回滚到快照:") {
		t.Fatalf("undo success output missing anchor: %s", out2.String())
	}
	_ = out
}

func TestRollbackRestoreItemsRestoresCommittedOnly(t *testing.T) {
	dir := t.TempDir()
	dest1 := filepath.Join(dir, "d1")
	old1 := filepath.Join(dir, "old1")
	if err := os.WriteFile(dest1, []byte("new1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old1, []byte("old1"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest2 := filepath.Join(dir, "d2")
	if err := os.WriteFile(dest2, []byte("new2"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest3 := filepath.Join(dir, "d3")
	if err := os.WriteFile(dest3, []byte("keep3"), 0o644); err != nil {
		t.Fatal(err)
	}
	items := []*restoreItem{
		{destination: dest1, old: old1, hadOld: true, committed: true},
		{destination: dest2, hadOld: false, committed: true},
		{destination: dest3, committed: false},
	}
	if err := rollbackRestoreItems(items); err != nil {
		t.Fatalf("rollbackRestoreItems: %v", err)
	}
	if got, _ := os.ReadFile(dest1); string(got) != "old1" {
		t.Errorf("dest1 = %q, want old1", got)
	}
	if _, err := os.Stat(dest2); !os.IsNotExist(err) {
		t.Errorf("dest2 should have been removed: %v", err)
	}
	if got, _ := os.ReadFile(dest3); string(got) != "keep3" {
		t.Errorf("uncommitted dest3 changed: %q", got)
	}
}
