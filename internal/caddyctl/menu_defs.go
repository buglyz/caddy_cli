package caddyctl

func (m *menuSession) mainMenuDef() menuDef {
	return menuDef{
		title:     "Caddy CLI 管理面板",
		footer:    "============================",
		exitLabel: "退出",
		exitKeys:  []string{"0", "q", "quit", "exit"},
		sections: []menuSection{
			{
				heading: "快速操作",
				spacer:  true,
				items: []menuItem{
					{key: "1", label: "添加反向代理", action: m.addProxyLoop},
					{key: "2", label: "查看所有站点状态", action: func() { m.run("list") }},
					{key: "3", label: "重启 Caddy 服务", action: func() { m.run("restart") }},
					{key: "4", label: "查看最近日志", action: func() { m.run("logs") }},
				},
			},
			{
				heading: "站点管理",
				spacer:  true,
				items: []menuItem{
					{key: "5", label: "站点管理", noPause: true, action: func() { m.runMenu(m.sitesMenuDef()) }},
					{key: "6", label: "Emby 专用管理", noPause: true, action: func() { m.runMenu(m.embyMenuDef()) }},
				},
			},
			{
				heading: "系统管理",
				spacer:  true,
				items: []menuItem{
					{key: "7", label: "服务与配置", noPause: true, action: func() { m.runMenu(m.configMenuDef()) }},
					{key: "8", label: "诊断与维护", noPause: true, action: func() { m.runMenu(m.diagnosticsMenuDef()) }},
					{key: "9", label: "安装与更新", noPause: true, action: func() { m.runMenu(m.installMenuDef()) }},
				},
			},
		},
	}
}

func (m *menuSession) sitesMenuDef() menuDef {
	return menuDef{
		title: "站点管理",
		sections: []menuSection{
			{
				heading: "查看",
				items: []menuItem{
					{key: "1", label: "查看所有站点", action: func() { m.run("list") }},
				},
			},
			{
				heading: "添加站点",
				spacer:  true,
				items: []menuItem{
					{key: "2", label: "添加反向代理", action: m.addProxy},
					{key: "3", label: "添加静态网站", action: m.addStatic},
				},
			},
			{
				heading: "管理站点",
				spacer:  true,
				items: []menuItem{
					{key: "4", label: "修改站点配置", noPause: true, action: func() { m.runMenu(m.modifySitesMenuDef()) }},
					{key: "5", label: "启用/禁用站点", action: m.toggleSite},
					{key: "6", label: "删除站点", action: func() { m.removeSite("rm") }},
				},
			},
		},
	}
}

func (m *menuSession) modifySitesMenuDef() menuDef {
	return menuDef{
		title:  "修改普通站点",
		footer: "==========================",
		sections: []menuSection{
			{
				heading: "站点类型",
				items: []menuItem{
					{key: "1", label: "修改反代 / 路径反代", action: m.modifyProxy},
					{key: "2", label: "修改静态网站", action: m.modifyStatic},
					{key: "3", label: "修改远程上游反代", action: m.modifyRemote},
				},
			},
		},
	}
}

func (m *menuSession) embyMenuDef() menuDef {
	return menuDef{
		title: "Emby 专用管理",
		sections: []menuSection{
			{
				heading: "查看",
				items: []menuItem{
					{key: "1", label: "查看 Emby 配置", action: func() { m.run("list-emby") }},
				},
			},
			{
				heading: "添加",
				spacer:  true,
				items: []menuItem{
					{key: "2", label: "添加固定反代", action: m.addEmby},
					{key: "3", label: "添加通用网关", action: m.addGateway},
				},
			},
			{
				heading: "管理",
				spacer:  true,
				items: []menuItem{
					{key: "4", label: "修改配置", noPause: true, action: func() { m.runMenu(m.modifyEmbyMenuDef()) }},
					{key: "5", label: "删除配置", action: func() { m.removeSite("rm-emby") }},
				},
			},
		},
	}
}

func (m *menuSession) modifyEmbyMenuDef() menuDef {
	return menuDef{
		title:  "修改 Emby / 网关",
		footer: "==============================",
		sections: []menuSection{
			{
				heading: "站点类型",
				items: []menuItem{
					{key: "1", label: "修改 Emby 固定反代", action: m.modifyEmby},
					{key: "2", label: "修改通用反代网关", action: m.modifyGateway},
				},
			},
		},
	}
}

