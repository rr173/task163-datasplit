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

// WriteVarint 写入无符号整数的可变长度编码（base-128，高位为续位）。
// 用作行长度前缀，使行边界不依赖行内容即可解析，从而杜绝拼接歧义。
func (x *Hasher) WriteVarint(v uint64) {
	var buf [10]byte
	n := 0
	for v >= 0x80 {
		buf[n] = byte(v) | 0x80
		v >>= 7
		n++
	}
	buf[n] = byte(v)
	n++
	_, _ = x.h.Write(buf[:n])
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

// HashLines 对多行内容计算稳定哈希。
// 每行以长度前缀编码（varint 长度 + 原始字节）后喂入哈希，
// 这样不同的行边界不会因拼接而合并：
// 例如 ["a|","b"] 与 ["a","|b"] 或 ["ab",""] 与 ["a","b"]
// 都会得到不同摘要，避免把内容不同的批次当成同一份（幂等判重误合并）。
func HashLines(lines []string) string {
	h := NewHasher()
	for _, l := range lines {
		h.WriteVarint(uint64(len(l)))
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
