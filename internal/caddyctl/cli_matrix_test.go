package caddyctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFullCommandClassificationMatrix(t *testing.T) {
	allKnown := []string{
		"list", "ls", "list-emby", "emby-list",
		"add", "add-static", "static", "add-emby", "emby", "add-gateway", "gateway",
		"set", "set-static", "set-emby", "set-gateway",
		"rm", "del", "delete", "rm-emby", "del-emby", "delete-emby", "enable", "disable",
		"email", "timeout", "upstream-mode", "validate", "check", "apply", "reload",
		"config", "cat", "snapshots", "snapshot", "undo", "start", "restart", "stop", "status", "logs",
		"doctor", "check-env", "cert-check", "import", "cloudflare", "cf", "update",
		"install", "install-self", "self-install", "version", "--version", "skill",
	}
	for _, cmd := range allKnown {
		if !knownCommand(cmd) {
			t.Errorf("knownCommand(%q) = false, want true", cmd)
		}
		if _, ok := commandUsage(cmd); !ok {
			t.Errorf("commandUsage(%q) missing entry", cmd)
		}
	}
	// menu/help/-h/--help 在 Run 前置分支处理，不在 knownCommand 中。
	for _, cmd := range []string{"menu", "help", "-h", "--help", "", "unknown-cmd"} {
		if knownCommand(cmd) {
			t.Errorf("knownCommand(%q) = true, want false", cmd)
		}
	}
}

func TestAutoImportEligiblePinsCurrentSkillBehavior(t *testing.T) {
	// 锁定现状（方案 1.6 #1）：skill 暂未加入 autoImportEligible 排除列表。
	// 若后续独立 commit 修复该缺陷，再同步更新本用例预期。
	for _, tc := range []struct {
		cmd  string
		args []string
		want bool
	}{
		{"skill", nil, true},
		{"skill", []string{"install"}, true},
		{"version", nil, false},
		{"--version", nil, false},
		{"update", []string{"--latest"}, false},
		{"install", []string{"--cloudflare"}, false},
		{"install-self", nil, false},
		{"self-install", nil, false},
		{"cloudflare", []string{"status"}, false},
		{"cf", []string{"set"}, false},
		{"timeout", nil, false},
		{"timeout", []string{"30"}, true},
		{"upstream-mode", nil, false},
		{"upstream-mode", []string{"strict"}, true},
	} {
		if got := autoImportEligible(tc.cmd, tc.args); got != tc.want {
			t.Errorf("autoImportEligible(%q, %v) = %v, want %v", tc.cmd, tc.args, got, tc.want)
		}
	}
}

func TestHelpMenuAndSubcommandHelpFlags(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}} {
		app, out, _ := newTestApp(t, "")
		runOK(t, app, args...)
		for _, want := range []string{"站点:", "配置与恢复:", "服务与维护:", "c skill [install]", "c menu"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("Run(%v) help missing %q", args, want)
			}
		}
	}
	for _, args := range [][]string{nil, {"menu"}} {
		app, out, _ := newTestApp(t, "0\n")
		runOK(t, app, args...)
		if !strings.Contains(out.String(), "Caddy CLI 管理面板") {
			t.Errorf("Run(%v) did not open interactive menu: %s", args, out.String())
		}
	}
	for _, flag := range []string{"-h", "--help"} {
		app, out, _ := newTestApp(t, "")
		runOK(t, app, "menu", flag)
		if strings.TrimSpace(out.String()) != "用法: c menu" {
			t.Errorf("Run(menu, %q) = %q, want %q", flag, strings.TrimSpace(out.String()), "用法: c menu")
		}
	}

	app, _, _ := newTestApp(t, "")
	runErr(t, app, "用法: c menu", "menu", "extra")
	runErr(t, app, "未知命令: bogus", "bogus")

	for cmd, want := range commandUsageMap {
		if cmd == "help" || cmd == "-h" || cmd == "--help" {
			continue
		}
		for _, flag := range []string{"-h", "--help"} {
			app, out, _ := newTestApp(t, "")
			runOK(t, app, cmd, flag)
			if strings.TrimSpace(out.String()) != want {
				t.Errorf("Run(%q, %q) = %q, want %q", cmd, flag, strings.TrimSpace(out.String()), want)
			}
		}
	}
}

