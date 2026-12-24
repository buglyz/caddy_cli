package caddyctl

func (m *menuSession) modifyProxy() {
	label, ok := m.required("要修改的站点地址: ")
	if !ok {
		return
	}
	args := []string{"set", label}
	port, ok := m.read("新端口（留空保持）: ")
	if !ok {
		return
	}
	if port != "" {
		args = append(args, "--port", port)
	}
	path, ok := m.read("新路径前缀（留空保持，off 关闭路径反代）: ")
	if !ok {
		return
	}
	if path != "" {
		args = append(args, "--path", path)
	}
	if path == "" || path == "off" || path == "none" || path == "disable" {
		flag, flagOK := m.optionalToggleFlag("流式输出 [0=保持, 1=开启, 2=关闭]（默认 0）: ", "--stream", "--no-stream")
		if !flagOK {
			return
		}
		if flag != "" {
			args = append(args, flag)
		}
	}
	m.finishModify(args)
}

func (m *menuSession) modifyRemote() {
	label, ok := m.required("要修改的远程反代站点地址: ")
	if !ok {
		return
	}
	args := []string{"set", label}
	target, ok := m.read("新远程上游地址（留空保持）: ")
	if !ok {
		return
	}
	if target != "" {
		args = append(args, "--target", target)
	}
	flag, ok := m.optionalToggleFlag("流式输出 [0=保持, 1=开启, 2=关闭]（默认 0）: ", "--stream", "--no-stream")
	if !ok {
		return
	}
	if flag != "" {
		args = append(args, flag)
	}
	m.finishModify(args)
}

func (m *menuSession) modifyStatic() {
	label, ok := m.required("要修改的静态站点地址: ")
	if !ok {
		return
	}
	args := []string{"set-static", label}
	root, ok := m.read("新静态目录（留空保持）: ")
	if !ok {
		return
	}
	if root != "" {
		args = append(args, "--root", root)
	}
	flag, ok := m.optionalToggleFlag("SPA 模式 [0=保持, 1=启用, 2=关闭]（默认 0）: ", "--spa", "--no-spa")
	if !ok {
		return
	}
	if flag != "" {
		args = append(args, flag)
	}
	m.finishModify(args)
}

func (m *menuSession) modifyEmby() {
	label, ok := m.required("要修改的 Emby 站点地址: ")
	if !ok {
		return
	}
	args := []string{"set-emby", label}
	target, ok := m.read("新目标地址（留空保持）: ")
	if !ok {
		return
	}
	if target != "" {
		args = append(args, "--target", target)
	}
	m.finishModify(args)
}

func (m *menuSession) modifyGateway() {
	label, ok := m.required("要修改的网关地址: ")
	if !ok {
		return
	}
	args := []string{"set-gateway", label}
	allow, ok := m.read("新 allow-list（留空保持，输入 open 改为开放代理）: ")
	if !ok {
		return
	}
	if allow == "open" {
		confirmed, answered := m.yesNo("开放代理风险很高，确认继续？", false)
		if !answered || !confirmed {
			m.errln("错误: 已取消开放代理修改")
			return
		}
		args = append(args, "--unsafe-open-proxy")
	} else if allow != "" {
		args = append(args, "--allow", allow)
	}
	m.finishModify(args)
}

func (m *menuSession) finishModify(args []string) {
	proto, ok := m.optionalProtocolFlags()
	if !ok {
		return
	}
	if proto != "" {
		args = append(args, proto)
	}
	args, ok = m.appendOptionalDNSOnly(args)
	if !ok {
		return
	}
	if len(args) == 2 {
		m.outln("未提供修改，已取消")
		return
	}
	m.run(args...)
}

func (m *menuSession) toggleSite() {
	label, ok := m.required("站点地址: ")
	if !ok {
		return
	}
	action, ok := m.selectOption("操作 [1=启用, 2=禁用]: ", "", map[string]string{
		"1": "enable",
		"2": "disable",
	})
	if ok {
		m.run(action, label)
	}
}

func (m *menuSession) removeSite(command string) {
	label, ok := m.required("要删除的站点地址: ")
	if !ok {
		return
	}
	confirmed, ok := m.yesNo("确认删除 "+label+"？", false)
	if ok && confirmed {
		m.run(command, label)
	} else if ok {
		m.outln("已取消删除")
	}
}

func (m *menuSession) optionalProtocolFlags() (string, bool) {
	return m.selectOption("访问协议 [0=保持, 1=HTTPS, 2=HTTP]（默认 0）: ", "0", map[string]string{
		"0":     "",
		"1":     "--https",
		"https": "--https",
		"2":     "--http",
		"http":  "--http",
	})
}

func (m *menuSession) appendOptionalDNSOnly(args []string) ([]string, bool) {
	if !m.app.Cloudflare || containsArg(args, "--http") {
		return args, true
	}
	dnsOnly, ok := m.yesNo("是否启用 Cloudflare DNS-01？（否=保持当前设置）", false)
	if !ok {
		return nil, false
	}
	if dnsOnly {
		args = append(args, "--dns-only")
	}
	return args, true
}