func (m *menuSession) configMenuDef() menuDef {
	return menuDef{
		title: "服务与配置",
		sections: []menuSection{
			{
				heading: "服务控制",
				spacer:  true,
				items: []menuItem{
					{key: "1", label: "启动 Caddy", action: func() { m.run("start") }},
					{key: "2", label: "重启 Caddy", action: func() { m.run("restart") }},
					{key: "3", label: "停止 Caddy", action: func() { m.run("stop") }},
					{key: "4", label: "查看服务状态", action: func() { m.run("status") }},
				},
			},
			{
				heading: "配置管理",
				spacer:  true,
				items: []menuItem{
					{key: "5", label: "查看当前配置", action: func() { m.run("config") }},
					{key: "6", label: "校验并应用配置", action: m.validateAndApply},
					{key: "7", label: "配置设置（邮箱/超时/上游）", noPause: true, action: func() { m.runMenu(m.settingsMenuDef()) }},
				},
			},
			{
				heading: "高级操作",
				spacer:  true,
				items: []menuItem{
					{key: "8", label: "导入现有配置", action: func() { m.importConfig(false) }},
					{key: "9", label: "合并导入配置", action: func() { m.importConfig(true) }},
					{key: "10", label: "仅校验配置", action: func() { m.run("validate") }},
					{key: "11", label: "仅应用配置（reload）", action: func() { m.run("apply") }},
					{
						key:     "12",
						label:   "Cloudflare DNS 管理",
						visible: func() bool { return m.app.Cloudflare },
						noPause: true,
						action:  func() { m.runMenu(m.cloudflareMenuDef()) },
					},
				},
			},
		},
	}
}

func (m *menuSession) settingsMenuDef() menuDef {
	return menuDef{
		title: "配置设置",
		sections: []menuSection{
			{
				items: []menuItem{
					{key: "1", label: "设置 ACME 邮箱", action: m.setEmailPrompt},
					{key: "2", label: "设置服务超时", action: m.setTimeoutPrompt},
					{key: "3", label: "设置上游检查模式", action: m.setUpstreamModePrompt},
				},
			},
		},
	}
}

func (m *menuSession) diagnosticsMenuDef() menuDef {
	return menuDef{
		title: "诊断与维护",
		sections: []menuSection{
			{
				heading: "诊断工具",
				spacer:  true,
				items: []menuItem{
					{key: "1", label: "环境检查（doctor）", action: func() { m.run("doctor") }},
					{key: "2", label: "查看 Caddy 日志", action: func() { m.run("logs") }},
					{key: "3", label: "证书诊断", action: m.certCheckPrompt},
				},
			},
			{
				heading: "备份回滚",
				spacer:  true,
				items: []menuItem{
					{key: "4", label: "查看回滚快照", action: m.snapshotsPrompt},
					{key: "5", label: "回滚到上一步", action: m.undoSnapshot},
				},
			},
		},
	}
}

func (m *menuSession) installMenuDef() menuDef {
	return menuDef{
		title:  "安装与更新",
		footer: "========================",
		sections: []menuSection{
			{
				items: []menuItem{
					{key: "1", label: "安装/初始化 Caddy", action: func() { m.run("install") }},
					{key: "2", label: "安装本机 CLI（install-self）", action: func() { m.run("install-self") }},
					{key: "3", label: "更新 CLI 到滚动版 go-latest", action: func() { m.run("update", "--latest") }},
					{key: "4", label: "更新到指定固定版本", action: m.updateRefPrompt},
					{key: "5", label: "更新 CLI 与 Caddy 二进制", action: m.updateBinaryPrompt},
					{key: "6", label: "查看内置 SKILL 手册", action: func() { m.run("skill") }},
					{key: "7", label: "安装 SKILL 手册到配置目录", action: func() { m.run("skill", "install") }},
				},
			},
		},
	}
}

func (m *menuSession) cloudflareMenuDef() menuDef {
	return menuDef{
		title:  "Cloudflare DNS 管理",
		footer: "================================",
		sections: []menuSection{
			{
				heading: "状态",
				items: []menuItem{
					{key: "1", label: "查看状态", action: func() { m.run("cloudflare", "status") }},
					{key: "2", label: "检查 Token", action: func() { m.run("cloudflare", "check") }},
				},
			},
			{
				heading: "凭据",
				spacer:  true,
				items: []menuItem{
					{key: "3", label: "设置 Token", action: m.cloudflareSetToken},
					{key: "4", label: "删除配置", action: m.cloudflareRemove},
				},
			},
		},
	}
}
