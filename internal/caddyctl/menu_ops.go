package caddyctl

func (m *menuSession) validateAndApply() {
	if m.run("validate") {
		m.run("apply")
	}
}

func (m *menuSession) setEmailPrompt() {
	value, ok := m.read("邮箱（回车清空）: ")
	if ok {
		m.run("email", value)
	}
}

func (m *menuSession) setTimeoutPrompt() {
	value, ok := m.required("超时秒数（1-600，default 恢复默认）: ")
	if ok {
		m.run("timeout", value)
	}
}

func (m *menuSession) setUpstreamModePrompt() {
	value, ok := m.required("模式（warn 或 strict）: ")
	if ok {
		m.run("upstream-mode", value)
	}
}

func (m *menuSession) importConfig(merge bool) {
	path, ok := m.read("Caddyfile 路径（留空使用当前 Caddyfile）: ")
	if !ok {
		return
	}
	args := []string{"import"}
	if merge {
		args = append(args, "--merge")
	} else {
		confirmed, answered := m.yesNo("替换导入会重建 managed 目录，确认继续？", false)
		if !answered || !confirmed {
			m.outln("已取消导入")
			return
		}
		args = append(args, "--force")
	}
	if path != "" {
		args = append(args, path)
	}
	m.run(args...)
}

func (m *menuSession) certCheckPrompt() {
	domain, ok := m.required("要诊断的域名: ")
	if ok {
		m.run("cert-check", domain)
	}
}

func (m *menuSession) snapshotsPrompt() {
	limit, ok := m.read("数量（默认 20，all 为全部）: ")
	if !ok {
		return
	}
	if limit == "" {
		limit = "20"
	}
	m.run("snapshots", limit)
}

func (m *menuSession) undoSnapshot() {
	id, ok := m.read("快照 ID（留空为 latest）: ")
	if !ok {
		return
	}
	confirmed, ok := m.yesNo("回滚会替换当前 managed 配置，确认继续？", false)
	if !ok || !confirmed {
		m.outln("已取消回滚")
		return
	}
	if id == "" {
		id = "latest"
	}
	m.run("undo", id)
}

func (m *menuSession) updateRefPrompt() {
	version, ok := m.required("Release tag（如 v0.1.0）: ")
	if ok {
		m.run("update", "--ref", version)
	}
}

func (m *menuSession) updateBinaryPrompt() {
	confirmed, answered := m.yesNo("将更新 Caddy 二进制但不自动重启服务，确认继续？", false)
	if answered && confirmed {
		m.run("update", "--latest", "--binary")
	}
}

func (m *menuSession) cloudflareSetToken() {
	token, ok := m.required("Cloudflare API Token: ")
	if ok {
		m.runWithInput(token+"\n", "cloudflare", "set")
	}
}

func (m *menuSession) cloudflareRemove() {
	confirmed, answered := m.yesNo("确认删除 Cloudflare Token？", false)
	if answered && confirmed {
		m.run("cloudflare", "remove")
	}
}
