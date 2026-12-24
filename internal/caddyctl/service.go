package caddyctl

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func serviceBackend() string {
	if _, err := exec.LookPath("systemctl"); err == nil {
		return "systemd"
	}
	if _, err := exec.LookPath("rc-service"); err == nil {
		return "openrc"
	}
	return ""
}

func runServiceCommand(timeout int, backend, action string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if backend == "systemd" {
		args := []string{action, "caddy"}
		if action == "is-active" {
			args = append(args, "--quiet")
		}
		cmd = exec.CommandContext(ctx, "systemctl", args...)
	} else {
		if action == "is-active" {
			action = "status"
		}
		cmd = exec.CommandContext(ctx, "rc-service", "caddy", action)
	}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return fmt.Errorf("服务操作超时（%ds）", timeout)
	}
	if err != nil {
		return fmt.Errorf("%s: %s: %w", action, strings.TrimSpace(string(output)), err)
	}
	return nil
}

func (a *App) serviceCommand(action string) error {
	if a.Paths.Root != "" {
		return fmt.Errorf("CADDYCTL_ROOT 隔离模式不执行 Caddy 服务操作")
	}
	backend := serviceBackend()
	if backend == "" {
		return fmt.Errorf("未检测到 service manager")
	}
	if action == "status" {
		if backend == "systemd" {
			cmd := exec.Command("systemctl", "status", "caddy", "--no-pager")
			cmd.Stdout, cmd.Stderr = a.Out, a.Err
			return cmd.Run()
		}
		return runServiceCommand(a.State.Timeout, backend, "is-active")
	}
	return a.withLock(func() error { return runServiceCommand(a.State.Timeout, backend, action) })
}

func (a *App) logs() error {
	if a.Paths.Root == "" {
		if _, err := exec.LookPath("journalctl"); err == nil {
			cmd := exec.Command("journalctl", "-u", "caddy", "-n", "120", "--no-pager")
			cmd.Stdout, cmd.Stderr = a.Out, a.Err
			if err := cmd.Run(); err == nil {
				return nil
			} else {
				_, _ = fmt.Fprintf(a.Err, "警告: journalctl 查询失败,回退到日志文件: %v\n", err)
			}
		}
	}
	paths := []string{"/var/log/caddy.log", "/var/log/caddy/caddy.log"}
	for _, path := range paths {
		if a.Paths.Root != "" {
			path = filepath.Join(a.Paths.Root, strings.TrimPrefix(path, "/"))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
		if len(lines) > 120 {
			lines = lines[len(lines)-120:]
		}
		_, err = fmt.Fprintln(a.Out, strings.Join(lines, "\n"))
		return err
	}
	return fmt.Errorf("未检测到 Caddy 日志（无可用 journalctl 或日志文件）")
}
