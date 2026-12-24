package caddyctl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func (a *App) importCommand(args []string) error {
	merge, force, source := false, false, a.Paths.Caddyfile
	var positional []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--merge":
			merge = true
		case "--force":
			force = true
		case "--":
			positional = append(positional, args[i+1:]...)
			i = len(args)
		default:
			if strings.HasPrefix(args[i], "--") {
				return fmt.Errorf("未知 import 参数: %s", args[i])
			}
			positional = append(positional, args[i])
		}
	}
	if len(positional) > 1 {
		return fmt.Errorf("用法: c import [--merge] [--force] [Caddyfile路径]")
	}
	if len(positional) == 1 {
		source = positional[0]
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("读取导入源: %w", err)
	}
	blocks, err := splitCaddyBlocks(string(data))
	if err != nil {
		return err
	}
	existing, err := a.allSites()
	if err != nil {
		return err
	}
	if len(existing) > 0 && !merge && !force && !truthy(os.Getenv("CADDYCTL_IMPORT_FORCE")) {
		return fmt.Errorf("已有 managed 站点；覆盖请加 --force，合并请加 --merge")
	}
	action := "import"
	if merge {
		action = "import-merge"
	}
	return a.mutate(action, func() error {
		return a.applyImportedBlocks(blocks, merge)
	})
}

func (a *App) applyImportedBlocks(blocks []caddyBlock, merge bool) error {
	sitesStage, err := os.MkdirTemp(filepath.Dir(a.Paths.Sites), ".caddyctl-import-sites-*")
	if err != nil {
		return err
	}
	globalsStage, err := os.MkdirTemp(filepath.Dir(a.Paths.Globals), ".caddyctl-import-globals-*")
	if err != nil {
		_ = os.RemoveAll(sitesStage)
		return err
	}
	items := []*restoreItem{
		{destination: a.Paths.Sites, stage: sitesStage},
		{destination: a.Paths.Globals, stage: globalsStage},
	}
	defer cleanupRestoreItems(items)
	if merge {
		if err := copyDir(a.Paths.Sites, sitesStage); err != nil {
			return err
		}
		if err := copyDir(a.Paths.Globals, globalsStage); err != nil {
			return err
		}
	}
	email := a.State.Email
	var globalLines []string
	for _, block := range blocks {
		if strings.HasPrefix(strings.TrimSpace(block.Header), "{") {
			body := strings.Split(block.Text, "\n")
			if len(body) > 2 {
				body = body[1 : len(body)-2]
			} else {
				body = nil
			}
			for _, line := range body {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "email ") {
					// renderManaged 用 quoteCaddy 包裹 email，导入需反转义，
					// 否则 caddyctl config 的输出无法被 import 回吃。
					email = unquoteCaddy(strings.TrimSpace(strings.TrimPrefix(trimmed, "email ")))
					continue
				}
				globalLines = append(globalLines, strings.TrimPrefix(line, "    "))
			}
			continue
		}
		name := slugHeader(block.Header)
		path := uniqueImportPath(sitesStage, name, block.Text, merge)
		if path == "" {
			return fmt.Errorf("导入站点去重冲突: 同名文件超过上限 (%s)", name)
		}
		if err := os.WriteFile(path, []byte(block.Text), 0o644); err != nil {
			return err
		}
	}
	if !validEmail(email) {
		return fmt.Errorf("导入的全局 email 不合法: %s", email)
	}
	if len(globalLines) > 0 {
		content := strings.TrimRight(strings.Join(globalLines, "\n"), "\n") + "\n"
		if err := os.WriteFile(filepath.Join(globalsStage, "00-imported.inc"), []byte(content), 0o644); err != nil {
			return err
		}
	}
	oldEmail := a.State.Email
	a.State.Email = email
	stateData, err := a.marshalState()
	if err != nil {
		a.State.Email = oldEmail
		return err
	}
	stateStage, err := writeTempFile(filepath.Dir(a.Paths.State), ".caddyctl-import-state-*", stateData, 0o644)
	if err != nil {
		a.State.Email = oldEmail
		return err
	}
	items = append(items, &restoreItem{destination: a.Paths.State, stage: stateStage})

	// 复用 restore.go 分阶段事务原子提交 sites.d、globals.d 与 state.conf。
	if err := beginRestoreItems(items); err != nil {
		a.State.Email = oldEmail
		return fmt.Errorf("替换导入配置失败: %w", err)
	}
	if err := a.apply(); err != nil {
		rollbackErr := rollbackRestoreItems(items)
		a.State.Email = oldEmail
		if rollbackErr != nil {
			return fmt.Errorf("%v；且回滚导入前状态失败: %w", err, rollbackErr)
		}
		return fmt.Errorf("导入配置应用失败，已回滚到导入前状态: %w", err)
	}
	if err := finalizeRestoreItems(items); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(a.Out, "导入完成")
	return nil
}

var importSlugRE = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func slugHeader(header string) string {
	header = strings.TrimSpace(strings.Split(header, "{")[0])
	// 剥离 scheme 前缀，保证 https://auto.fleey.de 与已存在的 auto.fleey.de.conf
	// 命中同一个文件，否则 merge 时会生成第二个站点文件导致 ambiguous definition。
	header = stripURLScheme(header)
	header = strings.ReplaceAll(header, ",", "_")
	header = strings.Trim(importSlugRE.ReplaceAllString(header, "_"), "_")
	if header == "" {
		return "site"
	}
	return header
}

func uniqueImportPath(dir, name, content string, overwrite bool) string {
	// merge 模式下同名站点直接覆盖（以导入源为准），避免创建 name-1.conf
	// 导致 caddy validate 报 ambiguous site definition。
	path := filepath.Join(dir, name+".conf")
	data, err := os.ReadFile(path)
	if overwrite && err == nil {
		return path
	}
	if errors.Is(err, os.ErrNotExist) || (err == nil && strings.TrimSpace(string(data)) == strings.TrimSpace(content)) {
		return path
	}
	// 非 merge 模式或内容不同的同名文件，用后缀去重
	for i := 1; i <= 1000; i++ {
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.conf", name, i))
		data, err = os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) || (err == nil && strings.TrimSpace(string(data)) == strings.TrimSpace(content)) {
			return path
		}
	}
	return ""
}
