package caddyctl

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

type menuSession struct {
	app    *App
	reader *bufio.Reader
}

type menuDef struct {
	title     string
	footer    string
	exitLabel string
	exitKeys  []string
	sections  []menuSection
}

type menuSection struct {
	heading string
	spacer  bool
	items   []menuItem
}

type menuItem struct {
	key     string
	label   string
	visible func() bool
	noPause bool
	action  func()
}

func (a *App) interactiveMenu() error {
	m := &menuSession{app: a, reader: bufio.NewReader(a.In)}
	m.runMenu(m.mainMenuDef())
	return nil
}

func (m *menuSession) runMenu(def menuDef) {
	exitLabel := def.exitLabel
	if exitLabel == "" {
		exitLabel = "返回上一级"
	}
	exitKeys := def.exitKeys
	if len(exitKeys) == 0 {
		exitKeys = []string{"0"}
	}
	footer := def.footer
	if footer == "" {
		footer = "======================"
	}

	for {
		m.renderMenu(def, exitLabel, footer)
		choice, ok := m.read("选择: ")
		if !ok || matchesKey(choice, exitKeys) {
			return
		}
		item, found := findMenuItem(def.sections, choice)
		if !found {
			m.invalid()
			m.pause()
			continue
		}
		item.action()
		if !item.noPause {
			m.pause()
		}
	}
}

func (m *menuSession) renderMenu(def menuDef, exitLabel, footer string) {
	m.clearScreen()
	m.outf("\n====== %s ======\n", def.title)
	for _, sec := range def.sections {
		if sec.spacer {
			m.outln("")
		}
		if sec.heading != "" {
			m.outf("【%s】\n", sec.heading)
		}
		for _, item := range sec.items {
			if item.visible != nil && !item.visible() {
				continue
			}
			m.outf("%s. %s\n", item.key, item.label)
		}
	}
	if len(def.exitKeys) > 1 {
		m.outln("")
	}
	m.outf("0. %s\n%s\n", exitLabel, footer)
}

func findMenuItem(sections []menuSection, choice string) (menuItem, bool) {
	for _, sec := range sections {
		for _, item := range sec.items {
			if item.visible != nil && !item.visible() {
				continue
			}
			if item.key == choice {
				return item, true
			}
		}
	}
	return menuItem{}, false
}

func matchesKey(choice string, keys []string) bool {
	for _, k := range keys {
		if choice == k {
			return true
		}
	}
	return false
}

func (m *menuSession) run(args ...string) bool {
	if err := m.app.Run(args); err != nil {
		m.errf("错误: %v\n", err)
		return false
	}
	return true
}

func (m *menuSession) runWithInput(input string, args ...string) bool {
	original := m.app.In
	m.app.In = strings.NewReader(input)
	defer func() { m.app.In = original }()
	return m.run(args...)
}

func (m *menuSession) read(prompt string) (string, bool) {
	m.out(prompt)
	line, err := m.reader.ReadString('\n')
	line = strings.TrimSpace(line)
	if err == nil {
		return line, true
	}
	if errors.Is(err, io.EOF) {
		return line, line != ""
	}
	m.errf("错误: 读取输入: %v\n", err)
	return "", false
}

func (m *menuSession) required(prompt string) (string, bool) {
	for {
		value, ok := m.read(prompt)
		if !ok {
			return "", false
		}
		if value != "" {
			return value, true
		}
		m.errln("错误: 输入不能为空")
	}
}

func (m *menuSession) yesNo(prompt string, defaultYes bool) (bool, bool) {
	hint := "[y/N]"
	if defaultYes {
		hint = "[Y/n]"
	}
	for {
		value, ok := m.read(prompt + " " + hint + ": ")
		if !ok {
			return false, false
		}
		switch strings.ToLower(value) {
		case "":
			return defaultYes, true
		case "y", "yes", "是":
			return true, true
		case "n", "no", "否":
			return false, true
		default:
			m.errln("错误: 请输入 y 或 n")
		}
	}
}

func (m *menuSession) selectOption(prompt, defaultKey string, options map[string]string) (string, bool) {
	for {
		value, ok := m.read(prompt)
		if !ok {
			return "", false
		}
		if value == "" && defaultKey != "" {
			value = defaultKey
		}
		if mapped, exists := options[strings.ToLower(value)]; exists {
			return mapped, true
		}
		m.invalid()
	}
}

func (m *menuSession) optionalToggleFlag(prompt, onFlag, offFlag string) (string, bool) {
	return m.selectOption(prompt, "0", map[string]string{
		"0": "",
		"1": onFlag,
		"2": offFlag,
	})
}

func (m *menuSession) pause() {
	_, _ = m.read("\n按回车继续...")
}

func (m *menuSession) invalid() {
	m.errln("错误: 无效输入")
}

func (m *menuSession) clearScreen() {
	if m.app.interactive {
		m.out(clearScreenSequence)
	}
}

func (m *menuSession) out(text string) {
	_, _ = fmt.Fprint(m.app.Out, text)
}

func (m *menuSession) outln(text string) {
	_, _ = fmt.Fprintln(m.app.Out, text)
}

func (m *menuSession) outf(format string, args ...any) {
	_, _ = fmt.Fprintf(m.app.Out, format, args...)
}

func (m *menuSession) errln(text string) {
	_, _ = fmt.Fprintln(m.app.Err, text)
}

func (m *menuSession) errf(format string, args ...any) {
	_, _ = fmt.Fprintf(m.app.Err, format, args...)
}