func TestNoArgUsageForAddAndSetFamilies(t *testing.T) {
	// 锁定现状：无参运行别名 static/emby/gateway 时，cli.go 调用 usageLine(主命令名)，
	// 与 <alias> -h 读取 commandUsageMap[alias] 的短用法存在差异。
	for _, tc := range []struct {
		cmd      string
		usageKey string
	}{
		{"add", "add"},
		{"add-static", "add-static"},
		{"static", "add-static"},
		{"add-emby", "add-emby"},
		{"emby", "add-emby"},
		{"add-gateway", "add-gateway"},
		{"gateway", "add-gateway"},
	} {
		app, out, _ := newTestApp(t, "")
		runOK(t, app, tc.cmd)
		want, _ := commandUsage(tc.usageKey)
		if strings.TrimSpace(out.String()) != want {
			t.Errorf("%s without args = %q, want %q", tc.cmd, strings.TrimSpace(out.String()), want)
		}
	}
	for _, cmd := range []string{"set", "set-static", "set-emby", "set-gateway"} {
		for _, args := range [][]string{{cmd}, {cmd, "--port", "3000"}} {
			app, out, _ := newTestApp(t, "")
			runOK(t, app, args...)
			want, _ := commandUsage(cmd)
			if strings.TrimSpace(out.String()) != want {
				t.Errorf("Run(%v) = %q, want %q", args, strings.TrimSpace(out.String()), want)
			}
		}
		app, _, _ := newTestApp(t, "")
		runErr(t, app, "用法: c "+cmd+" <域名> [参数]", cmd, "only.example.com")
	}
}

