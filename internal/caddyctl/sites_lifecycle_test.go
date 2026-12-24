package caddyctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddPathAndSetProxyPathSwitching(t *testing.T) {
	app, _, _ := newTestApp(t, "")
	runOK(t, app, "add", "api.example.com", "3001", "--path", "/api/", "--skip-dns-check")
	data := readSiteConf(t, app, "api.example.com")
	if detectSite(data) != SitePath {
		t.Fatalf("expected SitePath, got %q:\n%s", detectSite(data), data)
	}
	for _, want := range []string{`uri strip_prefix "/api"`, "reverse_proxy 127.0.0.1:3001", `respond "Not Found" 404`} {
		if !strings.Contains(data, want) {
			t.Errorf("path site missing %q:\n%s", want, data)
		}
	}

	// path 反代拒绝 --stream，非法路径前缀（含 /）拒绝。
	runErr(t, app, "路径反代不支持 --stream", "add", "s.example.com", "3002", "--path", "/api", "--stream")
	runErr(t, app, "路径前缀不合法", "add", "bad.example.com", "3002", "--path", "/")
	runErr(t, app, "路径反代仅支持", "set", "api.example.com", "--stream")

	// 更新路径前缀并切回普通 proxy。
	runOK(t, app, "set", "api.example.com", "--path", "/v2/*")
	data = readSiteConf(t, app, "api.example.com")
	if !strings.Contains(data, `uri strip_prefix "/v2"`) {
		t.Errorf("path prefix not updated:\n%s", data)
	}
	for _, off := range []string{"none", "off", "disable"} {
		runOK(t, app, "set", "api.example.com", "--path", "/sub")
		runOK(t, app, "set", "api.example.com", "--path", off)
		data = readSiteConf(t, app, "api.example.com")
		if detectSite(data) != SiteProxy || strings.Contains(data, "uri strip_prefix") {
			t.Fatalf("--path %s did not switch back to SiteProxy:\n%s", off, data)
		}
	}

	// 从普通 proxy 切换为 path。
	runOK(t, app, "set", "api.example.com", "--path", "/hook")
	data = readSiteConf(t, app, "api.example.com")
	if detectSite(data) != SitePath || !strings.Contains(data, `uri strip_prefix "/hook"`) {
		t.Fatalf("proxy -> path switch failed:\n%s", data)
	}
}

