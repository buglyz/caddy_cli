package caddyctl

import "errors"

// joinErrors 仅保留给既有白盒测试 TestJoinErrors；生产代码直接使用标准库 errors.Join。
func joinErrors(errs ...error) error {
	return errors.Join(errs...)
}
