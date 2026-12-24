package caddyctl

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func (a *App) Run(args []string) error {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		a.help()
		return nil
	}
	if cmd == "" || cmd == "menu" {
		if cmd == "menu" && isHelpFlag(args) {
			_, _ = fmt.Fprintln(a.Out, "用法: c menu")
			return nil
		}
		if cmd == "menu" && len(args) > 0 {
			return fmt.Errorf("用法: c menu")
		}
		if os.Geteuid() != 0 && a.Paths.Root == "" {
			return fmt.Errorf("请用 root 或 sudo 运行，例如: sudo c")
		}
		if err := a.maybeAutoImportExistingConfig(); err != nil {
			_, _ = fmt.Fprintf(a.Err, "警告: 首次自动导入失败: %v\n", err)
		}
		return a.interactiveMenu()
	}
	spec, ok := commandIndex[cmd]
	if !ok {
		return fmt.Errorf("未知命令: %s", cmd)
	}
	if isHelpFlag(args) {
		return a.usageLine(cmd)
	}
	if spec.noArgs && len(args) > 0 {
		return fmt.Errorf("用法: c %s", cmd)
	}
	readOnly := spec.readOnly != nil && spec.readOnly(args)
	if !readOnly && os.Geteuid() != 0 && a.Paths.Root == "" {
		return fmt.Errorf("请用 root 或 sudo 运行，例如: sudo c")
	}
	if !readOnly {
		if err := a.ensureDirs(); err != nil {
			return err
		}
	}
	if err := a.loadState(); err != nil {
		return err
	}
	if autoImportEligible(cmd, args) {
		if err := a.maybeAutoImportExistingConfig(); err != nil {
			_, _ = fmt.Fprintf(a.Err, "警告: 首次自动导入失败: %v\n", err)
		}
	}
	return spec.handler(a, cmd, args)
}

func (a *App) runAddCommand(name string, args []string, fn func([]string) error) error {
	if len(args) == 0 {
		return a.usageLine(name)
	}
	return a.mutate(name, func() error { return fn(args) })
}

func (a *App) runSetCommand(cmd string, args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return a.usageLine(cmd)
	}
	if len(args) == 1 {
		return fmt.Errorf("用法: c %s <域名> [参数]", cmd)
	}
	return a.mutate(cmd, func() error { return a.setKind(args, cmd) })
}

func (a *App) runPromptedMutate(action, prompt string, args []string, fn func([]string) error) error {
	if len(args) == 0 {
		query, err := a.readRequiredInput(prompt)
		if err != nil {
			return err
		}
		args = []string{query}
	}
	return a.mutate(action, func() error { return fn(args) })
}

func (a *App) validateCommand() error {
	data, err := a.renderManaged()
	if err != nil {
		return err
	}
	if err := a.validate(data); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(a.Out, "配置校验通过")
	if err := a.assertManaged(); err != nil {
		_, _ = fmt.Fprintf(a.Out, "警告: %v\n", err)
	} else {
		_, _ = fmt.Fprintln(a.Out, "live Caddyfile 与 sites.d/globals.d 渲染一致")
	}
	return nil
}

func (a *App) configCommand() error {
	data, err := a.renderManaged()
	if err != nil {
		return err
	}
	_, err = a.Out.Write(data)
	return err
}

func (a *App) snapshotsCommand(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("用法: c snapshots [数量|all]")
	}
	limit := ""
	if len(args) > 0 {
		limit = args[0]
	}
	return a.listSnapshots(limit)
}

func (a *App) undoCommand(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("用法: c undo [快照ID]")
	}
	requested := "latest"
	if len(args) > 0 {
		requested = args[0]
	}
	return a.undo(requested)
}

func (a *App) certCheckCommand(args []string) error {
	if len(args) == 0 {
		domain, err := a.readRequiredInput("输入要诊断的域名: ")
		if err != nil {
			return err
		}
		args = []string{domain}
	}
	return a.certCheck(args)
}

func autoImportEligible(cmd string, args []string) bool {
	spec, ok := commandIndex[cmd]
	if !ok || spec.autoImport == nil {
		return true
	}
	return spec.autoImport(args)
}

func noArgCommand(cmd string) bool {
	spec, ok := commandIndex[cmd]
	return ok && spec.noArgs
}

func cloudflareReadOnly(cmd string, args []string) bool {
	spec, ok := commandIndex[cmd]
	return ok && spec.name == "cloudflare" && spec.readOnly != nil && spec.readOnly(args)
}

// skillReadOnly：`c skill`（打印内嵌手册）只读；`c skill install` 写文件需要 root。
func skillReadOnly(cmd string, args []string) bool {
	spec, ok := commandIndex[cmd]
	return ok && spec.name == "skill" && spec.readOnly != nil && spec.readOnly(args)
}

func readOnlyCommand(cmd string, args []string) bool {
	spec, ok := commandIndex[cmd]
	if !ok || spec.name == "cloudflare" || spec.name == "skill" || spec.readOnly == nil {
		return false
	}
	return spec.readOnly(args)
}

func knownCommand(cmd string) bool {
	_, ok := commandIndex[cmd]
	return ok
}

func (a *App) setTimeout(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("用法: c timeout [秒|default]")
	}
	if len(args) == 0 {
		_, _ = fmt.Fprintf(a.Out, "当前服务超时: %ds\n", a.State.Timeout)
		return nil
	}
	value := args[0]
	if value == "default" {
		value = strconv.Itoa(defaultTimeout)
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 600 {
		return fmt.Errorf("超时必须是 1-600 秒内的整数")
	}
	a.State.Timeout = n
	return a.saveState()
}

func (a *App) setUpstreamMode(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("用法: c upstream-mode [warn|strict]")
	}
	if len(args) == 0 {
		_, _ = fmt.Fprintf(a.Out, "当前上游健康检查模式: %s\n", a.State.UpstreamMode)
		return nil
	}
	if args[0] != "warn" && args[0] != "strict" {
		return fmt.Errorf("模式仅支持 warn 或 strict")
	}
	a.State.UpstreamMode = args[0]
	return a.saveState()
}

func (a *App) setEmail(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("用法: c email [邮箱]")
	}
	email := ""
	if len(args) > 0 {
		email = strings.TrimSpace(args[0])
	} else {
		_, _ = fmt.Fprint(a.Out, "请输入邮箱（回车清空）: ")
		scanner := bufio.NewScanner(a.In)
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				return fmt.Errorf("读取邮箱: %w", err)
			}
			return fmt.Errorf("未读取到邮箱输入")
		}
		email = strings.TrimSpace(scanner.Text())
	}
	if !validEmail(email) {
		return fmt.Errorf("邮箱格式不合法")
	}
	old := a.State.Email
	a.State.Email = email
	if err := a.saveState(); err != nil {
		return err
	}
	if err := a.apply(); err != nil {
		a.State.Email = old
		_ = a.saveState()
		return err
	}
	return nil
}

// setKind 按命令名分派到对应的 setXxx 处理器。
func (a *App) setKind(args []string, cmd string) error {
	switch cmd {
	case "set":
		return a.setSite(args)
	case "set-static":
		return a.setStatic(args)
	case "set-emby":
		return a.setEmby(args)
	case "set-gateway":
		return a.setGateway(args)
	}
	return fmt.Errorf("未知 set 命令: %s", cmd)
}

// usageLine 打印单命令用法；无专属用法时回退主帮助。
func (a *App) usageLine(cmd string) error {
	if usage, ok := commandUsage(cmd); ok {
		_, _ = fmt.Fprintln(a.Out, usage)
	} else {
		a.help()
	}
	return nil
}