func TestNoArgStdinFallbacks(t *testing.T) {
	app, out, _ := newTestApp(t, "app.example.com\n")
	runOK(t, app, "add", "app.example.com", "3000", "--skip-dns-check")
	runOK(t, app, "disable")
	if !strings.Contains(out.String(), "输入要切换状态的站点地址:") {
		t.Errorf("disable stdin prompt missing: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(app.Paths.Sites, "app.example.com.conf.disabled")); err != nil {
		t.Fatalf("disable via stdin failed: %v", err)
	}

	app.In = strings.NewReader("app.example.com\n")
	runOK(t, app, "enable")
	if _, err := os.Stat(filepath.Join(app.Paths.Sites, "app.example.com.conf")); err != nil {
		t.Fatalf("enable via stdin failed: %v", err)
	}

	app.In = strings.NewReader("app.example.com\n")
	runOK(t, app, "rm")
	if !strings.Contains(out.String(), "输入要删除的站点地址:") {
		t.Errorf("rm stdin prompt missing: %s", out.String())
	}

	app.In = strings.NewReader("emby.example.com\n")
	runOK(t, app, "add-emby", "emby.example.com", "https://10.0.0.5:8096", "--skip-dns-check")
	runOK(t, app, "rm-emby")
	if !strings.Contains(out.String(), "输入要删除的 Emby 配置域名:") {
		t.Errorf("rm-emby stdin prompt missing: %s", out.String())
	}

	app, out, _ = newTestApp(t, "bad-domain\n")
	runErr(t, app, "用法: c cert-check <合法域名>", "cert-check")
	if !strings.Contains(out.String(), "输入要诊断的域名:") {
		t.Errorf("cert-check stdin prompt missing: %s", out.String())
	}

	for _, tc := range []struct {
		input string
		want  string
	}{
		{"", "未读取到输入"},
		{"   \n", "输入为空"},
	} {
		app, _, _ = newTestApp(t, tc.input)
		runErr(t, app, tc.want, "rm")
	}
}

func TestTimeoutAndUpstreamModeWriteAndValidation(t *testing.T) {
	app, out, _ := newTestApp(t, "")
	for _, tc := range []struct {
		arg  string
		want int
	}{
		{"1", 1},
		{"600", 600},
		{"45", 45},
		{"default", defaultTimeout},
	} {
		runOK(t, app, "timeout", tc.arg)
		if app.State.Timeout != tc.want {
			t.Errorf("timeout %s: state=%d, want %d", tc.arg, app.State.Timeout, tc.want)
		}
	}
	for _, args := range [][]string{
		{"timeout", "0"},
		{"timeout", "601"},
		{"timeout", "abc"},
		{"timeout", "10", "20"},
	} {
		runErr(t, app, "", args...)
	}
	runOK(t, app, "timeout")
	if !strings.Contains(out.String(), "当前服务超时: 30s") {
		t.Errorf("timeout query mismatch: %s", out.String())
	}

	for _, mode := range []string{"strict", "warn"} {
		runOK(t, app, "upstream-mode", mode)
		if app.State.UpstreamMode != mode {
			t.Errorf("upstream-mode %s: state=%q", mode, app.State.UpstreamMode)
		}
	}
	for _, args := range [][]string{
		{"upstream-mode", "invalid"},
		{"upstream-mode", "warn", "extra"},
	} {
		runErr(t, app, "", args...)
	}
}

func TestSetEmailRollsBackOnApplyFailure(t *testing.T) {
	app, _, _ := newTestApp(t, "")
	runOK(t, app, "email", "old@example.com")
	runOK(t, app, "add", "app.example.com", "3000", "--skip-dns-check")

	failCaddy := filepath.Join(app.Paths.Root, "fail-caddy")
	if err := os.WriteFile(failCaddy, []byte("#!/bin/sh\necho boom >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	app.CaddyBin = failCaddy

	runErr(t, app, "配置校验失败", "email", "new@example.com")
	if app.State.Email != "old@example.com" {
		t.Fatalf("state email not rolled back in memory: %q", app.State.Email)
	}
	data, err := os.ReadFile(app.Paths.State)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `EMAIL="old@example.com"`) {
		t.Fatalf("state file not rolled back on disk:\n%s", data)
	}

	runErr(t, app, "邮箱格式不合法", "email", "not-an-email")
	runErr(t, app, "用法: c email [邮箱]", "email", "a@b.com", "extra")
}

func TestAppStateAndNewEnvironmentContracts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CADDYCTL_ROOT", root+"/")
	t.Setenv("CADDYCTL_CLOUDFLARE", "yes")
	t.Setenv("CADDYCTL_NO_RELOAD", "0")
	t.Setenv("CADDY_BIN", "")
	app, err := New(strings.NewReader(""), &bytesBuffer{}, &bytesBuffer{})
	if err != nil {
		t.Fatal(err)
	}
	if app.Paths.Root != root {
		t.Errorf("Root trailing slash not trimmed: %q", app.Paths.Root)
	}
	if !app.Cloudflare {
		t.Error("CADDYCTL_CLOUDFLARE=yes should enable Cloudflare")
	}
	if !app.NoReload {
		t.Error("non-empty CADDYCTL_ROOT should force NoReload=true")
	}
	if app.CaddyBin != "caddy" {
		t.Errorf("default CaddyBin = %q, want caddy", app.CaddyBin)
	}

	// marker 文件也应开启 Cloudflare 模式。
	root2 := t.TempDir()
	marker := filepath.Join(root2, "etc/caddy/.caddyctl-cloudflare")
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CADDYCTL_ROOT", root2)
	t.Setenv("CADDYCTL_CLOUDFLARE", "0")
	app2, err := New(strings.NewReader(""), &bytesBuffer{}, &bytesBuffer{})
	if err != nil || !app2.Cloudflare {
		t.Fatalf("cloudflare marker did not enable Cloudflare: app=%v err=%v", app2, err)
	}

	// loadState 忽略注释、非法行、越界值和非法枚举，保留默认值。
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	stateText := "# comment\n\nnoequals\nEMAIL=bad-email\nSYSTEMCTL_TIMEOUT_SECONDS=999\nUPSTREAM_CHECK_MODE='invalid'\n"
	if err := os.WriteFile(app.Paths.State, []byte(stateText), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadState(); err != nil {
		t.Fatal(err)
	}
	if app.State.Email != "" || app.State.Timeout != defaultTimeout || app.State.UpstreamMode != "warn" {
		t.Fatalf("unexpected state after invalid entries: %+v", app.State)
	}

	// saveState 严格校验三个字段。
	app.State = State{Email: "bad", Timeout: 30, UpstreamMode: "warn"}
	if err := app.saveState(); err == nil {
		t.Error("saveState accepted invalid email")
	}
	app.State = State{Email: "ok@example.com", Timeout: 0, UpstreamMode: "warn"}
	if err := app.saveState(); err == nil {
		t.Error("saveState accepted timeout=0")
	}
	app.State = State{Email: "ok@example.com", Timeout: 30, UpstreamMode: "bogus"}
	if err := app.saveState(); err == nil {
		t.Error("saveState accepted invalid upstream mode")
	}

	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"1", true}, {"true", true}, {" TRUE ", true}, {"yes", true}, {"on", true},
		{"0", false}, {"false", false}, {"no", false}, {"", false}, {"other", false},
	} {
		if got := truthy(tc.in); got != tc.want {
			t.Errorf("truthy(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestSnapshotsAndUndoCLIArgErrors(t *testing.T) {
	app, _, _ := newTestApp(t, "")
	runErr(t, app, "用法: c snapshots [数量|all]", "snapshots", "1", "2")
	runErr(t, app, "用法: c undo [快照ID]", "undo", "a", "b")
}

func TestWriteCommandRequiresRootWhenNotIsolated(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("当前以 root 运行，跳过非 root 拒绝校验")
	}
	t.Setenv("CADDYCTL_ROOT", "")
	app, err := New(strings.NewReader(""), &bytesBuffer{}, &bytesBuffer{})
	if err != nil {
		t.Fatal(err)
	}
	runErr(t, app, "请用 root 或 sudo 运行", "add", "app.example.com", "3000", "--skip-dns-check")
}

type bytesBuffer struct{ buf []byte }

func (b *bytesBuffer) Write(p []byte) (int, error) {
	b.buf = append(b.buf, p...)
	return len(p), nil
}
