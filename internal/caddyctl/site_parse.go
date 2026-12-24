package caddyctl

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	headerUpHostRE          = regexp.MustCompile(`(?m)^\s*header_up Host\s+(\S+)`)
	fileServerRE            = regexp.MustCompile(`(?m)^\s*file_server(?:\s|$)`)
	pathMatcherRE           = regexp.MustCompile(`(?m)^\s*@path_.* path `)
	reverseProxyDirectiveRE = regexp.MustCompile(`(?m)^\s*reverse_proxy `)
	reverseProxyTargetRE    = regexp.MustCompile(`(?m)^\s*reverse_proxy\s+([^\s{]+)`)
	uriStripPrefixRE        = regexp.MustCompile(`(?m)^\s*uri strip_prefix\s+(\S+)`)
	staticRootRE            = regexp.MustCompile(`(?m)^\s*root \*\s+(?:"((?:\\.|[^"])*)"|(\S+))`)
	gatewayAllowCommentRE   = regexp.MustCompile(`(?m)^# 上游限制: 仅允许: (.+)$`)
	templateDirectiveRE     = regexp.MustCompile(`^(?:encode\b|reverse_proxy\b|uri\s+strip_prefix\b|tls\b|file_server\b|try_files\b|root\s+\*|request_body\b|route\b|respond\b|@path_|handle\b|rewrite\b|transport\b|header_up\s+(?:Host|X-Real-IP)\b|header_down\b|flush_interval\b|to\b)`)
)

func detectSite(data string) SiteKind {
	switch {
	// 注释可能被 import 重写丢弃，网关同时按内容特征（path_regexp 动态回源匹配器）识别。
	case strings.Contains(data, "通用反代网关") || strings.Contains(data, "path_regexp"):
		return SiteGateway
	case fileServerRE.MatchString(data):
		return SiteStatic
	case strings.Contains(data, "uri strip_prefix") && pathMatcherRE.MatchString(data):
		return SitePath
	case strings.Contains(data, "tls_server_name"):
		return SiteRemote
	case strings.Contains(data, "header_up Host {upstream_hostport}"):
		return SiteEmby
	case headerUpHostRE.MatchString(data):
		return SiteRemote
	case reverseProxyDirectiveRE.MatchString(data):
		return SiteProxy
	default:
		return SiteUnknown
	}
}

