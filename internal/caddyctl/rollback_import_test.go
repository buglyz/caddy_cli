package caddyctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportMergeAndForceAndDefaults(t *testing.T) {
	app, _, _ := newTestApp(t, "")
	runOK(t, app, "email", "init@example.com")
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.Paths.Globals, "01-keep.inc"), []byte("auto_https off\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.apply(); err != nil {
		t.Fatal(err)
	}
	runOK(t, app, "add", "keep.example.com", "3000", "--skip-dns-check")
	runOK(t, app, "add", "app.example.com", "3001", "--skip-dns-check")

	source := filepath.Join(app.Paths.Root, "merge.Caddyfile")
	mergeContent := `# top comment dropped
{
    email "merged@example.com"
    servers {
        protocols h1 h2
    }
}
https://app.example.com {
    reverse_proxy 127.0.0.1:4001
}
new.example.com {
    reverse_proxy 127.0.0.1:4002
}
`
	if err := os.WriteFile(source, []byte(mergeContent), 0o600); err != nil {
		t.Fatal(err)
	}
	// 未加 --force 或 --merge 时拒绝覆盖已有站点。
	runErr(t, app, "已有 managed 站点", "import", source)
	runErr(t, app, "未知 import 参数", "import", "--bogus")
	runErr(t, app, "读取导入源", "import", "--force", filepath.Join(app.Paths.Root, "missing.Caddyfile"))

	runOK(t, app, "import", "--merge", source)
	if app.State.Email != "merged@example.com" {
		t.Fatalf("email not updated: %q", app.State.Email)
	}
	if !strings.Contains(readSiteConf(t, app, "app.example.com"), "127.0.0.1:4001") {
		t.Error("merge did not overwrite same-name site with scheme prefix")
	}
	if _, err := os.Stat(filepath.Join(app.Paths.Sites, "app.example.com-1.conf")); !os.IsNotExist(err) {
		t.Error("merge created duplicate app.example.com-1.conf")
	}
	for _, path := range []string{
		filepath.Join(app.Paths.Sites, "keep.example.com.conf"),
		filepath.Join(app.Paths.Sites, "new.example.com.conf"),
		filepath.Join(app.Paths.Globals, "01-keep.inc"),
		filepath.Join(app.Paths.Globals, "00-imported.inc"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected file missing after merge: %s (%v)", path, err)
		}
	}

	// CADDYCTL_IMPORT_FORCE=1 且无路径参数时读取默认 live Caddyfile。
	t.Setenv("CADDYCTL_IMPORT_FORCE", "1")
	liveContent := "live.example.com {\n    reverse_proxy 127.0.0.1:5000\n}\n"
	if err := os.WriteFile(app.Paths.Caddyfile, []byte(liveContent), 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, app, "import")
	if _, err := os.Stat(filepath.Join(app.Paths.Sites, "live.example.com.conf")); err != nil {
		t.Fatalf("default source import failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(app.Paths.Sites, "keep.example.com.conf")); !os.IsNotExist(err) {
		t.Error("forced non-merge import should replace old sites")
	}
}

