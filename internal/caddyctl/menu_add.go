package caddyctl

func (m *menuSession) addProxyLoop() {
	for {
		m.addProxy()
		cont, ok := m.yesNo("是否继续添加下一个站点？", false)
		if !ok || !cont {
			return
		}
	}
}

func (m *menuSession) addProxy() {
	label, ok := m.required("站点地址（如 example.com）: ")
	if !ok {
		return
	}
	mode, ok := m.selectOption("反代类型 [1=本机端口, 2=远程上游 URL]（默认 1）: ", "1", map[string]string{
		"1":      "local",
		"local":  "local",
		"2":      "remote",
		"remote": "remote",
	})
	if !ok {
		return
	}
	var args []string
	if mode == "remote" {
		target, readOK := m.required("远程上游地址（如 https://up.example.com）: ")
		if !readOK {
			return
		}
		args = []string{"add", label, "--target", target}
		stream, streamOK := m.yesNo("是否开启流式输出（flush_interval -1）？", false)
		if !streamOK {
			return
		}
		if stream {
			args = append(args, "--stream")
		}
	} else {
		port, readOK := m.required("本地端口: ")
		if !readOK {
			return
		}
		path, pathOK := m.read("路径前缀（留空为整站反代，如 /api）: ")
		if !pathOK {
			return
		}
		args = []string{"add", label, port}
		if path != "" {
			args = append(args, "--path", path)
		} else {
			stream, streamOK := m.yesNo("是否开启流式输出（flush_interval -1）？", false)
			if !streamOK {
				return
			}
			if stream {
				args = append(args, "--stream")
			}
		}
	}
	m.finishAdd(args)
}

func (m *menuSession) addStatic() {
	label, ok := m.required("站点地址（如 static.example.com）: ")
	if !ok {
		return
	}
	root, ok := m.required("静态目录路径: ")
	if !ok {
		return
	}
	args := []string{"add-static", label, root}
	spa, ok := m.yesNo("是否按单页应用启用 try_files /index.html？", false)
	if !ok {
		return
	}
	if spa {
		args = append(args, "--spa")
	}
	m.finishAdd(args)
}

func (m *menuSession) addEmby() {
	label, ok := m.required("请输入你的域名: ")
	if !ok {
		return
	}
	target, ok := m.required("目标 Emby 地址（如 https://emby.example.com:443）: ")
	if !ok {
		return
	}
	m.finishAdd([]string{"add-emby", label, target})
}

func (m *menuSession) addGateway() {
	label, ok := m.required("请输入网关域名: ")
	if !ok {
		return
	}
	allow, ok := m.read("允许的上游 host:port 列表（多个用逗号分隔）: ")
	if !ok {
		return
	}
	args := []string{"add-gateway", label}
	if allow == "" {
		open, answered := m.yesNo("未配置 allow-list 会创建开放代理，确认继续？", false)
		if !answered || !open {
			m.errln("错误: 已取消；网关默认必须配置 allow-list")
			return
		}
		args = append(args, "--unsafe-open-proxy")
	} else {
		args = append(args, "--allow", allow)
	}
	m.finishAdd(args)
}

func (m *menuSession) finishAdd(args []string) {
	proto, ok := m.protocolFlags()
	if !ok {
		return
	}
	args = append(args, proto)
	args, ok = m.addTLSAndDNSFlags(args)
	if ok {
		m.run(args...)
	}
}

func (m *menuSession) protocolFlags() (string, bool) {
	return m.selectOption("访问协议 [1=HTTPS, 2=HTTP]（默认 1）: ", "1", map[string]string{
		"1":     "--https",
		"https": "--https",
		"2":     "--http",
		"http":  "--http",
	})
}

func (m *menuSession) addTLSAndDNSFlags(args []string) ([]string, bool) {
	if m.app.Cloudflare && !containsArg(args, "--http") {
		dnsOnly, ok := m.yesNo("是否为此站点使用 Cloudflare DNS-01？", false)
		if !ok {
			return nil, false
		}
		if dnsOnly {
			args = append(args, "--dns-only")
		}
	}
	skip, ok := m.yesNo("是否跳过域名指向本机的 DNS 检查？", false)
	if !ok {
		return nil, false
	}
	if skip {
		args = append(args, "--skip-dns-check")
	}
	return args, true
}

func containsArg(args []string, wanted string) bool {
	for _, arg := range args {
		if arg == wanted {
			return true
		}
	}
	return false
}
