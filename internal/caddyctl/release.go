package caddyctl

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	releaseRefRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)
	repositoryRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

func currentExecutablePath() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位当前二进制: %w", err)
	}
	if resolved, resolveErr := filepath.EvalSymlinks(executable); resolveErr == nil {
		executable = resolved
	}
	return executable, nil
}

func backupBinary(destination string) error {
	if _, err := os.Stat(destination); err == nil {
		if err := copyFile(destination, destination+".bak", 0o755); err != nil {
			return fmt.Errorf("备份当前二进制: %w", err)
		}
	}
	return nil
}

func validReleaseRef(value string) bool {
	return value != "." && value != ".." && releaseRefRE.MatchString(value)
}

func validRepository(value string) bool {
	if !repositoryRE.MatchString(value) {
		return false
	}
	owner, name, _ := strings.Cut(value, "/")
	return owner != "." && owner != ".." && name != "." && name != ".."
}

func downloadReleaseFile(url string, limit int64) ([]byte, error) {
	client := http.Client{Timeout: 2 * time.Minute}
	response, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	reader := io.LimitReader(response.Body, limit+1)
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("文件超过 %d 字节限制", limit)
	}
	return data, nil
}

func checksumEntry(data, asset string) string {
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset {
			if len(fields[0]) == sha256.Size*2 {
				return strings.ToLower(fields[0])
			}
		}
	}
	return ""
}
