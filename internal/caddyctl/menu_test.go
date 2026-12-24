package caddyctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmptyCommandAndMenuOpenInteractivePanel(t *testing.T) {
	for _, args := range [][]string{nil, {"menu"}} {
		app, out, _ := newTestApp(t, "0\n")
		if err := app.Run(args); err != nil {
			t.Fatalf("run %v: %v", args, err)
		}
		if !strings.Contains(out.String(), "Caddy CLI 管理面板") {
			t.Fatalf("run %v did not open menu: %s", args, out.String())
		}
	}
}

func TestMenuDoesNotClearNonTerminalOutput(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	app, out, _ := newTestApp(t, "0\n")
	runOK(t, app)
	if strings.Contains(out.String(), "\x1b") {
		t.Fatalf("non-terminal menu output contains ANSI controls: %q", out.String())
	}
}

func TestInteractiveTerminalRejectsUnsupportedOutput(t *testing.T) {
	for _, term := range []string{"", "dumb", "DUMB"} {
		t.Run(term, func(t *testing.T) {
			t.Setenv("TERM", term)
			if interactiveTerminal(os.Stdin, os.Stdout) {
				t.Fatalf("TERM=%q was treated as an interactive terminal", term)
			}
		})
	}
}

func TestMenuClearsEveryLevelOnInteractiveTerminal(t *testing.T) {
	input := strings.Join([]string{
		"5", "4", "0", "0",
		"6", "4", "0", "0",
		"7", "7", "0", "12", "0", "0",
		"8", "0",
		"9", "0",
		"0",
	}, "\n") + "\n"
	app, out, _ := newTestApp(t, input)
	app.Cloudflare = true
	app.interactive = true
	runOK(t, app)

	for _, title := range []string{
		"Caddy CLI 管理面板",
		"站点管理",
		"修改普通站点",
		"Emby 专用管理",
		"修改 Emby / 网关",
		"服务与配置",
		"配置设置",
		"Cloudflare DNS 管理",
		"诊断与维护",
		"安装与更新",
	} {
		wanted := clearScreenSequence + "\n====== " + title
		if !strings.Contains(out.String(), wanted) {
			t.Errorf("menu %q was not cleared before rendering", title)
		}
	}
	if strings.Contains(out.String(), "【") || strings.Contains(out.String(), "】") {
		t.Errorf("layered menus should not render bracketed section headings:\n%s", out.String())
	}
}

func TestMainMenuItemsAndNumbering(t *testing.T) {
	app, out, _ := newTestApp(t, "0\n")
	runOK(t, app)
	menu := out.String()
	if strings.Contains(menu, "【") || strings.Contains(menu, "】") {
		t.Errorf("main menu should not contain bracketed section headings:\n%s", menu)
	}
	items := []string{
		"1. 添加反向代理",
		"2. 查看所有站点状态",
		"3. 重启 Caddy 服务",
		"4. 查看最近日志",
		"5. 站点管理",
		"6. Emby 专用管理",
		"7. 服务与配置",
		"8. 诊断与维护",
		"9. 安装与更新",
		"0. 退出",
	}
	previous := -1
	for _, item := range items {
		index := strings.Index(menu, item)
		if index < 0 {
			t.Errorf("main menu missing %q", item)
		} else if index <= previous {
			t.Errorf("main menu item %q is out of order", item)
		}
		previous = index
	}
}

