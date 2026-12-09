// Package geo 封装 S2 cellkey 编码、covering、球面距离与平面几何运算。
//
// cellkey 设计（见 docs/rgeo-prototype-design.md §3.2）：
// face 字符（'0'-'5'）+ 每级 2bit 一个四进制字符（'0'-'3'）。
// level L 的 key 长度为 1+L，leaf（level 30）为 31 字符。
// 父 cell 的 key 是子 cell key 的前缀，COLLATE "C" 的 B-tree 字典序即空间序。
package geo

import (
	"github.com/golang/geo/s2"
)

// MaxLevel S2 最大层级（leaf）。
const MaxLevel = 30

// LeafKeyLen leaf key 的长度：face 1 字符 + 30 级各 1 字符。
const LeafKeyLen = 1 + MaxLevel

// CellKey 将 S2 CellID 编码为四进制字符串 key。
func CellKey(id s2.CellID) string {
	level := id.Level()
	b := make([]byte, 1+level)
	b[0] = byte('0' + id.Face())
	for i := 1; i <= level; i++ {
		b[i] = byte('0' + (uint64(id)>>(61-2*i))&3)
	}
	return string(b)
}

// ParseKey 将四进制字符串 key 解码回 S2 CellID。
func ParseKey(key string) (s2.CellID, bool) {
	if len(key) < 1 || len(key) > LeafKeyLen {
		return 0, false
	}
	face := int(key[0] - '0')
	if face < 0 || face > 5 {
		return 0, false
	}
	var id uint64 = uint64(face) << 61
	for i := 1; i < len(key); i++ {
		d := key[i] - '0'
		if d > 3 {
			return 0, false
		}
		id |= uint64(d) << uint64(61-2*i)
	}
	id |= 1 << uint64(2*(MaxLevel-(len(key)-1)))
	return s2.CellID(id), true
}

// LeafKey 返回坐标点的 leaf key（31 字符）。
func LeafKey(lng, lat float64) string {
	return CellKey(s2.CellIDFromLatLng(s2.LatLngFromDegrees(lat, lng)))
}

// LevelOf 返回 key 的层级（长度-1）。
func LevelOf(key string) int {
	return len(key) - 1
}

// AncestorKeys 返回 key 自身及其全部祖先前缀（level 0 .. len(key)-1），共 len(key) 个。
// 用于 admin_cell / 粗粒度 covering key 的精确匹配查询（review P0-1/P0-2 修复）。
func AncestorKeys(key string) []string {
	out := make([]string, 0, len(key))
	for l := 1; l <= len(key); l++ {
		out = append(out, key[:l])
	}
	return out
}

// NextKey 返回字典序紧随 key 之后的同长度上界 key（四进制进位），
// 作为区间扫描的排他上界（替代非法的 p+"\xff"，review P0-4 修复）。
// 全 '3' 溢出时 face 字符 +1，得到的串仍严格大于所有以 key 为前缀的合法 key。
func NextKey(key string) string {
	b := []byte(key)
	for i := len(b) - 1; i > 0; i-- {
		if b[i] < '3' {
			b[i]++
			return string(b)
		}
		b[i] = '0'
	}
	b[0]++
	return string(b)
}
