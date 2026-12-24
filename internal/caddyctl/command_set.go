package caddyctl

import (
	"fmt"
	"strings"
)

type setFlags struct {
	query, port, path, root, target, allow string
	scheme, spa, stream                    *string
	dnsTLS, open, allowSeen                bool
	portSeen, pathSeen, rootSeen           bool
	targetSeen                             bool
}

func parseSetFlags(args []string, command string) (setFlags, error) {
	var result setFlags
	if len(args) == 0 {
		return result, fmt.Errorf("用法: c %s <域名> [参数]", command)
	}
	result.query = args[0]
	for i := 1; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--http", "--no-ssl":
			v := "http"
			result.scheme = &v
		case "--https":
			v := "https"
			result.scheme = &v
		case "--spa":
			v := "on"
			result.spa = &v
		case "--no-spa":
			v := "off"
			result.spa = &v
		case "--stream":
			v := "on"
			result.stream = &v
		case "--no-stream":
			v := "off"
			result.stream = &v
		case "--dns-only":
			result.dnsTLS = true
		case "--unsafe-open-proxy":
			result.open = true
		case "--port", "--path", "--root", "--target", "--allow":
			if i+1 >= len(args) {
				return result, fmt.Errorf("%s 需要参数", arg)
			}
			i++
			switch arg {
			case "--port":
				result.port, result.portSeen = args[i], true
			case "--path":
				result.path, result.pathSeen = args[i], true
			case "--root":
				result.root, result.rootSeen = args[i], true
			case "--target":
				result.target, result.targetSeen = args[i], true
			case "--allow":
				result.allow, result.allowSeen = args[i], true
			}
		default:
			return result, fmt.Errorf("未知 %s 参数: %s", command, arg)
		}
	}
	if result.open && result.allowSeen {
		return result, fmt.Errorf("--allow 与 --unsafe-open-proxy 不能同时使用")
	}
	if result.dnsTLS && result.scheme != nil && *result.scheme == "http" {
		return result, fmt.Errorf("--dns-only 不能与 --http 或 --no-ssl 同时使用")
	}
	return result, nil
}

func (flags setFlags) hasChanges() bool {
	return flags.scheme != nil || flags.spa != nil || flags.stream != nil || flags.dnsTLS || flags.open || flags.allowSeen ||
		flags.portSeen || flags.pathSeen || flags.rootSeen || flags.targetSeen
}

func (a *App) setSite(args []string) error {
	flags, err := parseSetFlags(args, "set")
	if err != nil {
		return err
	}
	site, err := a.findSite(flags.query)
	if err != nil {
		return err
	}
	switch site.Kind {
	case SiteStatic:
		return a.updateSite(site, flags, SiteStatic)
	case SiteEmby:
		return a.updateSite(site, flags, SiteEmby)
	case SiteRemote:
		return a.updateSite(site, flags, SiteRemote)
	case SiteGateway:
		return fmt.Errorf("该配置是通用反代网关，请使用 c set-gateway")
	case SiteProxy, SitePath:
		kind := site.Kind
		if flags.path != "" {
			if flags.path == "none" || flags.path == "off" || flags.path == "disable" {
				kind = SiteProxy
			} else {
				kind = SitePath
			}
		}
		return a.updateSite(site, flags, kind)
	default:
		return fmt.Errorf("无法修改未知类型站点")
	}
}

func (a *App) setStatic(args []string) error {
	flags, err := parseSetFlags(args, "set-static")
	if err != nil {
		return err
	}
	site, err := a.findSite(flags.query)
	if err != nil {
		return err
	}
	if site.Kind != SiteStatic {
		return fmt.Errorf("该配置不是静态站点: %s", flags.query)
	}
	return a.updateSite(site, flags, SiteStatic)
}

func (a *App) setEmby(args []string) error {
	flags, err := parseSetFlags(args, "set-emby")
	if err != nil {
		return err
	}
	site, err := a.findSite(flags.query)
	if err != nil {
		return err
	}
	if site.Kind != SiteEmby {
		return fmt.Errorf("该配置不是 Emby 固定反代: %s", flags.query)
	}
	return a.updateSite(site, flags, SiteEmby)
}

func (a *App) setGateway(args []string) error {
	flags, err := parseSetFlags(args, "set-gateway")
	if err != nil {
		return err
	}
	site, err := a.findSite(flags.query)
	if err != nil {
		return err
	}
	if site.Kind != SiteGateway {
		return fmt.Errorf("该配置不是通用反代网关: %s", flags.query)
	}
	return a.updateSite(site, flags, SiteGateway)
}

