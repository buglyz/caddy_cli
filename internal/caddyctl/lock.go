package caddyctl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func (a *App) withLock(fn func() error) error {
	if err := a.ensureDirs(); err != nil {
		return err
	}
	info, err := os.Lstat(filepath.Dir(a.Paths.Lock))
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
		if err != nil {
			return fmt.Errorf("锁目录不安全: %s: %w", filepath.Dir(a.Paths.Lock), err)
		}
		return fmt.Errorf("锁目录不安全: %s", filepath.Dir(a.Paths.Lock))
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("锁目录属主不安全: %s", filepath.Dir(a.Paths.Lock))
	}
	fd, err := syscall.Open(a.Paths.Lock, syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("打开操作锁: %w", err)
	}
	file := os.NewFile(uintptr(fd), a.Paths.Lock)
	defer func() { _ = file.Close() }()
	var lockStat syscall.Stat_t
	if err := syscall.Fstat(fd, &lockStat); err != nil || lockStat.Uid != uint32(os.Geteuid()) {
		if err != nil {
			return fmt.Errorf("锁文件属主不安全: %s: %w", a.Paths.Lock, err)
		}
		return fmt.Errorf("锁文件属主不安全: %s", a.Paths.Lock)
	}
	if err := syscall.Fchmod(fd, 0o600); err != nil {
		return fmt.Errorf("设置锁文件权限: %w", err)
	}
	wait, _ := strconv.Atoi(getenv("CADDYCTL_LOCK_WAIT_SECONDS", strconv.Itoa(defaultLockWait)))
	if wait < 1 || wait > 600 {
		wait = defaultLockWait
	}
	deadline := time.Now().Add(time.Duration(wait) * time.Second)
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			return fmt.Errorf("获取全局操作锁超时（%ds）", wait)
		}
		time.Sleep(100 * time.Millisecond)
	}
	defer func() { _ = syscall.Flock(fd, syscall.LOCK_UN) }()
	return fn()
}

func (a *App) mutate(action string, fn func() error) error {
	return a.withLock(func() error {
		if action != "import" && action != "import-merge" {
			if err := a.assertManaged(); err != nil {
				return err
			}
		}
		snapshot, err := a.createSnapshot(action)
		if err != nil {
			return fmt.Errorf("创建回滚快照失败: %w", err)
		}
		if err := fn(); err != nil {
			if restoreErr := a.restoreSnapshot(snapshot); restoreErr != nil {
				return fmt.Errorf("%v；且自动恢复快照失败: %w", err, restoreErr)
			}
			return err
		}
		_, _ = fmt.Fprintf(a.Out, "已保存回滚快照: %s\n", filepath.Base(snapshot))
		return nil
	})
}
