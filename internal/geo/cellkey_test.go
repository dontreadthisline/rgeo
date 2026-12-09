package geo

import (
	"math"
	"testing"

	"github.com/golang/geo/s2"
)

func TestCellKeyRoundTrip(t *testing.T) {
	// 不同层级、不同 face 的 cell 全部能编码-解码还原
	pts := []struct{ lng, lat float64 }{
		{116.397, 39.909},   // 北京
		{-0.1276, 51.5073},  // 伦敦
		{151.2093, -33.8688}, // 悉尼
		{-122.4194, 37.7749}, // 旧金山
	}
	levels := []int{0, 1, 8, 12, 14, 16, 20, 30}
	for _, p := range pts {
		leaf := s2.CellIDFromLatLng(s2.LatLngFromDegrees(p.lat, p.lng))
		for _, l := range levels {
			id := leaf.Parent(l)
			key := CellKey(id)
			if got := len(key); got != 1+l {
				t.Fatalf("level %d key len = %d, want %d", l, got, 1+l)
			}
			back, ok := ParseKey(key)
			if !ok || back != id {
				t.Fatalf("roundtrip failed: id=%v key=%q back=%v ok=%v", id, key, back, ok)
			}
		}
	}
}

func TestCellKeyPrefixProperty(t *testing.T) {
	leaf := s2.CellIDFromLatLng(s2.LatLngFromDegrees(39.909, 116.397))
	leafKey := CellKey(leaf)
	for l := 0; l <= 30; l++ {
		parentKey := CellKey(leaf.Parent(l))
		if leafKey[:len(parentKey)] != parentKey {
			t.Fatalf("parent key %q is not prefix of leaf key %q", parentKey, leafKey)
		}
	}
}

func TestAncestorKeys(t *testing.T) {
	leafKey := LeafKey(116.397, 39.909)
	ancs := AncestorKeys(leafKey)
	if len(ancs) != LeafKeyLen {
		t.Fatalf("len=%d, want %d", len(ancs), LeafKeyLen)
	}
	// 每个祖先都能解析回正确层级
	for i, k := range ancs {
		id, ok := ParseKey(k)
		if !ok || id.Level() != i {
			t.Fatalf("ancestor[%d] level=%d, want %d (key=%q)", i, id.Level(), i, k)
		}
	}
}

func TestNextKey(t *testing.T) {
	cases := []struct{ in, want string }{
		{"0", "1"},
		{"03", "10"},   // 末位 '3' 进位
		{"13", "20"},   // 跨 face 数字进位
		{"033", "100"}, // 连续进位
		{"12", "13"},
		{"1230", "1231"},
	}
	for _, c := range cases {
		if got := NextKey(c.in); got != c.want {
			t.Errorf("NextKey(%q)=%q, want %q", c.in, got, c.want)
		}
	}
	// NextKey 是合法 key 的排他上界：所有以 in 为前缀的合法 key 都落在 [in, NextKey) 内
	leafKey := "512340123012301230123012301230" // 31 字符
	nk := NextKey(leafKey)
	if !(leafKey < nk) {
		t.Fatal("NextKey not greater")
	}
}

// NextKey 与真实 cell key 的区间关系性质测试：
// 生成 leaf 的兄弟 cells，验证区间 [parentKey, NextKey(parentKey)) 恰好包含该 parent 的全部子树。
func TestRangeScanProperty(t *testing.T) {
	leaf := s2.CellIDFromLatLng(s2.LatLngFromDegrees(39.909, 116.397))
	// level 15 的四个孩子（level 16）：key 为 prefix+'0'..'3'。
	// 自孩子的区间 [self, NextKey(self)) 应包含自己与全部后代，排除三个兄弟。
	p16 := leaf.Parent(16)
	p15 := leaf.Parent(15)
	parentKey := CellKey(p16)
	upper := NextKey(parentKey)

	selfIn := false
	for _, ch := range idChildren(p15) {
		k := CellKey(ch)
		inRange := k >= parentKey && k < upper
		if ch == p16 {
			if !inRange {
				t.Fatalf("self key %q not in its own range", k)
			}
			selfIn = true
			// 后代 leaf 也在区间内
			leafKey := CellKey(leaf)
			if !(leafKey >= parentKey && leafKey < upper) {
				t.Fatal("leaf key not in ancestor range")
			}
			continue
		}
		if inRange {
			t.Fatalf("sibling key %q leaked into range [%q,%q)", k, parentKey, upper)
		}
	}
	if !selfIn {
		t.Fatal("p16 not among children of p15")
	}
}

func idChildren(p s2.CellID) []s2.CellID {
	var out []s2.CellID
	ch := p.Children()
	out = append(out, ch[:]...)
	return out
}

func TestLeafKeyLen(t *testing.T) {
	k := LeafKey(116.0, 39.0)
	if len(k) != 31 {
		t.Fatalf("leaf key len=%d", len(k))
	}
	if _, ok := ParseKey(k); !ok {
		t.Fatal("leaf key not parseable")
	}
}

func TestCoverPrefixes(t *testing.T) {
	// cover 产出的前缀应完整覆盖查询圆：以圆内随机点到圆心的球面距离 <= 半径为校验
	center := s2.PointFromLatLng(s2.LatLngFromDegrees(39.909, 116.397))
	radius := 300.0
	opts := CoverOptions{MinLevel: 13, MaxLevel: 16, MaxCells: 8}
	prefixes := CoverPrefixes(116.397, 39.909, radius, opts)
	if len(prefixes) == 0 || len(prefixes) > 16 {
		t.Fatalf("prefixes=%d", len(prefixes))
	}
	for _, p := range prefixes {
		if len(p) < 1+opts.MinLevel || len(p) > 1+opts.MaxLevel {
			t.Fatalf("prefix %q level out of [%d,%d]", p, opts.MinLevel, opts.MaxLevel)
		}
	}
	// 蒙特卡洛：圆内点应落在至少一个 covering cell 中
	rng := newDeterministicRand(42)
	for i := 0; i < 200; i++ {
		ang := rng.Float64() * 2 * math.Pi
		dist := rng.Float64() * (radius / EarthRadiusM) * 0.999
		p := samplePointAtBearing(center, ang, dist)
		ll := s2.LatLngFromPoint(p)
		leaf := CellKey(s2.CellIDFromLatLng(ll))
		hit := false
		for _, pref := range prefixes {
			if len(leaf) >= len(pref) && leaf[:len(pref)] == pref {
				hit = true
				break
			}
		}
		if !hit {
			t.Fatalf("point in cap not covered: ll=%v", ll)
		}
	}
}