func (a *App) updateSite(site siteFile, flags setFlags, kind SiteKind) error {
	if !flags.hasChanges() {
		return fmt.Errorf("未提供任何修改参数")
	}
	if err := validateSetFlags(flags, kind); err != nil {
		return err
	}
	if flags.dnsTLS && !a.Cloudflare {
		return fmt.Errorf("--dns-only 需要安装包含 dns.providers.cloudflare 的 Cloudflare 版 Caddy")
	}
	opts, err := optionsFromSite(site)
	if err != nil {
		return err
	}
	opts, err = mergeSetFlags(opts, flags)
	if err != nil {
		return err
	}
	if kind == SiteProxy || kind == SitePath {
		if !validPort(opts.Port) {
			return fmt.Errorf("无法解析反代端口，请手工检查站点文件")
		}
	}
	if kind == SiteStatic && opts.Root == "" {
		return fmt.Errorf("无法解析静态目录")
	}
	if kind == SiteEmby && !validProxyTarget(opts.Target) {
		return fmt.Errorf("无法解析 Emby 目标")
	}
	if kind == SiteRemote && !validProxyTarget(opts.Target) {
		return fmt.Errorf("无法解析远程目标地址，请手工检查站点文件")
	}
	if kind == SiteGateway && len(opts.Allow) == 0 && !opts.UnsafeGateway {
		return fmt.Errorf("网关必须配置 allow-list 或显式开放代理")
	}
	block, err := renderSite(opts, kind)
	if err != nil {
		return err
	}
	extras := extractCustomDirectives(site.Data)
	if kind == SiteEmby || kind == SiteGateway || kind == SiteRemote {
		extras = whitelistCustomDirectives(extras)
	}
	if strings.TrimSpace(extras) != "" {
		block = injectCustomDirectives(block, extras)
		fmt.Fprintln(a.Out, "已保留站点自定义指令（header/basic_auth/log）")
	}
	if err := a.commitSite(site.Path, []byte(block)); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "已更新站点: %s\n", opts.Label)
	return nil
}

func validateSetFlags(flags setFlags, kind SiteKind) error {
	switch kind {
	case SiteProxy:
		if flags.rootSeen || flags.targetSeen || flags.spa != nil || flags.allowSeen || flags.open {
			return fmt.Errorf("反代站点仅支持 --port、--stream、--http、--https 和 --dns-only")
		}
	case SitePath:
		if flags.rootSeen || flags.targetSeen || flags.spa != nil || flags.allowSeen || flags.open || flags.stream != nil {
			return fmt.Errorf("路径反代仅支持 --port、--path、--http、--https 和 --dns-only")
		}
	case SiteRemote:
		if flags.portSeen || flags.pathSeen || flags.rootSeen || flags.spa != nil || flags.allowSeen || flags.open {
			return fmt.Errorf("远程反代仅支持 --target、--stream、--no-stream、--http、--https 和 --dns-only")
		}
	case SiteStatic:
		if flags.portSeen || flags.pathSeen || flags.targetSeen || flags.allowSeen || flags.open || flags.stream != nil {
			return fmt.Errorf("静态站点仅支持 --root、--spa、--no-spa、--http、--https 和 --dns-only")
		}
	case SiteEmby:
		if flags.portSeen || flags.pathSeen || flags.rootSeen || flags.spa != nil || flags.allowSeen || flags.open || flags.stream != nil {
			return fmt.Errorf("Emby 站点仅支持 --target、--http、--https 和 --dns-only（流式默认开启）")
		}
	case SiteGateway:
		if flags.portSeen || flags.pathSeen || flags.rootSeen || flags.targetSeen || flags.spa != nil || flags.stream != nil {
			return fmt.Errorf("网关仅支持 --allow、--unsafe-open-proxy、--http、--https 和 --dns-only")
		}
	}
	return nil
}

func mergeSetFlags(opts SiteOptions, flags setFlags) (SiteOptions, error) {
	if flags.scheme != nil {
		opts.Scheme = *flags.scheme
	}
	if opts.Scheme == "http" {
		opts.DNSTLS = false
	} else if flags.dnsTLS {
		opts.DNSTLS = true
	}
	if flags.portSeen {
		if !validPort(flags.port) {
			return opts, fmt.Errorf("端口不合法")
		}
		opts.Port = flags.port
	}
	if flags.pathSeen {
		switch flags.path {
		case "none", "off", "disable":
			opts.Path = ""
		default:
			flags.path = normalizePathPrefix(flags.path)
			if !validPathPrefix(flags.path) {
				return opts, fmt.Errorf("路径前缀不合法")
			}
			opts.Path = flags.path
		}
	}
	if flags.rootSeen {
		if !validStaticRoot(flags.root) {
			return opts, fmt.Errorf("静态目录不合法")
		}
		opts.Root = flags.root
	}
	if flags.targetSeen {
		if !strings.Contains(flags.target, "://") {
			flags.target = opts.Scheme + "://" + flags.target
		}
		if !validProxyTarget(flags.target) {
			return opts, fmt.Errorf("目标地址不合法")
		}
		opts.Target = flags.target
	}
	if flags.spa != nil {
		opts.SPA = *flags.spa == "on"
	}
	if flags.stream != nil {
		opts.Stream = *flags.stream == "on"
	}
	if flags.allowSeen {
		allow, err := parseGatewayAllow(flags.allow)
		if err != nil {
			return opts, err
		}
		opts.Allow, opts.UnsafeGateway = allow, false
	}
	if flags.open {
		opts.Allow, opts.UnsafeGateway = nil, true
	}
	return opts, nil
}