func TestMainMenuQuickActionsKeepCommandMappings(t *testing.T) {
	app, out, errOut := newTestApp(t, "")
	runOK(t, app, "add", "quick.example.com", "3000", "--skip-dns-check")
	out.Reset()
	app.In = strings.NewReader("2\n\n0\n")
	runOK(t, app)
	if !strings.Contains(out.String(), "quick.example.com") {
		t.Fatalf("quick site list did not run: %s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if os.Geteuid() == 0 {
		managerDir := t.TempDir()
		recordPath := filepath.Join(managerDir, "service-action")
		manager := "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$CADDYCTL_TEST_SERVICE_ACTION\"\n"
		if err := os.WriteFile(filepath.Join(managerDir, "systemctl"), []byte(manager), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", managerDir)
		t.Setenv("CADDYCTL_TEST_SERVICE_ACTION", recordPath)
		isolatedRoot := app.Paths.Root
		app.Paths.Root = ""
		app.In = strings.NewReader("3\n\n0\n")
		runOK(t, app)
		app.Paths.Root = isolatedRoot
		action, err := os.ReadFile(recordPath)
		if err != nil || strings.TrimSpace(string(action)) != "restart caddy" {
			t.Fatalf("quick restart action=%q err=%v stderr=%s", action, err, errOut.String())
		}
	} else {
		app.In = strings.NewReader("3\n\n0\n")
		runOK(t, app)
		if !strings.Contains(errOut.String(), "隔离模式不执行 Caddy 服务操作") {
			t.Fatalf("quick service action did not run: %s", errOut.String())
		}
	}

	logPath := filepath.Join(app.Paths.Root, "var/log/caddy/caddy.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("quick-log-entry\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	app.In = strings.NewReader("4\n\n0\n")
	runOK(t, app)
	if !strings.Contains(out.String(), "quick-log-entry") {
		t.Fatalf("quick logs did not run: %s", out.String())
	}
}

func TestRegularCommandDoesNotClearInteractiveTerminal(t *testing.T) {
	app, out, _ := newTestApp(t, "")
	app.interactive = true
	runOK(t, app, "version")
	if strings.Contains(out.String(), "\x1b") {
		t.Fatalf("regular command output contains ANSI controls: %q", out.String())
	}
}

func TestInteractiveMenuAddsPathAndConsecutiveLocalStreamProxies(t *testing.T) {
	input := strings.Join([]string{
		"1", // main: add proxy
		"app.example.com",
		"",     // 默认 1=本机端口
		"3000", // 端口
		"/api", // 路径前缀（路径反代不问流式）
		"",     // HTTPS 默认
		"y",    // 跳过 DNS 检查
		"y",    // 继续添加下一个
		"stream.example.com",
		"1",    // 本机端口
		"3001", // 端口
		"",     // 留空整站反代
		"y",    // 开启流式输出
		"",     // HTTPS 默认
		"y",    // 跳过 DNS 检查
		"n",    // 不继续
		"",     // pause
		"0",    // main: exit
	}, "\n") + "\n"
	app, out, _ := newTestApp(t, input)
	runOK(t, app)

	pathData, err := os.ReadFile(filepath.Join(app.Paths.Sites, "app.example.com.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{"uri strip_prefix \"/api\"", "reverse_proxy 127.0.0.1:3000"} {
		if !strings.Contains(string(pathData), wanted) {
			t.Errorf("menu-created path proxy missing %q:\n%s", wanted, pathData)
		}
	}
	streamData, err := os.ReadFile(filepath.Join(app.Paths.Sites, "stream.example.com.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{"reverse_proxy 127.0.0.1:3001", "flush_interval -1"} {
		if !strings.Contains(string(streamData), wanted) {
			t.Errorf("menu-created stream proxy missing %q:\n%s", wanted, streamData)
		}
	}
	if !strings.Contains(out.String(), "已添加路径反代") {
		t.Fatalf("success output missing: %s", out.String())
	}
}

func TestInteractiveMenuAddsAndModifiesRemoteProxy(t *testing.T) {
	input := strings.Join([]string{
		"1", // main: add proxy
		"remote.example.com",
		"2",                      // 远程上游 URL
		"https://up.example.com", // 上游地址
		"y",                      // 开启流式
		"",                       // HTTPS 默认
		"y",                      // 跳过 DNS 检查
		"n",                      // 不继续
		"",                       // pause
		"5", "4", "3",            // 站点管理 -> 修改站点配置 -> 修改远程上游反代
		"remote.example.com",
		"https://up2.example.com", // 新上游
		"2",                       // 关闭流式
		"0",                       // 协议保持
		"",                        // pause
		"0", "0", "0",             // 退出各层菜单
	}, "\n") + "\n"
	app, _, _ := newTestApp(t, input)
	runOK(t, app)

	data, err := os.ReadFile(filepath.Join(app.Paths.Sites, "remote.example.com.conf"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "tls_server_name up2.example.com") {
		t.Errorf("remote proxy did not update upstream:\n%s", text)
	}
	if strings.Contains(text, "flush_interval") {
		t.Errorf("remote proxy did not disable stream:\n%s", text)
	}
}

func TestInteractiveMenuAddsStaticSite(t *testing.T) {
	input := strings.Join([]string{
		"5", "3", "static.example.com", "/srv/site", "y", "2", "y", "", "0", "0",
	}, "\n") + "\n"
	app, _, _ := newTestApp(t, input)
	runOK(t, app, "menu")
	data, err := os.ReadFile(filepath.Join(app.Paths.Sites, "static.example.com.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{"http://static.example.com", "try_files {path} /index.html"} {
		if !strings.Contains(string(data), wanted) {
			t.Errorf("menu-created static site missing %q:\n%s", wanted, data)
		}
	}
}

func TestInteractiveMenuAddsEmbyAndRestrictedGateway(t *testing.T) {
	input := strings.Join([]string{
		"6", "2", "emby.example.com", "https://10.0.0.5:8096", "", "y", "",
		"3", "gate.example.com", "emby.example.com:443", "", "y", "",
		"0", "0",
	}, "\n") + "\n"
	app, _, _ := newTestApp(t, input)
	runOK(t, app)
	checks := map[string][]string{
		"emby.example.com.conf": {"reverse_proxy \"https://10.0.0.5:8096\"", "header_up Host {upstream_hostport}"},
		"gate.example.com.conf": {"# 上游限制: 仅允许: emby.example.com:443", `respond "upstream is not allowed" 403`},
	}
	for name, wantedValues := range checks {
		data, err := os.ReadFile(filepath.Join(app.Paths.Sites, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, wanted := range wantedValues {
			if !strings.Contains(string(data), wanted) {
				t.Errorf("%s missing %q:\n%s", name, wanted, data)
			}
		}
	}
}

func TestInteractiveMenuCanModifyDisableAndCancelRemoval(t *testing.T) {
	input := strings.Join([]string{
		"5", "4", "1", "app.example.com", "4000", "", "0", "0", "", "0",
		"5", "app.example.com", "2", "",
		"6", "app.example.com", "n", "",
		"0", "0",
	}, "\n") + "\n"
	app, out, _ := newTestApp(t, input)
	runOK(t, app, "add", "app.example.com", "3000", "--skip-dns-check")
	app.In = strings.NewReader(input)
	runOK(t, app)
	disabled := filepath.Join(app.Paths.Sites, "app.example.com.conf.disabled")
	data, err := os.ReadFile(disabled)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "127.0.0.1:4000") {
		t.Fatalf("interactive modification was not retained: %s", data)
	}
	if !strings.Contains(out.String(), "已取消删除") {
		t.Fatalf("removal cancellation was not reported: %s", out.String())
	}
}

func TestInteractiveMenuConfigCloudflareVisibilityAndInstallSkill(t *testing.T) {
	// 非 Cloudflare 模式下，配置菜单隐藏 12 且输入 12 报无效输入。
	input := strings.Join([]string{
		"7", "12", "",
		"7", "2", "45", "", "3", "strict", "", "0",
		"0",
		"9", "6", "", "7", "", "0",
		"q",
	}, "\n") + "\n"
	app, out, errOut := newTestApp(t, input)
	runOK(t, app)

	if strings.Contains(out.String(), "Cloudflare DNS 管理") {
		t.Errorf("non-Cloudflare config menu exposed item 12:\n%s", out.String())
	}
	if !strings.Contains(errOut.String(), "无效输入") {
		t.Errorf("selecting hidden item 12 should report invalid input: %s", errOut.String())
	}
	if app.State.Timeout != 45 || app.State.UpstreamMode != "strict" {
		t.Errorf("settings menu state mismatch: %+v", app.State)
	}
	if !strings.Contains(out.String(), "# caddyctl") {
		t.Errorf("install menu item 6 did not print embedded skill doc")
	}
	skillPath := filepath.Join(app.Paths.Root, "etc/caddy/skill/SKILL.md")
	if _, err := os.Stat(skillPath); err != nil {
		t.Errorf("install menu item 7 did not install SKILL.md: %v", err)
	}
}

func TestInteractiveMenuRetriesInvalidChoiceAndExitsOnEOF(t *testing.T) {
	app, _, errOut := newTestApp(t, "invalid\n\n")
	runOK(t, app)
	if !strings.Contains(errOut.String(), "无效输入") {
		t.Fatalf("invalid choice was not reported: %s", errOut.String())
	}

	app, out, _ := newTestApp(t, "")
	runOK(t, app)
	if !strings.Contains(out.String(), "Caddy CLI 管理面板") {
		t.Fatal("EOF did not exit cleanly after rendering menu")
	}
}

func TestMenuRequiresRootWhenNotIsolated(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("当前以 root 运行，跳过非 root 拒绝校验")
	}
	t.Setenv("CADDYCTL_ROOT", "")
	app, err := New(strings.NewReader("0\n"), &bytesBuffer{}, &bytesBuffer{})
	if err != nil {
		t.Fatal(err)
	}
	runErr(t, app, "请用 root 或 sudo 运行", "menu")
	runErr(t, app, "请用 root 或 sudo 运行")
}
