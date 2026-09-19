package service

import (
	"math/big"
	"net/netip"
	"sort"
)

const maxAddrsPerScanJob = 65536

func shardCIDR(raw string) ([]string, bool) {
	prefix, err := netip.ParsePrefix(raw)
	if err != nil {
		return nil, false
	}
	prefix = prefix.Masked()
	if prefix.Addr().Is4In6() {
		bits := prefix.Bits() - 96
		prefix = netip.PrefixFrom(prefix.Addr().Unmap(), bits).Masked()
	}
	addr := prefix.Addr()
	bitLen := addr.BitLen()
	count := uint64(1) << uint(bitLen-prefix.Bits())
	if count <= maxAddrsPerScanJob {
		return []string{prefix.String()}, true
	}
	splitBits := prefix.Bits()
	for uint64(1)<<uint(bitLen-splitBits) > maxAddrsPerScanJob {
		splitBits++
	}
	var shards []netip.Prefix
	frontier := []netip.Prefix{prefix}
	for len(frontier) > 0 {
		cur := frontier[0]
		frontier = frontier[1:]
		if cur.Bits() >= splitBits {
			shards = append(shards, cur)
			continue
		}
		frontier = append(frontier, bisect(cur)...)
	}
	sort.Slice(shards, func(i, j int) bool { return shards[i].Addr().Compare(shards[j].Addr()) < 0 })
	out := make([]string, 0, len(shards))
	for _, s := range shards {
		out = append(out, s.String())
	}
	return out, true
}

func bisect(p netip.Prefix) []netip.Prefix {
	childBits := p.Bits() + 1
	first, _ := p.Addr().Prefix(childBits)
	second, _ := prefixEnd(first).Prefix(childBits)
	return []netip.Prefix{first, second}
}

func prefixEnd(p netip.Prefix) netip.Addr {
	bitLen := p.Addr().BitLen()
	size := new(big.Int).Lsh(big.NewInt(1), uint(bitLen-p.Bits()))
	base := new(big.Int).SetBytes(p.Addr().AsSlice())
	sum := new(big.Int).Add(base, size)
	b := sum.Bytes()
	if bitLen == 32 {
		var arr [4]byte
		for i := 0; i < len(b) && i < 4; i++ {
			arr[4-1-i] = b[len(b)-1-i]
		}
		return netip.AddrFrom4(arr)
	}
	var arr [16]byte
	for i := 0; i < len(b) && i < 16; i++ {
		arr[16-1-i] = b[len(b)-1-i]
	}
	return netip.AddrFrom16(arr)
}
