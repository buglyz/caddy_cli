package caddyctl

import (
	"fmt"
	"os"
	"strings"
)

func readEnvFile(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var result []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		// 与 escapeEnv 对称解析,避免把转义后的值原样注入环境。
		if unescaped, parseErr := unescapeEnv(value); parseErr == nil {
			value = unescaped
		}
		result = append(result, strings.TrimSpace(key)+"="+value)
	}
	return result
}

// unescapeEnv 解析 escapeEnv 写入的转义序列,并剥掉首尾引号。
func unescapeEnv(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		raw = raw[1 : len(raw)-1]
	}
	var out strings.Builder
	escaped := false
	for _, char := range raw {
		if char == '\n' || char == '\r' {
			return "", fmt.Errorf("cloudflare.env 值不允许包含换行符")
		}
		if escaped {
			switch char {
			case '\\', '"':
				out.WriteRune(char)
			default:
				return "", fmt.Errorf("cloudflare.env 转义序列不合法: \\%c", char)
			}
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if char == '"' {
			return "", fmt.Errorf("cloudflare.env 引号未转义")
		}
		out.WriteRune(char)
	}
	if escaped {
		return "", fmt.Errorf("cloudflare.env 转义序列不完整")
	}
	return out.String(), nil
}

func escapeEnv(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	return strings.ReplaceAll(value, `"`, `\"`)
}
