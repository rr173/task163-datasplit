// Package model 定义机器学习数据集切分审计服务的核心领域实体与错误类型。
package model

import (
	"errors"
	"fmt"
)

// 标准领域错误。HTTP 层据此映射状态码。
var (
	ErrNotFound      = errors.New("resource not found")
	ErrConflict      = errors.New("conflict with existing state")
	ErrInvalid       = errors.New("invalid input")
	ErrStateMachine  = errors.New("illegal state transition")
	ErrDuplicate     = errors.New("duplicate content (idempotent no-op)")
	ErrBadge         = errors.New("badge check failed")
	ErrNotApproved   = errors.New("trial not approved")
	ErrNotCompleted  = errors.New("batch not completed")
	ErrEmptyDataset  = errors.New("dataset has no samples")
	ErrBiasTooHigh   = errors.New("class bias exceeds tolerance")
	ErrGroupViolated = errors.New("group constraint violated")
	ErrLeakDetected  = errors.New("leakage detected across splits")
	ErrInternal      = errors.New("internal error")
)

// NotFoundError 判断是否为资源不存在错误。
func NotFoundError(err error) bool {
	return errors.Is(err, ErrNotFound)
}

// ConflictError 判断是否为状态冲突错误。
// “试算未批准即发布”属于状态机前置冲突：试算尚未流转到可发布的
// approved 状态，调用方应先完成审批流转而非当作普通输入错误重试。
func ConflictError(err error) bool {
	return errors.Is(err, ErrConflict) || errors.Is(err, ErrStateMachine) ||
		errors.Is(err, ErrNotCompleted) || errors.Is(err, ErrNotApproved)
}

// InvalidError 判断是否为输入非法错误。
func InvalidError(err error) bool {
	return errors.Is(err, ErrInvalid)
}

// Wrap 包装错误并附带上下文。
func Wrap(cause error, format string, args ...any) error {
	if cause == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", fmt.Sprintf(format, args...), cause)
}
