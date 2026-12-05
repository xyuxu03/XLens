package storage

import (
	"database/sql"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/core/user"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// Store composes all PostgreSQL repositories into a single persistence facade
// satisfying the asset store interfaces and the scanner core Store.
type Store struct {
	// db is the shared pool the transactional finding-batch writer runs on
	// (upserts over several tables must share one connection/transaction).
	db *sql.DB

	*ProjectRepo
	*AssetRepo
	*ScanRepo
	*BatchRepo
	*ChangeRepo
	*TargetRepo
	*JobRepo
	*ObservationRepo
	*EndpointRepo
	*EventRepo
	*DashboardRepo
	*OutputRepo
	*UserRepo
	*MCPTokenRepo
	*PolicyRepo
	*ScheduleRepo
	*NotifyRepo
	*AuditRepo
	*SettingsRepo
	*ProxyRepo
	*FingerprintRepo
	*CDNRepo
	*FalsePositiveRepo
	*ICPRepo
	*IntelMonitorRepo
	*PageWatchRepo
	*FindingRepo
	*SensitiveRuleRepo
	*DictionaryRepo
}

// NewStore builds the composed store over a shared database handle.
func NewStore(db *sql.DB) *Store {
	return &Store{
		db:                db,
		ProjectRepo:       NewProjectRepo(db),
		AssetRepo:         NewAssetRepo(db),
		ScanRepo:          NewScanRepo(db),
		BatchRepo:         NewBatchRepo(db),
		ChangeRepo:        NewChangeRepo(db),
		TargetRepo:        NewTargetRepo(db),
		JobRepo:           NewJobRepo(db),
		ObservationRepo:   NewObservationRepo(db),
		EndpointRepo:      NewEndpointRepo(db),
		EventRepo:         NewEventRepo(db),
		DashboardRepo:     NewDashboardRepo(db),
		OutputRepo:        NewOutputRepo(db),
		UserRepo:          NewUserRepo(db),
		MCPTokenRepo:      NewMCPTokenRepo(db),
		PolicyRepo:        NewPolicyRepo(db),
		ScheduleRepo:      NewScheduleRepo(db),
		NotifyRepo:        NewNotifyRepo(db),
		AuditRepo:         NewAuditRepo(db),
		SettingsRepo:      NewSettingsRepo(db),
		ProxyRepo:         NewProxyRepo(db),
		FingerprintRepo:   NewFingerprintRepo(db),
		CDNRepo:           NewCDNRepo(db),
		FalsePositiveRepo: NewFalsePositiveRepo(db),
		ICPRepo:           NewICPRepo(db),
		IntelMonitorRepo:  NewIntelMonitorRepo(db),
		PageWatchRepo:     NewPageWatchRepo(db),
		FindingRepo:       NewFindingRepo(db),
		SensitiveRuleRepo: NewSensitiveRuleRepo(db),
		DictionaryRepo:    NewDictionaryRepo(db),
	}
}

// Compile-time interface conformance checks.
var (
	_ asset.Store              = (*Store)(nil)
	_ asset.ProjectStore       = (*Store)(nil)
	_ asset.QueryStore         = (*Store)(nil)
	_ model.Store              = (*Store)(nil)
	_ model.BatchStore         = (*Store)(nil)
	_ model.ChangeStore        = (*Store)(nil)
	_ model.OutputStore        = (*Store)(nil)
	_ model.CursorStore        = (*Store)(nil)
	_ model.PolicyStore        = (*Store)(nil)
	_ model.FalsePositiveStore = (*Store)(nil)
	_ model.ScheduleStore      = (*Store)(nil)
	_ model.NotifyStore        = (*Store)(nil)
	_ user.MCPTokenStore       = (*Store)(nil)
	_ audit.Store              = (*Store)(nil)
	_ asset.ContentStore       = (*Store)(nil)
)
