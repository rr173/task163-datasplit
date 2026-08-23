package store

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"strings"
)

// Hasher 封装 SHA-256，用于内容哈希（幂等键）与快照哈希。
type Hasher struct {
	h hash.Hash
}

// NewHasher 创建新的内容哈希器。
func NewHasher() *Hasher {
	return &Hasher{h: sha256.New()}
}

// Write 写入数据。
func (x *Hasher) Write(p []byte) {
	_, _ = x.h.Write(p)
}

// WriteString 写入字符串。
func (x *Hasher) WriteString(s string) {
	_, _ = x.h.Write([]byte(s))
}

// SumHex 返回十六进制摘要。
func (x *Hasher) SumHex() string {
	return hex.EncodeToString(x.h.Sum(nil))
}

// HashString 对字符串计算 SHA-256 十六进制摘要。
func HashString(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// HashBytes 对字节串计算 SHA-256 十六进制摘要。
func HashBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// HashLines 对多行内容计算稳定哈希（行间用 \x00 分隔）。
func HashLines(lines []string) string {
	h := NewHasher()
	for i, l := range lines {
		if i > 0 {
			h.Write([]byte{0})
		}
		h.WriteString(l)
	}
	return h.SumHex()
}

// isUniqueViolation 判断 SQLite 错误是否为唯一约束冲突。
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "constraint failed")
}
