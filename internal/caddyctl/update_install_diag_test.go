package caddyctl

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUpdateBinaryMissingEntryAsteriskAndSelfCheckFailure(t *testing.T) {
	asset := "caddyctl-linux-" + runtime.GOARCH
	validBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	validBytes, err := os.ReadFile(validBin)
	if err != nil {
		t.Fatal(err)
	}
	validSum := sha256.Sum256(validBytes)
	badBin := []byte("#!/bin/sh\nexit 1\n")
	badSum := sha256.Sum256(badBin)

	mode := "missing"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch filepath.Base(r.URL.Path) {
		case asset:
			if mode == "selfcheck" {
				_, _ = w.Write(badBin)
				return
			}
			_, _ = w.Write(validBytes)
		case "caddyctl-checksums.txt":
			switch mode {
			case "missing":
				_, _ = fmt.Fprintf(w, "%x  other-asset\n", validSum)
			case "asterisk":
				_, _ = fmt.Fprintf(w, "%x *%s\n", validSum, asset)
			case "selfcheck":
				_, _ = fmt.Fprintf(w, "%x  %s\n", badSum, asset)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("CADDYCTL_GO_RELEASE_BASE_URL", server.URL)

	dest := filepath.Join(t.TempDir(), "caddyctl")
	orig := []byte("original-binary")
	if err := os.WriteFile(dest, orig, 0o755); err != nil {
		t.Fatal(err)
	}

	// 缺少校验条目时不替换原文件。
	if err := updateBinary(dest, "latest"); err == nil || !strings.Contains(err.Error(), "校验文件缺少条目") {
		t.Fatalf("missing checksum entry error mismatch: %v", err)
	}
	if after, _ := os.ReadFile(dest); string(after) != string(orig) {
		t.Fatal("destination changed when checksum entry missing")
	}

	// 新二进制 --help 自检失败时不替换原文件且不创建 .bak。
	mode = "selfcheck"
	if err := updateBinary(dest, "latest"); err == nil || !strings.Contains(err.Error(), "新二进制自检失败") {
		t.Fatalf("self-check failure error mismatch: %v", err)
	}
	if after, _ := os.ReadFile(dest); string(after) != string(orig) {
		t.Fatal("destination changed on self-check failure")
	}
	if _, err := os.Stat(dest + ".bak"); !os.IsNotExist(err) {
		t.Fatal(".bak should not be created on self-check failure")
	}

	// 兼容 sha256sum 二进制星号格式 (*asset)。
	mode = "asterisk"
	if err := updateBinary(dest, "latest"); err != nil {
		t.Fatalf("asterisk checksum format failed: %v", err)
	}
	if got, _ := os.ReadFile(dest + ".bak"); string(got) != string(orig) {
		t.Fatal("backup missing after successful asterisk update")
	}

	// downloadReleaseFile 超限与 HTTP 错误。
	limitServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/404" {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, "0123456789")
	}))
	defer limitServer.Close()
	if _, err := downloadReleaseFile(limitServer.URL+"/big", 5); err == nil || !strings.Contains(err.Error(), "超过 5 字节限制") {
		t.Fatalf("download size limit error mismatch: %v", err)
	}
	if _, err := downloadReleaseFile(limitServer.URL+"/404", 10); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("download 404 error mismatch: %v", err)
	}

	// updateOptions / updateBinary / updateCaddyBinary 参数与隔离模式校验。
	t.Setenv("CADDYCTL_GO_VERSION", "v1.2.3")
	if opts, err := parseUpdateOptions(nil); err != nil || opts.version != "v1.2.3" {
		t.Fatalf("CADDYCTL_GO_VERSION override failed: opts=%+v err=%v", opts, err)
	}
	for _, args := range [][]string{{"--ref"}, {"--unknown"}, {"--ref", "../bad"}} {
		if _, err := parseUpdateOptions(args); err == nil {
			t.Errorf("parseUpdateOptions(%v) unexpectedly succeeded", args)
		}
	}
	t.Setenv("CADDYCTL_GO_RELEASE_BASE_URL", "")
	t.Setenv("CADDYCTL_GO_REPOSITORY", "bad-repo")
	if err := updateBinary(dest, "v1.0.0"); err == nil || !strings.Contains(err.Error(), "GitHub 仓库名不合法") {
		t.Fatalf("invalid repository error mismatch: %v", err)
	}
	app, _, _ := newTestApp(t, "")
	if err := app.updateCaddyBinary(); err == nil || !strings.Contains(err.Error(), "隔离模式") {
		t.Fatalf("updateCaddyBinary in isolated mode mismatch: %v", err)
	}
}