func TestSetGatewayAndStaticAndEmbyFlows(t *testing.T) {
	app, out, errOut := newTestApp(t, "")
	runOK(t, app, "add-gateway", "gate.example.com", "--allow", "a.example.com:443", "--skip-dns-check")
	runErr(t, app, "该配置是通用反代网关，请使用 c set-gateway", "set", "gate.example.com", "--allow", "b.example.com:80")
	runOK(t, app, "set-gateway", "gate.example.com", "--allow", "b.example.com:80,c.example.com:8443")
	data := readSiteConf(t, app, "gate.example.com")
	for _, want := range []string{"仅允许: b.example.com:80,c.example.com:8443", "redir_http_default_port_0", "httpProxyDefaultPort0", "to c.example.com:8443"} {
		if !strings.Contains(data, want) {
			t.Errorf("set-gateway missing %q:\n%s", want, data)
		}
	}

	// 切换至开放代理并切回 allow-list。
	runOK(t, app, "set-gateway", "gate.example.com", "--unsafe-open-proxy")
	data = readSiteConf(t, app, "gate.example.com")
	if !strings.Contains(data, "httpsProxyWithPort") {
		t.Errorf("unsafe open proxy routes missing:\n%s", data)
	}
	runOK(t, app, "set-gateway", "gate.example.com", "--allow", "a.example.com:443")
	data = readSiteConf(t, app, "gate.example.com")
	if !strings.Contains(data, "仅允许: a.example.com:443") {
		t.Errorf("failed to return from unsafe gateway:\n%s", data)
	}

	// 网关自定义指令白名单过滤（保留 header/basic_auth/log，丢弃 respond）。
	custom := strings.Replace(data, "    handle {", "    header X-Gate yes\n    foo_custom bar\n    handle {", 1)
	gatePath := filepath.Join(app.Paths.Sites, "gate.example.com.conf")
	if err := os.WriteFile(gatePath, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.apply(); err != nil {
		t.Fatal(err)
	}
	runOK(t, app, "set-gateway", "gate.example.com", "--http")
	data = readSiteConf(t, app, "gate.example.com")
	if !strings.Contains(data, "X-Gate yes") || strings.Contains(data, "foo_custom") || !strings.Contains(out.String(), "已保留站点自定义指令") {
		t.Errorf("gateway custom directive filtering mismatch:\n%s", data)
	}
	for _, bad := range [][]string{
		{"set-gateway", "gate.example.com", "--port", "3000"},
		{"set-gateway", "gate.example.com", "--stream"},
		{"set-gateway", "gate.example.com", "--root", "/srv/site"},
	} {
		runErr(t, app, "网关仅支持", bad...)
	}

	// 锁定现状（方案 1.6 #4）：损坏的 allow 注释会被 optionsFromSite 吞掉解析错误，延迟报错。
	broken := strings.Replace(readSiteConf(t, app, "gate.example.com"), "仅允许: a.example.com:443", "仅允许: invalid-no-port", 1)
	if err := os.WriteFile(gatePath, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.apply(); err != nil {
		t.Fatal(err)
	}
	runErr(t, app, "网关必须配置 allow-list 或显式开放代理", "set-gateway", "gate.example.com", "--https")

	// add-gateway 缺 --allow 与 --unsafe-open-proxy 时报错。
	runErr(t, app, "add-gateway 默认需要 --allow", "add-gateway", "empty.example.com", "--skip-dns-check")

	// set-static / set-emby 类型校验与 Emby 内网告警、HTTP 上游。
	runOK(t, app, "add-static", "static.example.com", "/srv/site", "--skip-dns-check")
	runOK(t, app, "set-static", "static.example.com", "--root", "/srv/new", "--spa", "--http")
	data = readSiteConf(t, app, "static.example.com")
	if !strings.Contains(data, `root * "/srv/new"`) || !strings.Contains(data, "try_files {path} /index.html") || !strings.Contains(data, "http://static.example.com") {
		t.Errorf("set-static failed:\n%s", data)
	}
	runOK(t, app, "set-static", "static.example.com", "--no-spa")
	if strings.Contains(readSiteConf(t, app, "static.example.com"), "try_files") {
		t.Error("--no-spa did not remove try_files")
	}
	runErr(t, app, "该配置不是静态站点", "set-static", "gate.example.com", "--spa")
	runErr(t, app, "该配置不是通用反代网关", "set-gateway", "static.example.com", "--unsafe-open-proxy")

	runOK(t, app, "add-emby", "emby.example.com", "http://10.0.0.5:8096", "--skip-dns-check")
	if !strings.Contains(errOut.String(), "内网/保留地址") {
		t.Errorf("expected private upstream warning:\n%s", errOut.String())
	}
	data = readSiteConf(t, app, "emby.example.com")
	if strings.Contains(data, "tls_insecure_skip_verify") || strings.Contains(data, "\n            tls\n") {
		t.Errorf("http emby upstream should not emit tls:\n%s", data)
	}
	runOK(t, app, "set-emby", "emby.example.com", "--target", "https://emby.remote.example.com:443")
	data = readSiteConf(t, app, "emby.example.com")
	if strings.Contains(data, "tls_insecure_skip_verify") || !strings.Contains(data, "\n            tls\n") {
		t.Errorf("domain https emby upstream should emit tls without insecure skip:\n%s", data)
	}
	runErr(t, app, "该配置不是 Emby 固定反代", "set-emby", "static.example.com", "--https")
	runErr(t, app, "站点地址不合法", "add-emby", "a.example.com,b.example.com", "http://10.0.0.5:8096")
}

func TestListSitesAndRmEmbyAndToggleEdges(t *testing.T) {
	app, out, _ := newTestApp(t, "")
	app.Cloudflare = true
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.Paths.Globals, "01-test.inc"), []byte("auto_https off\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, app, "add", "proxy.example.com", "3000", "--skip-dns-check")
	runOK(t, app, "add-emby", "emby.example.com", "https://10.0.0.5:8096", "--skip-dns-check")
	runOK(t, app, "add-gateway", "gate.example.com", "--allow", "emby.example.com:443", "--skip-dns-check")
	runOK(t, app, "disable", "emby.example.com")

	out.Reset()
	runOK(t, app, "list")
	for _, want := range []string{
		"===== 邮箱 =====", "<未设置>",
		"===== 全局片段 =====", "01-test.inc", "auto_https off",
		"===== 站点 =====", "proxy.example.com.conf", "gate.example.com.conf",
		"===== Cloudflare =====", "状态: 未配置",
		"===== 已禁用站点 =====", "emby.example.com.conf.disabled",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("list missing %q:\n%s", want, out.String())
		}
	}

	if err := os.WriteFile(app.Paths.CloudflareEnv, []byte("CLOUDFLARE_API_TOKEN=\"tok\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	runOK(t, app, "list")
	if !strings.Contains(out.String(), "状态: 已配置") {
		t.Errorf("list should report Cloudflare configured:\n%s", out.String())
	}

	out.Reset()
	runOK(t, app, "list-emby")
	for _, want := range []string{"===== Emby 配置 =====", "emby.example.com.conf.disabled", "禁用", "gate.example.com.conf"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("list-emby missing %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "proxy.example.com.conf") {
		t.Errorf("list-emby should exclude non-emby proxy:\n%s", out.String())
	}

	// rm-emby 拒绝普通站点，可删 Emby 和网关；禁用态 rm 不触发 apply。
	runErr(t, app, "该配置不是 Emby 或网关", "rm-emby", "proxy.example.com")
	runOK(t, app, "rm-emby", "emby.example.com")
	runOK(t, app, "rm-emby", "gate.example.com")
	out.Reset()
	runOK(t, app, "list-emby")
	if !strings.Contains(out.String(), "暂无") {
		t.Errorf("list-emby after removals should show 暂无:\n%s", out.String())
	}

	// toggleSite 边界：重复禁用、重复启用、目标文件冲突。
	runErr(t, app, "该站点已经是启用状态", "enable", "proxy.example.com")
	runOK(t, app, "disable", "proxy.example.com")
	runErr(t, app, "该站点已经是禁用状态", "disable", "proxy.example.com")
	conflict := filepath.Join(app.Paths.Sites, "proxy.example.com.conf")
	runOK(t, app, "enable", "proxy.example.com")
	if err := os.WriteFile(conflict+".disabled", []byte("dup"), 0o644); err != nil {
		t.Fatal(err)
	}
	runErr(t, app, "目标文件已存在", "disable", "proxy.example.com")
}

func TestFindSiteMatchingEdges(t *testing.T) {
	app, _, errOut := newTestApp(t, "")
	if err := app.ensureDirs(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.findSite("http://"); err == nil || !strings.Contains(err.Error(), "不能为空") {
		t.Fatalf("empty query error mismatch: %v", err)
	}
	if _, err := app.findSite("missing.example.com"); err == nil || !strings.Contains(err.Error(), "未找到") {
		t.Fatalf("missing query error mismatch: %v", err)
	}
	if err := os.WriteFile(filepath.Join(app.Paths.Sites, "one.conf"), []byte("a.example.com, b.example.com {\n    respond unique-marker\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.Paths.Sites, "two.conf"), []byte("c.example.com {\n    respond shared-token\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.Paths.Sites, "three.conf"), []byte("d.example.com {\n    respond shared-token\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 多标签顺序无关匹配。
	site, err := app.findSite("b.example.com,a.example.com")
	if err != nil || filepath.Base(site.Path) != "one.conf" {
		t.Fatalf("multi-label lookup failed: site=%v err=%v", site, err)
	}
	// 唯一模糊匹配打印警告。
	site, err = app.findSite("unique-marker")
	if err != nil || filepath.Base(site.Path) != "one.conf" || !strings.Contains(errOut.String(), "唯一模糊匹配") {
		t.Fatalf("fuzzy lookup failed: site=%v err=%v stderr=%s", site, err, errOut.String())
	}
	// 多重模糊匹配报错。
	if _, err := app.findSite("shared-token"); err == nil || !strings.Contains(err.Error(), "多个站点") {
		t.Fatalf("ambiguous fuzzy lookup error mismatch: %v", err)
	}
}

func TestRenderNormalizeUnquoteAndValidateEdges(t *testing.T) {
	if _, err := renderSite(SiteOptions{Label: "a.example.com"}, SiteUnknown); err == nil {
		t.Error("SiteUnknown should fail")
	}
	if _, err := renderSite(SiteOptions{Label: "a.example.com", Target: "https://"}, SiteRemote); err == nil {
		t.Error("empty remote host should fail")
	}
	if got := remoteHost("https://[::1]:8443"); got != "[::1]" {
		t.Errorf("remoteHost IPv6 = %q, want [::1]", got)
	}
	if got := remoteHost("://bad"); got != "" {
		t.Errorf("remoteHost invalid = %q, want empty", got)
	}
	if detectSite("a.example.com {\n    log\n}\n") != SiteUnknown {
		t.Error("expected SiteUnknown")
	}

	// normalizeCaddyfile：CRLF、CR、尾随空白与多空行折叠等价；实际内容差异不等价。
	a := normalizeCaddyfile([]byte("  \r\na.example.com {  \t\r\n\r\n\r\n\r\n    respond ok\r\n}  \r"))
	b := normalizeCaddyfile([]byte("a.example.com {\n\n    respond ok\n}\n"))
	if string(a) != string(b) {
		t.Errorf("normalizeCaddyfile mismatch:\n%q\nvs\n%q", a, b)
	}
	c := normalizeCaddyfile([]byte("a.example.com {\n\n    respond changed\n}\n"))
	if string(a) == string(c) {
		t.Error("normalizeCaddyfile collapsed real difference")
	}

	// quoteCaddy / unquoteCaddy 往返及现状边界（方案 1.6 #2）。
	for _, s := range []string{`/srv/site with spaces`, `a"b\c`, `trailing\`} {
		if got := unquoteCaddy(quoteCaddy(s)); got != s {
			t.Errorf("quote/unquote(%q) = %q", s, got)
		}
	}
	if got := unquoteCaddy(`bare`); got != "bare" {
		t.Errorf("unquote bare = %q", got)
	}
	if got := unquoteCaddy(`"a\x"`); got != `a\x` {
		t.Errorf("unquote current quirk for unknown escape = %q, want a\\x", got)
	}

	// validStaticRoot（含方案 1.6 #6：当前未做 filepath.Clean）。
	for _, tc := range []struct {
		root string
		want bool
	}{
		{"", false},
		{"/", false},
		{"/etc", false},
		{"/etc/passwd", false},
		{"/proc/1", false},
		{"/var/log/caddy", false},
		{"/srv/site\ninjected", false},
		{"/srv/site", true},
		{"/srv/site with spaces", true},
		{"/srv/../etc", true}, // 锁定现状：未做 filepath.Clean
	} {
		if got := validStaticRoot(tc.root); got != tc.want {
			t.Errorf("validStaticRoot(%q) = %v, want %v", tc.root, got, tc.want)
		}
	}

	// isPrivateHost / isIPHost（含方案 1.6 #6：域名当前区分大小写）。
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"localhost", true},
		{"LOCALHOST", false}, // 锁定现状：未转小写
		{"nas.local", true},
		{"127.0.0.1:8080", true},
		{"10.0.0.5", true},
		{"192.168.1.10", true},
		{"172.16.0.1", true},
		{"169.254.169.254", true},
		{"0.0.0.0", true},
		{"::1", true},
		{"8.8.8.8", false},
		{"example.com", false},
	} {
		if got := isPrivateHost(tc.host); got != tc.want {
			t.Errorf("isPrivateHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
	for _, tc := range []struct {
		target string
		want   bool
	}{
		{"https://10.0.0.5:8096", true},
		{"https://[::1]:8096", true},
		{"https://emby.example.com:443", false},
		{"://bad", false},
	} {
		if got := isIPHost(tc.target); got != tc.want {
			t.Errorf("isIPHost(%q) = %v, want %v", tc.target, got, tc.want)
		}
	}

	if _, err := parseGatewayAllow(" , "); err == nil {
		t.Error("empty gateway allow should fail")
	}
	if _, err := parseGatewayAllow("host:0"); err == nil {
		t.Error("port 0 gateway allow should fail")
	}
	if _, err := parseGatewayAllow("[::1]:8096"); err == nil {
		t.Error("current gatewayRE rejects bracketed IPv6 host:port")
	}
}
