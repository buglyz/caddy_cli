package caddyctl

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (a *App) listSites(embyOnly bool) error {
	sites, err := a.allSites()
	if err != nil {
		return err
	}
	if !embyOnly {
		_, _ = fmt.Fprintln(a.Out, "===== 邮箱 =====")
		_, _ = fmt.Fprintln(a.Out, valueOr(a.State.Email, "<未设置>"))
		_, _ = fmt.Fprintln(a.Out, "\n===== 全局片段 =====")
		globals, globErr := matchingFiles(a.Paths.Globals, "*.inc")
		if globErr != nil {
			return globErr
		}
		if len(globals) == 0 {
			_, _ = fmt.Fprintln(a.Out, "暂无")
		}
		for _, path := range globals {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			_, _ = fmt.Fprintf(a.Out, "---- %s ----\n%s\n", filepath.Base(path), firstLines(string(data), 80))
		}
		_, _ = fmt.Fprintln(a.Out, "\n===== 站点 =====")
	} else {
		_, _ = fmt.Fprintln(a.Out, "===== Emby 配置 =====")
	}
	found, disabledFound := false, false
	for _, site := range sites {
		if embyOnly && site.Kind != SiteEmby && site.Kind != SiteGateway {
			continue
		}
		if !embyOnly && !site.Enabled {
			continue
		}
		status := map[bool]string{true: "启用", false: "禁用"}[site.Enabled]
		_, _ = fmt.Fprintf(a.Out, "---- %s [%s / %s] ----\n%s\n", filepath.Base(site.Path), site.Kind, status, site.Data)
		found = true
	}
	if !found {
		_, _ = fmt.Fprintln(a.Out, "暂无")
	}
	if !embyOnly {
		if a.Cloudflare {
			_, _ = fmt.Fprintln(a.Out, "\n===== Cloudflare =====")
			if _, err := os.Stat(a.Paths.CloudflareEnv); err == nil {
				_, _ = fmt.Fprintln(a.Out, "状态: 已配置")
			} else {
				_, _ = fmt.Fprintln(a.Out, "状态: 未配置")
			}
		}
		_, _ = fmt.Fprintln(a.Out, "\n===== 已禁用站点 =====")
		for _, site := range sites {
			if site.Enabled {
				continue
			}
			_, _ = fmt.Fprintf(a.Out, "---- %s [%s / 禁用] ----\n%s\n", filepath.Base(site.Path), site.Kind, site.Data)
			disabledFound = true
		}
		if !disabledFound {
			_, _ = fmt.Fprintln(a.Out, "暂无")
		}
	}
	return nil
}

func firstLines(data string, limit int) string {
	lines := strings.Split(strings.TrimRight(data, "\n"), "\n")
	if len(lines) > limit {
		lines = lines[:limit]
	}
	return strings.Join(lines, "\n")
}

func (a *App) removeSite(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("用法: c rm <域名>")
	}
	site, err := a.findSite(args[0])
	if err != nil {
		return err
	}
	if err := a.removeSiteFile(site); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.Out, "已删除: %s\n", args[0])
	return nil
}

func (a *App) removeEmbySite(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("用法: c rm-emby <域名>")
	}
	site, err := a.findSite(args[0])
	if err != nil {
		return err
	}
	if site.Kind != SiteEmby && site.Kind != SiteGateway {
		return fmt.Errorf("该配置不是 Emby 或网关: %s", args[0])
	}
	if err := a.removeSiteFile(site); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(a.Out, "已删除: %s\n", args[0])
	return nil
}

func (a *App) toggleSite(args []string, enable bool) error {
	if len(args) != 1 {
		return fmt.Errorf("用法: c %s <域名>", map[bool]string{true: "enable", false: "disable"}[enable])
	}
	site, err := a.findSite(args[0])
	if err != nil {
		return err
	}
	if site.Enabled == enable {
		return fmt.Errorf("该站点已经是%s状态", map[bool]string{true: "启用", false: "禁用"}[enable])
	}
	target := strings.TrimSuffix(site.Path, ".disabled")
	if !enable {
		target = site.Path + ".disabled"
	}
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("目标文件已存在: %s", target) // err==nil 分支，无底层错误可链
	}
	if err := os.Rename(site.Path, target); err != nil {
		return err
	}
	if err := a.apply(); err != nil {
		_ = os.Rename(target, site.Path)
		return fmt.Errorf("应用失败，已回滚状态切换: %w", err)
	}
	_, _ = fmt.Fprintf(a.Out, "已%s: %s\n", map[bool]string{true: "启用", false: "禁用"}[enable], args[0])
	return nil
}
