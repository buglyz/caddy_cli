package caddyctl

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func unusedLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestCheckLocalUpstreamsWarnAndStrictModes(t *testing.T) {
	live, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.Close() }()
	livePort := live.Addr().(*net.TCPAddr).Port
	deadPort := unusedLocalPort(t)

	app, _, errOut := newTestApp(t, "")
	cfg := fmt.Sprintf("a.example.com {\n    reverse_proxy 127.0.0.1:%d\n}\nb.example.com {\n    reverse_proxy localhost:%d\n    reverse_proxy http://127.0.0.1:%d\n}\n", livePort, deadPort, deadPort)

	// warn 模式：重复未监听端口只告警一次，返回 nil。
	t.Setenv("CADDYCTL_UPSTREAM_CHECK_MODE", "warn")
	app.State.UpstreamMode = "strict"
	if err := app.checkLocalUpstreams([]byte(cfg)); err != nil {
		t.Fatalf("warn mode should return nil, got %v", err)
	}
	warnText := fmt.Sprintf("警告: localhost:%d 未监听", deadPort)
	if count := strings.Count(errOut.String(), warnText); count != 1 {
		t.Errorf("expected exactly 1 warning for deduplicated port, got %d:\n%s", count, errOut.String())
	}
	if strings.Contains(errOut.String(), fmt.Sprintf("localhost:%d 未监听", livePort)) {
		t.Errorf("live port should not warn:\n%s", errOut.String())
	}

	// strict 模式：可达端口通过，未监听端口报错。
	t.Setenv("CADDYCTL_UPSTREAM_CHECK_MODE", "")
	app.State.UpstreamMode = "strict"
	liveOnly := fmt.Sprintf("ok.example.com {\n    reverse_proxy [::1]:%d\n}\n", livePort)
	if err := app.checkLocalUpstreams([]byte(liveOnly)); err != nil {
		t.Fatalf("strict mode rejected reachable upstream: %v", err)
	}
	if err := app.checkLocalUpstreams([]byte(cfg)); err == nil || !strings.Contains(err.Error(), "strict 模式") {
		t.Fatalf("strict mode should fail on unlistening upstream, got %v", err)
	}
}

