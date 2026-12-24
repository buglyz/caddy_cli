package caddyctl

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// writeTempFile 在 dir 下安全创建、设权、写入、Sync 并关闭临时文件，返回其路径。
// 失败时自动删除临时文件；成功时由调用方负责 defer os.Remove 与 Rename。
func writeTempFile(dir, pattern string, data []byte, mode os.FileMode) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		cleanup()
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return "", err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanup()
		return "", err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", err
	}
	return tmp, nil
}

func atomicWrite(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := writeTempFile(dir, ".caddyctl-*", data, mode)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp) }()
	return os.Rename(tmp, path)
}

type fileRollbackStage uint8

const (
	rollbackStageNone fileRollbackStage = iota
	rollbackStageRead
	rollbackStageWrite
	rollbackStageApply
)

// withFileRollback 执行“读取旧文件 → 原子写入/删除(content==nil) → applyFn → 失败恢复旧文件或删除新文件”。
// 返回失败发生阶段，便于调用方仅对应用失败包装“已回滚/已恢复”提示，保持原有读/写错误语义不变。
// 回滚失败时通过 onRollbackErr 通知调用方输出告警，不掩盖原始 applyFn 错误。
func withFileRollback(path string, content []byte, mode os.FileMode, applyFn func() error, onRollbackErr func(hadOld bool, err error)) (fileRollbackStage, error) {
	old, readErr := os.ReadFile(path)
	hadOld := readErr == nil
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return rollbackStageRead, readErr
	}
	if content == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return rollbackStageWrite, err
		}
	} else if err := atomicWrite(path, content, mode); err != nil {
		return rollbackStageWrite, err
	}
	if err := applyFn(); err != nil {
		if hadOld {
			if rwErr := atomicWrite(path, old, mode); rwErr != nil && onRollbackErr != nil {
				onRollbackErr(true, rwErr)
			}
		} else {
			if rmErr := os.Remove(path); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && onRollbackErr != nil {
				onRollbackErr(false, rmErr)
			}
		}
		return rollbackStageApply, err
	}
	return rollbackStageNone, nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	out, err := os.CreateTemp(dir, ".caddyctl-copy-*")
	if err != nil {
		return err
	}
	tmp := out.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err := out.Chmod(mode); err != nil {
		_ = out.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("拒绝复制符号链接: %s", path)
		}
		if entry.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}