func TestInstallAndSelfInstallEdges(t *testing.T) {
	t.Setenv("CADDYCTL_GO_INSTALLER_URL", "")
	t.Setenv("CADDYCTL_GO_REPOSITORY", "buglyz/caddy_cli")
	t.Setenv("CADDYCTL_GO_INSTALLER_REF", "refactor/go")
	url, err := goInstallerURL()
	if err != nil || url != "https://raw.githubusercontent.com/buglyz/caddy_cli/refactor/go/install-go.sh" {
		t.Fatalf("default installer URL mismatch: %q err=%v", url, err)
	}
	t.Setenv("CADDYCTL_GO_INSTALLER_URL", "file:///etc/passwd")
	if _, err := goInstallerURL(); err == nil || !strings.Contains(err.Error(), "HTTP(S)") {
		t.Fatalf("non-http installer URL should fail: %v", err)
	}

	// installCommand 通过本地 HTTP 服务执行脚本并透传 --cloudflare。
	scriptServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "#!/bin/sh\necho \"args:$*\"\n")
	}))
	defer scriptServer.Close()
	t.Setenv("CADDYCTL_GO_INSTALLER_URL", scriptServer.URL+"/install-go.sh")
	app, out, _ := newTestApp(t, "")
	if err := app.installCommand([]string{"-h"}); err != nil || !strings.Contains(out.String(), "用法: c install") {
		t.Fatalf("install -h mismatch: out=%q err=%v", out.String(), err)
	}
	if err := app.installCommand([]string{"--bad"}); err == nil {
		t.Error("unknown install flag should fail")
	}
	out.Reset()
	if err := app.installCommand([]string{"--cloudflare"}); err != nil || !strings.Contains(out.String(), "args:--cloudflare") {
		t.Fatalf("install --cloudflare mismatch: out=%q err=%v", out.String(), err)
	}

	// selfInstallCommand 边界：多余参数、相对路径、别名是目录、自指同文件不覆盖、已有不同文件备份。
	if err := app.selfInstallCommand([]string{"extra"}); err == nil {
		t.Error("selfInstallCommand with arg should fail")
	}
	t.Setenv("CADDYCTL_GO_BIN_DIR", "relative/bin")
	if err := app.selfInstallCommand(nil); err == nil || !strings.Contains(err.Error(), "绝对路径") {
		t.Fatalf("relative bin dir mismatch: %v", err)
	}

	binDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(filepath.Join(binDir, "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CADDYCTL_GO_BIN_DIR", binDir)
	if err := app.selfInstallCommand(nil); err == nil || !strings.Contains(err.Error(), "目标是目录") {
		t.Fatalf("dir alias error mismatch: %v", err)
	}

	binDir2 := filepath.Join(t.TempDir(), "bin2")
	if err := os.MkdirAll(binDir2, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(binDir2, "caddyctl")
	if err := os.WriteFile(existing, []byte("old-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CADDYCTL_GO_BIN_DIR", binDir2)
	if err := app.selfInstallCommand(nil); err != nil {
		t.Fatalf("selfInstall over existing failed: %v", err)
	}
	if got, _ := os.ReadFile(existing + ".bak"); string(got) != "old-cli" {
		t.Fatalf("selfInstall did not back up existing binary: %q", got)
	}

	// 自指同一可执行文件（symlink）时跳过复制且不生成 .bak。
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binDir3 := filepath.Join(t.TempDir(), "bin3")
	if err := os.MkdirAll(binDir3, 0o755); err != nil {
		t.Fatal(err)
	}
	selfDest := filepath.Join(binDir3, "caddyctl")
	if err := os.Symlink(exe, selfDest); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CADDYCTL_GO_BIN_DIR", binDir3)
	if err := app.selfInstallCommand(nil); err != nil {
		t.Fatalf("selfInstall same-file failed: %v", err)
	}
	if _, err := os.Stat(selfDest + ".bak"); !os.IsNotExist(err) {
		t.Fatal("self-referential install should not create .bak")
	}
}

func TestDoctorLayoutTLSNginxAndCertLogsBranches(t *testing.T) {
	// dual-write + pending/failed 标记 + Cloudflare 未配置/已配置 + TLS 文件 + nginx 覆盖。
	app, out, _ := newTestApp(t, "")
	app.Cloudflare = true
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.Paths.PendingImport, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.Paths.PendingImport+".failed", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	siteData := "a.example.com {\n    tls /etc/ssl/ok.crt /etc/ssl/missing.key\n    respond ok\n}\n"
	if err := os.WriteFile(filepath.Join(app.Paths.Sites, "a.example.com.conf"), []byte(siteData), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app.Paths.Caddyfile, []byte("inline.example.com {\n    respond ok\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	okCert := filepath.Join(app.Paths.Root, "etc/ssl/ok.crt")
	if err := os.MkdirAll(filepath.Dir(okCert), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(okCert, []byte("cert"), 0o644); err != nil {
		t.Fatal(err)
	}
	nginxDir := filepath.Join(app.Paths.Root, "etc/nginx/conf.d")
	if err := os.MkdirAll(nginxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nginxDir, "site.conf"), []byte("server {\n    server_name _ a.example.com z.example.com b.example.com;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 跳过自动导入以验证 doctorLayout 能报告现存的 .caddyctl-pending-import 标记。
	t.Setenv("CADDYCTL_SKIP_AUTO_IMPORT", "1")
	runOK(t, app, "doctor")
	for _, want := range []string{
		"[OK] 已安装 caddy:",
		"[OK] managed 配置校验通过",
		"Cloudflare API Token 未配置",
		"存在首次导入标记",
		"自动导入曾失败",
		"疑似 dual-write",
		"[OK] /etc/ssl/ok.crt",
		"[WARN] TLS 文件不存在: /etc/ssl/missing.key",
		"未迁移的 nginx server_name: b.example.com, z.example.com",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor dual-write output missing %q:\n%s", want, out.String())
		}
	}

	// inline 布局（sites.d 为空 + 主 Caddyfile 内联块）。
	_ = os.Remove(filepath.Join(app.Paths.Sites, "a.example.com.conf"))
	out.Reset()
	app.doctorLayout()
	if !strings.Contains(out.String(), "主 Caddyfile 使用内联站点块") {
		t.Errorf("expected inline layout info, got:\n%s", out.String())
	}

	// managed 布局与 nginx 全覆盖。
	if err := os.WriteFile(app.Paths.Caddyfile, []byte("# managed by caddyctl\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	app.doctorLayout()
	if !strings.Contains(out.String(), "标准 managed 布局") {
		t.Errorf("expected managed layout ok, got:\n%s", out.String())
	}
	out.Reset()
	app.doctorNginxCoverage([]byte("a.example.com b.example.com z.example.com"))
	if !strings.Contains(out.String(), "均可在 managed 配置中找到") {
		t.Errorf("expected full nginx coverage, got:\n%s", out.String())
	}

	// printCertificateLogs 过滤证书相关关键词并最多输出 20 行。
	fakeBin := t.TempDir()
	var logLines []string
	for i := 1; i <= 25; i++ {
		logLines = append(logLines, fmt.Sprintf("acme event %02d", i))
	}
	logLines = append(logLines, "unrelated noise")
	jc := filepath.Join(fakeBin, "journalctl")
	jcScript := "#!/bin/sh\n/bin/cat <<'EOF'\n" + strings.Join(logLines, "\n") + "\nEOF\n"
	if err := os.WriteFile(jc, []byte(jcScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin)
	app.Paths.Root = ""
	out.Reset()
	app.printCertificateLogs()
	if !strings.Contains(out.String(), "最近证书相关日志（最多20行）") || strings.Contains(out.String(), "acme event 05") || !strings.Contains(out.String(), "acme event 06") || strings.Contains(out.String(), "unrelated noise") {
		t.Fatalf("printCertificateLogs filter/cap mismatch:\n%s", out.String())
	}
}
