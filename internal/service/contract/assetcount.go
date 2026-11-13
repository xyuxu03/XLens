package contract

import (
	"context"

	"github.com/xyuxu/xlens/internal/core/asset"
)

// CountAssetsByTypeQuery groups a filtered asset query by type. It falls back to
// per-type COUNT queries when the store has no native implementation.
func CountAssetsByTypeQuery(ctx context.Context, store asset.QueryStore, q asset.AssetQuery) (map[asset.Type]int, error) {
	if counter, ok := store.(interface {
		CountAssetsByTypeQuery(context.Context, asset.AssetQuery) (map[asset.Type]int, error)
	}); ok {
		return counter.CountAssetsByTypeQuery(ctx, q)
	}
	out := map[asset.Type]int{}
	for _, typ := range []asset.Type{
		asset.TypeDomain, asset.TypeSubdomain, asset.TypeIP, asset.TypeCIDR,
		asset.TypePort, asset.TypeService, asset.TypeURL, asset.TypeTechnology,
		asset.TypeCertificate, asset.TypeASN, asset.TypeCDN, asset.TypeWAF,
		asset.TypeVulnerability, asset.TypeEndpoint, asset.TypeWebApp, asset.TypeSecret,
	} {
		q.Types = []asset.Type{typ}
		n, err := store.CountAssets(ctx, q)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			out[typ] = n
		}
	}
	return out, nil
}
