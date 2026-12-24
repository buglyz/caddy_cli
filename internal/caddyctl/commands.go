package caddyctl

import "fmt"

type commandSpec struct {
	name       string
	aliases    []string
	usage      string
	aliasUsage map[string]string
	noArgs     bool
	readOnly   func(args []string) bool // nil 表示恒为写操作
	autoImport func(args []string) bool // nil 表示默认允许自动导入
	handler    func(a *App, cmd string, args []string) error
}

func alwaysReadOnly(_ []string) bool    { return true }
func noArgsReadOnly(args []string) bool { return len(args) == 0 }
func neverAutoImport(_ []string) bool   { return false }
func hasArgsAutoImport(args []string) bool {
	return len(args) > 0
}

func isCloudflareReadOnlyArgs(args []string) bool {
	return len(args) == 0 || args[0] == "" || args[0] == "status" || args[0] == "show" || args[0] == "check"
}

var commandRegistry = []commandSpec{
	{
		name: "list", aliases: []string{"ls"},
		usage: "用法: c list", noArgs: true, readOnly: alwaysReadOnly,
		handler: func(a *App, _ string, _ []string) error { return a.listSites(false) },
	},
	{
		name: "list-emby", aliases: []string{"emby-list"},
		usage: "用法: c list-emby", noArgs: true, readOnly: alwaysReadOnly,
		handler: func(a *App, _ string, _ []string) error { return a.listSites(true) },
	},
	{
		name:  "add",
		usage: "用法: c add <域名> <端口> [--path <前缀>] [--stream] 或 c add <域名> --target <URL> [--stream] [--http|--https] [--dns-only] [--skip-dns-check]",
		handler: func(a *App, _ string, args []string) error {
			return a.runAddCommand("add", args, a.addProxy)
		},
	},
	{
		name: "add-static", aliases: []string{"static"},
		usage:      "用法: c add-static <域名> <目录> [--spa] [--http|--https] [--dns-only] [--skip-dns-check]",
		aliasUsage: map[string]string{"static": "用法: c add-static <域名> <目录> [--spa]"},
		handler: func(a *App, _ string, args []string) error {
			return a.runAddCommand("add-static", args, a.addStatic)
		},
	},
	{
		name: "add-emby", aliases: []string{"emby"},
		usage:      "用法: c add-emby <域名> <目标> [--http|--https] [--dns-only] [--skip-dns-check]",
		aliasUsage: map[string]string{"emby": "用法: c add-emby <域名> <目标>"},
		handler: func(a *App, _ string, args []string) error {
			return a.runAddCommand("add-emby", args, a.addEmby)
		},
	},
	{
		name: "add-gateway", aliases: []string{"gateway"},
		usage:      "用法: c add-gateway <域名> --allow <host:port,...> [--unsafe-open-proxy] [--http|--https] [--dns-only] [--skip-dns-check]",
		aliasUsage: map[string]string{"gateway": "用法: c add-gateway <域名> --allow <host:port,...>"},
		handler: func(a *App, _ string, args []string) error {
			return a.runAddCommand("add-gateway", args, a.addGateway)
		},
	},
	{
		name:  "set",
		usage: "用法: c set <域名> [--port|--path|--root|--target|--stream|--no-stream|--spa|--no-spa|--http|--https|--dns-only]",
		handler: func(a *App, cmd string, args []string) error {
			return a.runSetCommand(cmd, args)
		},
	},
	{
		name:  "set-static",
		usage: "用法: c set-static <域名> [--root <目录>] [--spa|--no-spa] [--http|--https] [--dns-only]",
		handler: func(a *App, cmd string, args []string) error {
			return a.runSetCommand(cmd, args)
		},
	},
	{
		name:  "set-emby",
		usage: "用法: c set-emby <域名> [--target <地址>] [--http|--https] [--dns-only]",
		handler: func(a *App, cmd string, args []string) error {
			return a.runSetCommand(cmd, args)
		},
	},
	{
		name:  "set-gateway",
		usage: "用法: c set-gateway <域名> [--allow <列表>|--unsafe-open-proxy] [--http|--https] [--dns-only]",
		handler: func(a *App, cmd string, args []string) error {
			return a.runSetCommand(cmd, args)
		},
	},
	{
		name: "rm", aliases: []string{"del", "delete"},
		usage: "用法: c rm <域名>",
		handler: func(a *App, _ string, args []string) error {
			return a.runPromptedMutate("rm", "输入要删除的站点地址: ", args, a.removeSite)
		},
	},
	{
		name: "rm-emby", aliases: []string{"del-emby", "delete-emby"},
		usage: "用法: c rm-emby <域名>",
		handler: func(a *App, _ string, args []string) error {
			return a.runPromptedMutate("rm-emby", "输入要删除的 Emby 配置域名: ", args, a.removeEmbySite)
		},
	},
	{
		name:  "enable",
		usage: "用法: c enable <域名>",
		handler: func(a *App, cmd string, args []string) error {
			return a.runPromptedMutate(cmd, "输入要切换状态的站点地址: ", args, func(v []string) error { return a.toggleSite(v, true) })
		},
	},
	{
		name:  "disable",
		usage: "用法: c disable <域名>",
		handler: func(a *App, cmd string, args []string) error {
			return a.runPromptedMutate(cmd, "输入要切换状态的站点地址: ", args, func(v []string) error { return a.toggleSite(v, false) })
		},
	},
	{
		name:  "email",
		usage: "用法: c email [邮箱]",
		handler: func(a *App, _ string, args []string) error {
			return a.mutate("email", func() error { return a.setEmail(args) })
		},
	},
	{
		name:       "timeout",
		usage:      "用法: c timeout [秒|default]",
		readOnly:   noArgsReadOnly,
		autoImport: hasArgsAutoImport,
		handler: func(a *App, _ string, args []string) error {
			if len(args) == 0 {
				return a.setTimeout(args)
			}
			return a.mutate("timeout", func() error { return a.setTimeout(args) })
		},
	},
	{
		name:       "upstream-mode",
		usage:      "用法: c upstream-mode [warn|strict]",
		readOnly:   noArgsReadOnly,
		autoImport: hasArgsAutoImport,
		handler: func(a *App, _ string, args []string) error {
			if len(args) == 0 {
				return a.setUpstreamMode(args)
			}
			return a.mutate("upstream-mode", func() error { return a.setUpstreamMode(args) })
		},
	},
	{
		name: "validate", aliases: []string{"check"},
		usage: "用法: c validate", noArgs: true, readOnly: alwaysReadOnly,
		handler: func(a *App, _ string, _ []string) error { return a.validateCommand() },
	},
	{
		name: "apply", aliases: []string{"reload"},
		usage: "用法: c apply", noArgs: true,
		handler: func(a *App, _ string, _ []string) error { return a.mutate("apply", a.apply) },
	},
	{
		name: "config", aliases: []string{"cat"},
		usage: "用法: c config", noArgs: true, readOnly: alwaysReadOnly,
		handler: func(a *App, _ string, _ []string) error {
			data, err := a.renderManaged()
			if err != nil {
				return err
			}
			_, err = a.Out.Write(data)
			return err
		},
	},
	{
		name: "snapshots", aliases: []string{"snapshot"},
		usage: "用法: c snapshots [数量|all]", readOnly: alwaysReadOnly,
		handler: func(a *App, _ string, args []string) error {
			if len(args) > 1 {
				return fmt.Errorf("用法: c snapshots [数量|all]")
			}
			limit := ""
			if len(args) > 0 {
				limit = args[0]
			}
			return a.listSnapshots(limit)
		},
	},
	{
		name:  "undo",
		usage: "用法: c undo [快照ID]",
		handler: func(a *App, _ string, args []string) error {
			if len(args) > 1 {
				return fmt.Errorf("用法: c undo [快照ID]")
			}
			requested := "latest"
			if len(args) > 0 {
				requested = args[0]
			}
			return a.undo(requested)
		},
	},
	{
		name:  "start",
		usage: "用法: c start", noArgs: true,
		handler: func(a *App, cmd string, _ []string) error { return a.serviceCommand(cmd) },
	},
	{
		name:  "restart",
		usage: "用法: c restart", noArgs: true,
		handler: func(a *App, cmd string, _ []string) error { return a.serviceCommand(cmd) },
	},
	{
		name:  "stop",
		usage: "用法: c stop", noArgs: true,
		handler: func(a *App, cmd string, _ []string) error { return a.serviceCommand(cmd) },
	},
	{
		name:  "status",
		usage: "用法: c status", noArgs: true, readOnly: alwaysReadOnly,
		handler: func(a *App, _ string, _ []string) error { return a.serviceCommand("status") },
	},
	{
		name:  "logs",
		usage: "用法: c logs", noArgs: true, readOnly: alwaysReadOnly,
		handler: func(a *App, _ string, _ []string) error { return a.logs() },
	},
	{
		name: "doctor", aliases: []string{"check-env"},
		usage:      "用法: c doctor（别名 check-env）",
		aliasUsage: map[string]string{"check-env": "用法: c doctor"},
		noArgs:     true, readOnly: alwaysReadOnly,
		handler: func(a *App, _ string, _ []string) error { return a.doctor() },
	},
	{
		name:  "cert-check",
		usage: "用法: c cert-check <域名>", readOnly: alwaysReadOnly,
		handler: func(a *App, _ string, args []string) error {
			if len(args) == 0 {
				domain, err := a.readRequiredInput("输入要诊断的域名: ")
				if err != nil {
					return err
				}
				args = []string{domain}
			}
			return a.certCheck(args)
		},
	},
	{
		name:    "import",
		usage:   "用法: c import [--merge] [--force] [Caddyfile路径]",
		handler: func(a *App, _ string, args []string) error { return a.importCommand(args) },
	},
	{
		name: "cloudflare", aliases: []string{"cf"},
		usage:      "用法: c cloudflare set|check|remove",
		readOnly:   isCloudflareReadOnlyArgs,
		autoImport: neverAutoImport,
		handler:    func(a *App, _ string, args []string) error { return a.cloudflareCommand(args) },
	},
	{
		name:       "update",
		usage:      "用法: c update [--latest|--ref <release-tag>] [--binary]",
		autoImport: neverAutoImport,
		handler: func(a *App, _ string, args []string) error {
			return a.withLock(func() error { return a.updateCommand(args) })
		},
	},
	{
		name:       "install",
		usage:      "用法: c install [--cloudflare]",
		autoImport: neverAutoImport,
		handler: func(a *App, _ string, args []string) error {
			return a.withLock(func() error { return a.installCommand(args) })
		},
	},
	{
		name: "install-self", aliases: []string{"self-install"},
		usage: "用法: c install-self", noArgs: true, autoImport: neverAutoImport,
		handler: func(a *App, _ string, args []string) error {
			return a.withLock(func() error { return a.selfInstallCommand(args) })
		},
	},
	{
		name:  "skill",
		usage: "用法: c skill [install]",
		// 注：保持既有行为（方案 1.6 #1），skill 暂不排除 autoImport。
		readOnly: noArgsReadOnly,
		handler:  func(a *App, _ string, args []string) error { return a.skillCommand(args) },
	},
	{
		name: "version", aliases: []string{"--version"},
		usage: "用法: c version", noArgs: true, readOnly: alwaysReadOnly, autoImport: neverAutoImport,
		handler: func(a *App, _ string, _ []string) error {
			_, err := fmt.Fprintln(a.Out, Version)
			return err
		},
	},
}

var (
	commandIndex    = map[string]*commandSpec{}
	commandUsageMap = map[string]string{
		"help":   "用法: c help",
		"-h":     "用法: c help",
		"--help": "用法: c help",
	}
)

func init() {
	for i := range commandRegistry {
		spec := &commandRegistry[i]
		commandIndex[spec.name] = spec
		commandUsageMap[spec.name] = spec.usage
		for _, alias := range spec.aliases {
			commandIndex[alias] = spec
			if u, ok := spec.aliasUsage[alias]; ok {
				commandUsageMap[alias] = u
			} else {
				commandUsageMap[alias] = spec.usage
			}
		}
	}
}