func TestCaddyExistsAndReadEnvFileInjection(t *testing.T) {
	app, _, _ := newTestApp(t, "")
	if err := app.caddyExists(); err != nil {
		t.Fatalf("executable fake caddy should pass: %v", err)
	}
	// 非可执行文件：锁定现状（方案 1.6 #3，err 为 nil 传入 %w 导致 %!w(<nil>)）。
	nonExec := filepath.Join(app.Paths.Root, "non-exec-caddy")
	if err := os.WriteFile(nonExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.CaddyBin = nonExec
	if err := app.caddyExists(); err == nil || !strings.Contains(err.Error(), "未找到可执行 caddy") || !strings.Contains(err.Error(), "%!w(<nil>)") {
		t.Fatalf("non-exec caddy error mismatch: %v", err)
	}
	app.CaddyBin = filepath.Join(app.Paths.Root, "does-not-exist")
	if err := app.caddyExists(); err == nil || !strings.Contains(err.Error(), "未找到可执行 caddy") {
		t.Fatalf("missing caddy path error mismatch: %v", err)
	}

	// readEnvFile 解析转义并忽略注释/空行/无等号行；缺失文件返回 nil。
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	if got := readEnvFile(filepath.Join(app.Paths.Root, "missing.env")); got != nil {
		t.Fatalf("missing env file should return nil, got %v", got)
	}
	envContent := "# comment\n\nbadline\nCLOUDFLARE_API_TOKEN=\"tok\\\"en\\\\1\"\nRAW_BAD=\"bad\\q\"\n  KEY  =val\n"
	if err := os.WriteFile(app.Paths.CloudflareEnv, []byte(envContent), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readEnvFile(app.Paths.CloudflareEnv)
	want := []string{`CLOUDFLARE_API_TOKEN=tok"en\1`, `RAW_BAD="bad\q"`, `KEY=val`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("readEnvFile = %v, want %v", got, want)
	}

	// validate 将反转义后的环境变量注入 caddy 子进程。
	checkEnvCaddy := filepath.Join(app.Paths.Root, "check-env-caddy")
	script := "#!/bin/sh\n[ \"$CLOUDFLARE_API_TOKEN\" = 'tok\"en\\1' ] || exit 9\nexit 0\n"
	if err := os.WriteFile(checkEnvCaddy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	app.CaddyBin = checkEnvCaddy
	if err := app.validate([]byte("example.com {\n    respond ok\n}\n")); err != nil {
		t.Fatalf("validate did not pass unescaped env token: %v", err)
	}
}

func TestLogsTruncationFallbackAndServiceBackends(t *testing.T) {
	app, out, errOut := newTestApp(t, "")
	runErr(t, app, "未检测到 Caddy 日志", "logs")

	// 写入 130 行日志，应截断为最后 120 行。
	logPath := filepath.Join(app.Paths.Root, "var/log/caddy.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for i := 1; i <= 130; i++ {
		lines = append(lines, fmt.Sprintf("log-line-%03d", i))
	}
	if err := os.WriteFile(logPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, app, "logs")
	if strings.Contains(out.String(), "log-line-010") || !strings.Contains(out.String(), "log-line-011") || !strings.Contains(out.String(), "log-line-130") {
		t.Fatalf("logs did not keep last 120 lines:\n%s", out.String())
	}

	// 非隔离模式下无 service manager 时报错 / reload 提示手动重载。
	emptyBin := t.TempDir()
	t.Setenv("PATH", emptyBin)
	app.Paths.Root = ""
	app.NoReload = false
	if err := app.serviceCommand("start"); err == nil || !strings.Contains(err.Error(), "未检测到 service manager") {
		t.Fatalf("serviceCommand without manager mismatch: %v", err)
	}
	out.Reset()
	if err := app.reload(); err != nil || !strings.Contains(out.String(), "未检测到 service manager") {
		t.Fatalf("reload without service manager mismatch: out=%q err=%v", out.String(), err)
	}

	// 伪造 journalctl：成功直接返回，失败回退日志文件。
	fakeBin := t.TempDir()
	t.Setenv("PATH", fakeBin)
	jc := filepath.Join(fakeBin, "journalctl")
	if err := os.WriteFile(jc, []byte("#!/bin/sh\necho from-journalctl\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := app.logs(); err != nil || !strings.Contains(out.String(), "from-journalctl") {
		t.Fatalf("journalctl success mismatch: out=%q err=%v", out.String(), err)
	}
	if err := os.WriteFile(jc, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = app.logs()
	if !strings.Contains(errOut.String(), "journalctl 查询失败,回退到日志文件") {
		t.Errorf("journalctl failure fallback warning missing: %s", errOut.String())
	}

	// 伪造 systemctl：测试 reload（inactive→start, active+reload失败→restart）、status、超时。
	argsLog := filepath.Join(t.TempDir(), "args.log")
	sc := filepath.Join(fakeBin, "systemctl")
	scScript := fmt.Sprintf("#!/bin/sh\necho \"$@\" >> %q\ncase \"$1\" in\n  is-active) exit 1 ;;\n  reload) exit 1 ;;\n  status) echo active-status; exit 0 ;;\n  *) exit 0 ;;\nesac\n", argsLog)
	if err := os.WriteFile(sc, []byte(scScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := app.reload(); err != nil {
		t.Fatalf("reload inactive->start failed: %v", err)
	}
	out.Reset()
	if err := app.serviceCommand("status"); err != nil || !strings.Contains(out.String(), "active-status") {
		t.Fatalf("systemd status mismatch: out=%q err=%v", out.String(), err)
	}
	// active + reload fail -> restart。
	scActive := fmt.Sprintf("#!/bin/sh\necho \"$@\" >> %q\ncase \"$1\" in\n  is-active) exit 0 ;;\n  reload) exit 1 ;;\n  *) exit 0 ;;\nesac\n", argsLog)
	if err := os.WriteFile(sc, []byte(scActive), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := app.reload(); err != nil {
		t.Fatalf("reload fallback->restart failed: %v", err)
	}
	recorded, _ := os.ReadFile(argsLog)
	for _, want := range []string{"start caddy", "status caddy --no-pager", "reload caddy", "restart caddy"} {
		if !strings.Contains(string(recorded), want) {
			t.Errorf("systemctl call log missing %q:\n%s", want, recorded)
		}
	}

	// 服务命令超时。
	if err := os.WriteFile(sc, []byte("#!/bin/sh\n/bin/sleep 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runServiceCommand(1, "systemd", "restart"); err == nil || !strings.Contains(err.Error(), "服务操作超时（1s）") {
		t.Fatalf("expected service timeout, got %v", err)
	}

	// OpenRC rc-service 检测与参数映射。
	rcBin := t.TempDir()
	rcLog := filepath.Join(t.TempDir(), "rc.log")
	rcScript := fmt.Sprintf("#!/bin/sh\necho \"$@\" >> %q\nexit 0\n", rcLog)
	if err := os.WriteFile(filepath.Join(rcBin, "rc-service"), []byte(rcScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", rcBin)
	if err := runServiceCommand(5, "openrc", "is-active"); err != nil {
		t.Fatalf("openrc is-active failed: %v", err)
	}
	rcGot, _ := os.ReadFile(rcLog)
	if !strings.Contains(string(rcGot), "caddy status") {
		t.Fatalf("openrc should map is-active to status, got %q", rcGot)
	}
}

func TestCloudflareBranchesAndUnescapeEdges(t *testing.T) {
	app, out, _ := newTestApp(t, "")
	runErr(t, app, "当前不是 Cloudflare 版 CLI", "cloudflare", "status")

	app.Cloudflare = true
	for _, args := range [][]string{{"cloudflare"}, {"cloudflare", "status"}, {"cf", "show"}} {
		out.Reset()
		runOK(t, app, args...)
		if !strings.Contains(out.String(), "未配置") {
			t.Errorf("%v expected 未配置, got %q", args, out.String())
		}
	}
	runErr(t, app, "Cloudflare API Token 未配置", "cloudflare", "check")
	// 锁定现状（方案 1.6 #5）：前置 len(args) > 1 拦截了 set 内的安全提示。
	runErr(t, app, "用法: c cloudflare set|check|remove", "cloudflare", "set", "leaked-token")
	runErr(t, app, "未知 cloudflare 子命令", "cloudflare", "unknown")

	// 无效 token 不写入 cloudflare.env。
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer badServer.Close()
	t.Setenv("CADDYCTL_CLOUDFLARE_VERIFY_URL", badServer.URL)
	app.In = strings.NewReader("bad-token\n")
	runErr(t, app, "无效或无权访问", "cloudflare", "set")
	if _, err := os.Stat(app.Paths.CloudflareEnv); !os.IsNotExist(err) {
		t.Fatal("invalid token should not write cloudflare.env")
	}

	// 有效 token：status/check/remove 所有别名。
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"success":true,"result":{"status":"active"}}`)
	}))
	defer okServer.Close()
	t.Setenv("CADDYCTL_CLOUDFLARE_VERIFY_URL", okServer.URL)
	for _, alias := range []string{"remove", "clear", "disable", "off", "none"} {
		app.In = strings.NewReader("good-token\n")
		runOK(t, app, "cloudflare", "set")
		out.Reset()
		runOK(t, app, "cloudflare", "status")
		if !strings.Contains(out.String(), "已配置") {
			t.Errorf("expected 已配置 after set")
		}
		out.Reset()
		runOK(t, app, "cloudflare", "check")
		if !strings.Contains(out.String(), "有效") {
			t.Errorf("expected 有效 on check")
		}
		out.Reset()
		runOK(t, app, "cloudflare", alias)
		if !strings.Contains(out.String(), "已删除") {
			t.Errorf("alias %q expected 已删除, got %q", alias, out.String())
		}
	}

	// unescapeEnv / readCloudflareToken / readTokenInput 错误边界。
	for _, bad := range []string{`"a\nb"`, `"a\q"`, `"a\"`, `"a"b"`, "\"a\nb\""} {
		if _, err := unescapeEnv(bad); err == nil {
			t.Errorf("unescapeEnv(%q) unexpectedly succeeded", bad)
		}
	}
	emptyEnv := filepath.Join(app.Paths.Root, "empty.env")
	if err := os.WriteFile(emptyEnv, []byte("OTHER=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCloudflareToken(emptyEnv); err == nil {
		t.Error("readCloudflareToken should fail when key missing")
	}
	if _, err := readTokenInput(strings.NewReader("")); err == nil {
		t.Error("readTokenInput should fail on EOF")
	}
	if _, err := readTokenInput(strings.NewReader("   \n")); err == nil {
		t.Error("readTokenInput should fail on empty line")
	}

	// 过多重定向拒绝。
	var redirServer *httptest.Server
	redirServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirServer.URL+"/next", http.StatusFound)
	}))
	defer redirServer.Close()
	t.Setenv("CADDYCTL_CLOUDFLARE_VERIFY_URL", redirServer.URL)
	if err := verifyCloudflareToken("tok"); err == nil {
		t.Error("redirect loop should fail")
	}
}
