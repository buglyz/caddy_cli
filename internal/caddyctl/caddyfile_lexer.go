package caddyctl

import (
	"fmt"
	"strings"
)

type caddyBlock struct {
	Header string
	Text   string
}

func splitCaddyBlocks(text string) ([]caddyBlock, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var result []caddyBlock
	var current, currentCode []string
	// 块前注释行暂存，附着到下一个站点块，保证 import 回吃 config 输出时
	// 站点说明（如网关注释）不丢失；全局块前的注释由渲染器统一生成，直接丢弃。
	var pending []string
	var lexer caddyLexer
	depth, started := 0, false
	for _, line := range lines {
		clean := lexer.code(line)
		if !started && strings.TrimSpace(clean) == "" {
			if strings.TrimSpace(line) != "" {
				pending = append(pending, line)
			}
			continue
		}
		if !started {
			started = true
			if !strings.HasPrefix(strings.TrimSpace(clean), "{") {
				current = append(current, pending...)
			}
			pending = nil
		}
		current = append(current, line)
		currentCode = append(currentCode, clean)
		depth += strings.Count(clean, "{") - strings.Count(clean, "}")
		if depth < 0 {
			//nolint:staticcheck // ST1005: 专有名词开头，保持既有错误文案
			return nil, fmt.Errorf("Caddyfile 大括号不匹配")
		}
		if depth == 0 && !lexer.quoted() {
			header := ""
			for _, candidate := range currentCode {
				if trimmed := strings.TrimSpace(candidate); trimmed != "" {
					header = trimmed
					break
				}
			}
			result = append(result, caddyBlock{Header: header, Text: strings.TrimRight(strings.Join(current, "\n"), "\n") + "\n"})
			current, currentCode, started = nil, nil, false
		}
	}
	if started || depth != 0 || lexer.quoted() {
		//nolint:staticcheck // ST1005: 专有名词开头，保持既有错误文案
		return nil, fmt.Errorf("Caddyfile 引号或大括号不完整")
	}
	return result, nil
}

type caddyLexer struct {
	inBacktick bool
	inDouble   bool
	escaped    bool
}

func (l *caddyLexer) code(line string) string {
	var out strings.Builder
	for _, char := range line {
		if char == '#' && !l.inBacktick && !l.inDouble {
			break
		}
		if !l.inBacktick && !l.inDouble && char != '`' && char != '"' {
			out.WriteRune(char)
		}
		if char == '"' && !l.inBacktick && !l.escaped {
			l.inDouble = !l.inDouble
		} else if char == '`' && !l.inDouble {
			l.inBacktick = !l.inBacktick
		}
		l.escaped = char == '\\' && !l.escaped
		if char != '\\' {
			l.escaped = false
		}
	}
	l.escaped = false
	return out.String()
}

func (l caddyLexer) quoted() bool {
	return l.inBacktick || l.inDouble
}