func TestImportDedupAndInvalidEmail(t *testing.T) {
	app, _, _ := newTestApp(t, "")
	source := filepath.Join(app.Paths.Root, "dup.Caddyfile")
	content := "dup.example.com {\n    reverse_proxy 127.0.0.1:3000\n}\ndup.example.com {\n    reverse_proxy 127.0.0.1:3001\n}\n"
	if err := os.WriteFile(source, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	runOK(t, app, "import", "--force", source)
	if _, err := os.Stat(filepath.Join(app.Paths.Sites, "dup.example.com-1.conf")); err != nil {
		t.Fatalf("non-merge import did not deduplicate differing block: %v", err)
	}

	badEmail := filepath.Join(app.Paths.Root, "bad-email.Caddyfile")
	if err := os.WriteFile(badEmail, []byte("{\n    email bad-email\n}\nx.example.com {\n    respond ok\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runErr(t, app, "导入的全局 email 不合法", "import", "--force", badEmail)
}

func TestAutoImportSkipEmptyAndFailureMarker(t *testing.T) {
	// CADDYCTL_SKIP_AUTO_IMPORT=1 跳过自动导入且保留标记。
	app, _, errOut := newTestApp(t, "")
	t.Setenv("CADDYCTL_SKIP_AUTO_IMPORT", "1")
	if err := os.MkdirAll(filepath.Dir(app.Paths.Caddyfile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.Paths.Caddyfile, []byte("legacy.example.com {\n    respond ok\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.Paths.PendingImport, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, app, "list")
	if _, err := os.Stat(app.Paths.PendingImport); err != nil {
		t.Fatalf("skip flag consumed pending marker: %v", err)
	}

	// 空 live 文件自动清理标记。
	t.Setenv("CADDYCTL_SKIP_AUTO_IMPORT", "0")
	if err := os.WriteFile(app.Paths.Caddyfile, []byte("   \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, app, "list")
	if _, err := os.Stat(app.Paths.PendingImport); !os.IsNotExist(err) {
		t.Fatalf("empty live file did not clear pending marker: %v", err)
	}

	// 导入失败时重命名标记为 .failed。
	if err := os.WriteFile(app.Paths.Caddyfile, []byte("bad.example.com {\n    INVALID\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.Paths.PendingImport, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, app, "list")
	if _, err := os.Stat(app.Paths.PendingImport + ".failed"); err != nil {
		t.Fatalf("failed auto-import did not create .failed marker: %v", err)
	}
	if !strings.Contains(errOut.String(), "首次自动导入失败") {
		t.Errorf("missing auto-import failure warning: %s", errOut.String())
	}
}

func TestSiteAndApplyRollbackOnFailures(t *testing.T) {
	app, _, _ := newTestApp(t, "")
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	failCaddy := filepath.Join(app.Paths.Root, "fail-caddy")
	if err := os.WriteFile(failCaddy, []byte("#!/bin/sh\necho bad >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// commitSite 新增失败时删除新文件。
	app.CaddyBin = failCaddy
	newPath := filepath.Join(app.Paths.Sites, "new.conf")
	if err := app.commitSite(newPath, []byte("new.example.com {\n    respond ok\n}\n")); err == nil || !strings.Contains(err.Error(), "已回滚站点文件") {
		t.Fatalf("commitSite new error mismatch: %v", err)
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Fatalf("failed commitSite kept new file: %v", err)
	}

	// commitSite 覆盖失败时恢复旧内容；.disabled 不触发 apply。
	oldContent := "old.example.com {\n    respond old\n}\n"
	if err := os.WriteFile(newPath, []byte(oldContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.commitSite(newPath, []byte("new content")); err == nil {
		t.Fatal("commitSite overwrite unexpectedly succeeded")
	}
	got, _ := os.ReadFile(newPath)
	if string(got) != oldContent {
		t.Fatalf("commitSite did not restore old file: %q", got)
	}
	disabledPath := newPath + ".disabled"
	if err := app.commitSite(disabledPath, []byte("disabled content")); err != nil {
		t.Fatalf("commitSite .disabled should skip apply: %v", err)
	}
	if err := os.Remove(disabledPath); err != nil {
		t.Fatal(err)
	}

	// removeSiteFile 启用态失败恢复原文件。
	enabled := siteFile{Path: newPath, Data: oldContent, Enabled: true}
	if err := app.removeSiteFile(enabled); err == nil || !strings.Contains(err.Error(), "已回滚删除操作") {
		t.Fatalf("removeSiteFile error mismatch: %v", err)
	}
	got, _ = os.ReadFile(newPath)
	if string(got) != oldContent {
		t.Fatalf("removeSiteFile did not restore deleted file: %q", got)
	}

	// toggleSite 启用/禁用失败时恢复原路径。
	runErr(t, app, "已回滚状态切换", "disable", "old.example.com")
	if _, err := os.Stat(newPath); err != nil {
		t.Fatalf("toggleSite disable did not restore file: %v", err)
	}

	// apply reload 失败恢复 live Caddyfile（存在时恢复旧内容，不存在时删除）。
	app, _, _ = newTestApp(t, "")
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	fakeBin := t.TempDir()
	systemctl := filepath.Join(fakeBin, "systemctl")
	if err := os.WriteFile(systemctl, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin)
	app.NoReload = false
	if err := os.WriteFile(filepath.Join(app.Paths.Sites, "ok.conf"), []byte("ok.example.com {\n    respond ok\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.apply(); err == nil || !strings.Contains(err.Error(), "已恢复 live Caddyfile") {
		t.Fatalf("apply reload error mismatch: %v", err)
	}
	if _, err := os.Stat(app.Paths.Caddyfile); !os.IsNotExist(err) {
		t.Fatalf("apply did not remove newly created live Caddyfile on reload failure: %v", err)
	}
	oldLive := "# previous live\n"
	if err := os.WriteFile(app.Paths.Caddyfile, []byte(oldLive), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.apply(); err == nil {
		t.Fatal("apply with failing reload unexpectedly succeeded")
	}
	liveAfter, _ := os.ReadFile(app.Paths.Caddyfile)
	if string(liveAfter) != oldLive {
		t.Fatalf("apply did not restore previous live Caddyfile: %q", liveAfter)
	}
}