func optionsFromSite(site siteFile) (SiteOptions, error) {
	opts := SiteOptions{Scheme: siteScheme(site.Data), DNSTLS: strings.Contains(site.Data, "dns cloudflare")}
	if len(site.Labels) == 0 {
		return opts, fmt.Errorf("无法解析站点标签")
	}
	opts.Label = strings.Join(site.Labels, ", ")
	if opts.Scheme == "http" {
		opts.Scheme, opts.DNSTLS = "http", false
	}
	if match := reverseProxyTargetRE.FindStringSubmatch(site.Data); len(match) > 1 {
		// 渲染时目标值经 quoteCaddy 包裹（如 "https://host"），解析需反转义，
		// 否则 set 不带 --target 时会把带引号的值原样写回。
		opts.Target = unquoteCaddy(match[1])
		hostport := stripURLScheme(opts.Target)
		hostport = strings.Split(hostport, "/")[0]
		if index := strings.LastIndex(hostport, ":"); index >= 0 {
			opts.Port = hostport[index+1:]
		}
	}
	if match := uriStripPrefixRE.FindStringSubmatch(site.Data); len(match) > 1 {
		// 渲染时路径经 quoteCaddy 包裹，解析需反转义（与 Target 同理）。
		opts.Path = unquoteCaddy(match[1])
	}
	if match := staticRootRE.FindStringSubmatch(site.Data); len(match) > 2 {
		opts.Root = match[1]
		if opts.Root == "" {
			opts.Root = match[2]
		}
		opts.Root = strings.ReplaceAll(strings.ReplaceAll(opts.Root, `\"`, `"`), `\\`, `\`)
	}
	opts.SPA = strings.Contains(site.Data, "try_files {path} /index.html")
	opts.Stream = strings.Contains(site.Data, "flush_interval -1")
	if site.Kind == SiteGateway {
		if match := gatewayAllowCommentRE.FindStringSubmatch(site.Data); len(match) > 1 {
			opts.Allow, _ = parseGatewayAllow(strings.TrimSpace(match[1]))
		} else {
			opts.UnsafeGateway = true
		}
	}
	return opts, nil
}

func siteScheme(data string) string {
	match := siteHeaderRE.FindStringSubmatch(data)
	if len(match) > 1 {
		for _, label := range strings.Split(match[1], ",") {
			if strings.HasPrefix(strings.TrimSpace(label), "http://") {
				return "http"
			}
		}
	}
	return "https"
}

// normalizeCaddyfile 规范化 Caddyfile 内容用于一致性比较。
// 统一换行为 \n，去除每行尾部空白与首尾空白，折叠连续空行为单个空行。
// 这样 assertManaged 不会因为无关的空白/换行差异（如 caddy fmt、手动编辑）
// 误判为"不一致"，但仍能捕获真实的配置内容差异。
func normalizeCaddyfile(data []byte) []byte {
	// 统一换行
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	var out []string
	for _, line := range lines {
		// 去除每行尾部空白（含尾部注释外的多余空格）
		out = append(out, strings.TrimRight(line, " \t"))
	}
	// 折叠连续空行为单个空行，并去除首尾空白
	joined := strings.Join(out, "\n")
	// 折叠 3+ 换行为 2 换行（即最多一个空行）
	for strings.Contains(joined, "\n\n\n") {
		joined = strings.ReplaceAll(joined, "\n\n\n", "\n\n")
	}
	return []byte(strings.TrimSpace(joined))
}

func extractCustomDirectives(data string) string {
	// 使用 caddyLexer 正确解析引号/注释,避免缩进启发式。
	// 只提取站点块(depth=1)中非模板指令的行及其嵌套块。
	lines := strings.Split(data, "\n")
	if len(lines) < 3 {
		return ""
	}
	var lexer caddyLexer
	depth := 0
	var out []string
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		clean := lexer.code(line)
		trimmed := strings.TrimSpace(clean)
		delta := strings.Count(clean, "{") - strings.Count(clean, "}")
		before := depth
		depth += delta
		if trimmed == "" || trimmed == "}" || before == 0 {
			continue
		}
		if before == 1 && !templateDirectiveRE.MatchString(trimmed) {
			// 非模板指令:收集该行及其后续嵌套块,直到站点块外。
			out = append(out, line)
			for depth > 1 && i+1 < len(lines) {
				i++
				nested := lines[i]
				out = append(out, nested)
				nestedClean := lexer.code(nested)
				depth += strings.Count(nestedClean, "{") - strings.Count(nestedClean, "}")
			}
			continue
		}
	}
	return strings.Join(out, "\n")
}

func whitelistCustomDirectives(extras string) string {
	// 同样使用 caddyLexer 追踪引号,避免块内引号含 { } 时深度计数错乱。
	var lexer caddyLexer
	var out []string
	lines := strings.Split(extras, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		clean := lexer.code(line)
		trimmed := strings.TrimSpace(clean)
		if strings.HasPrefix(trimmed, "header ") || strings.HasPrefix(trimmed, "basic_auth ") ||
			strings.HasPrefix(trimmed, "basicauth ") || strings.HasPrefix(trimmed, "log ") {
			out = append(out, line)
			depth := strings.Count(clean, "{") - strings.Count(clean, "}")
			for depth > 0 && i+1 < len(lines) {
				i++
				nested := lines[i]
				out = append(out, nested)
				depth += strings.Count(lexer.code(nested), "{") - strings.Count(lexer.code(nested), "}")
			}
		}
	}
	return strings.Join(out, "\n")
}

func injectCustomDirectives(block, extras string) string {
	trimmed := strings.TrimRight(block, "\n")
	index := strings.LastIndex(trimmed, "}")
	if index < 0 {
		return block
	}
	return trimmed[:index] + strings.TrimRight(extras, "\n") + "\n" + trimmed[index:] + "\n"
}
