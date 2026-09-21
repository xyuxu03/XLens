package storage

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// Store composes all PostgreSQL repositories into a single persistence facade
// satisfying both the asset store interfaces and the scanner core Store.
type Store struct {
	*ProjectRepo
	*AssetRepo
	*ScanRepo
	*TargetRepo
	*JobRepo
	*ObservationRepo
	*EndpointRepo
	*EventRepo
	*OutputRepo
	*UserRepo
}

// NewStore builds the composed store over a shared connection pool.
func NewStore(db *pgxpool.Pool) *Store {
	return &Store{
		ProjectRepo:     NewProjectRepo(db),
		AssetRepo:       NewAssetRepo(db),
		ScanRepo:        NewScanRepo(db),
		TargetRepo:      NewTargetRepo(db),
		JobRepo:         NewJobRepo(db),
		ObservationRepo: NewObservationRepo(db),
		EndpointRepo:    NewEndpointRepo(db),
		EventRepo:       NewEventRepo(db),
		OutputRepo:      NewOutputRepo(db),
		UserRepo:        NewUserRepo(db),
	}
}

// Compile-time interface conformance checks.
var (
	_ asset.Store        = (*Store)(nil)
	_ asset.ProjectStore = (*Store)(nil)
	_ asset.QueryStore   = (*Store)(nil)
	_ model.Store        = (*Store)(nil)
)
