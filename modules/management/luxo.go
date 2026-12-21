package management

import (
	"context"
	"errors"

	"github.com/light-speak/luxo/pkg/lux/api"
	luxerr "github.com/light-speak/luxo/pkg/lux/errors"
	"github.com/zmide/nsd-dns-panel/pkg/state"
	dnsluxo "github.com/zmide/nsd-dns-panel/service/dns/luxo"
)

func wrapErr[T any](val T, err error) (T, error) {
	if err == nil {
		return val, nil
	}
	var appErr *luxerr.AppError
	if errors.As(err, &appErr) {
		return val, err
	}
	if errors.Is(err, state.ErrNotFound) {
		return val, luxerr.New("NotFound", 404, err.Error())
	}
	if errors.Is(err, state.ErrConflict) {
		return val, luxerr.New("Conflict", 409, err.Error())
	}
	return val, luxerr.New("BadRequest", 400, err.Error())
}

func newLuxoRouter(mgr *Manager) (*api.Router, error) {
	router := api.NewRouter()
	if err := registerLuxoInto(router, mgr); err != nil {
		return nil, err
	}
	return router, nil
}

func registerLuxoInto(router *api.Router, mgr *Manager) error {
	// Zero PostgreSQL runtime dependency: pass nil *pg.DB because every RPC is @native
	// backed by our pluggable state.Store (pure-Go SQLite / memory).
	app := dnsluxo.NewFromDB(nil)
	res := &dnsResolver{mgr: mgr}
	app.Resolver = res

	if err := dnsluxo.RegisterSchema(router.Schema); err != nil {
		return err
	}
	if err := dnsluxo.RegisterHandlers(router, app); err != nil {
		return err
	}
	if err := dnsluxo.RegisterStreams(router, nil, res); err != nil {
		return err
	}
	return nil
}

type dnsResolver struct {
	mgr *Manager
}

var _ dnsluxo.NativeResolver = (*dnsResolver)(nil)

func (r *dnsResolver) GetSystemInfo(ctx context.Context) (dnsluxo.SystemInfo, error) {
	return r.mgr.GetSystemInfo(ctx)
}
func (r *dnsResolver) ListNodes(ctx context.Context) ([]dnsluxo.NodeInfo, error) {
	return r.mgr.ListNodes(ctx)
}
func (r *dnsResolver) SaveNode(ctx context.Context, input dnsluxo.SaveNodeInput) (dnsluxo.NodeInfo, error) {
	return wrapErr(r.mgr.SaveNode(ctx, input))
}
func (r *dnsResolver) DeleteNode(ctx context.Context, id string) (bool, error) {
	return wrapErr(r.mgr.DeleteNode(ctx, id))
}
func (r *dnsResolver) TestNode(ctx context.Context, id string) (dnsluxo.NodeTestResult, error) {
	return wrapErr(r.mgr.TestNode(ctx, id))
}
func (r *dnsResolver) NodeControl(ctx context.Context, nodeId string, command string, args []string) (dnsluxo.ControlResult, error) {
	return wrapErr(r.mgr.NodeControl(ctx, nodeId, command, args))
}
func (r *dnsResolver) SetNodeVerbosity(ctx context.Context, nodeId string, level int64) (dnsluxo.ControlResult, error) {
	return wrapErr(r.mgr.SetNodeVerbosity(ctx, nodeId, int(level)))
}
func (r *dnsResolver) SyncAllZonesToNode(ctx context.Context, nodeId string) (dnsluxo.ControlResult, error) {
	return wrapErr(r.mgr.SyncAllZonesToNode(ctx, nodeId))
}
func (r *dnsResolver) ListNodeZoneStatuses(ctx context.Context, nodeId string, zone *string) ([]dnsluxo.NodeZoneStatus, error) {
	return wrapErr(r.mgr.ListNodeZoneStatuses(ctx, nodeId, zone))
}
func (r *dnsResolver) ListTsigKeys(ctx context.Context, nodeId string) ([]dnsluxo.TsigKey, error) {
	return wrapErr(r.mgr.ListTsigKeys(ctx, nodeId))
}
func (r *dnsResolver) ManageTsig(ctx context.Context, input dnsluxo.ManageTsigInput) (dnsluxo.ControlResult, error) {
	return wrapErr(r.mgr.ManageTsig(ctx, input))
}
func (r *dnsResolver) ListCookieSecrets(ctx context.Context, nodeId string) (dnsluxo.CookieSecretState, error) {
	return wrapErr(r.mgr.ListCookieSecrets(ctx, nodeId))
}
func (r *dnsResolver) ManageCookie(ctx context.Context, nodeId string, action string, secret *string) (dnsluxo.ControlResult, error) {
	return wrapErr(r.mgr.ManageCookie(ctx, nodeId, action, secret))
}
func (r *dnsResolver) ListZones(ctx context.Context, search *string) ([]dnsluxo.ZoneSummary, error) {
	return wrapErr(r.mgr.ListZones(ctx, search))
}
func (r *dnsResolver) GetZone(ctx context.Context, id string) (dnsluxo.ZoneDetail, error) {
	return wrapErr(r.mgr.GetZone(ctx, id))
}
func (r *dnsResolver) CreateZone(ctx context.Context, input dnsluxo.CreateZoneInput) (dnsluxo.ZoneDetail, error) {
	return wrapErr(r.mgr.CreateZone(ctx, input))
}
func (r *dnsResolver) UpdateZoneSettings(ctx context.Context, input dnsluxo.UpdateZoneSettingsInput) (dnsluxo.ZoneDetail, error) {
	return wrapErr(r.mgr.UpdateZoneSettings(ctx, input))
}
func (r *dnsResolver) DeleteZone(ctx context.Context, id string) (bool, error) {
	return wrapErr(r.mgr.DeleteZone(ctx, id))
}
func (r *dnsResolver) SyncZone(ctx context.Context, id string, force *bool) (dnsluxo.SyncReport, error) {
	f := force != nil && *force
	return wrapErr(r.mgr.PublishZone(ctx, id, "Manual zone sync", f))
}
func (r *dnsResolver) ListRecords(ctx context.Context, input dnsluxo.ListRecordsInput) (dnsluxo.RecordListResult, error) {
	return wrapErr(r.mgr.ListRecords(ctx, input))
}
func (r *dnsResolver) CreateRecord(ctx context.Context, input dnsluxo.SaveRecordInput) (dnsluxo.DnsRecord, error) {
	return wrapErr(r.mgr.CreateRecord(ctx, input))
}
func (r *dnsResolver) UpdateRecord(ctx context.Context, id string, input dnsluxo.SaveRecordInput) (dnsluxo.DnsRecord, error) {
	return wrapErr(r.mgr.UpdateRecord(ctx, id, input))
}
func (r *dnsResolver) DeleteRecord(ctx context.Context, zoneId string, id string) (bool, error) {
	return wrapErr(r.mgr.DeleteRecord(ctx, zoneId, id))
}
func (r *dnsResolver) BatchRecords(ctx context.Context, input dnsluxo.BatchRecordsInput) (dnsluxo.BatchResult, error) {
	return wrapErr(r.mgr.BatchRecords(ctx, input))
}
func (r *dnsResolver) PreviewBindImport(ctx context.Context, zoneId string, content string) (dnsluxo.BindImportPreview, error) {
	return wrapErr(r.mgr.PreviewBindImport(ctx, zoneId, content))
}
func (r *dnsResolver) ApplyBindImport(ctx context.Context, zoneId string, content string, overwrite *bool) (dnsluxo.BindImportResult, error) {
	return wrapErr(r.mgr.ApplyBindImport(ctx, zoneId, content, overwrite))
}
func (r *dnsResolver) ExportBindZone(ctx context.Context, zoneId string) (string, error) {
	return wrapErr(r.mgr.ExportBindZone(ctx, zoneId))
}
func (r *dnsResolver) LookupRecord(ctx context.Context, zoneId string, fqdn string, recordType string, nodeId *string) ([]dnsluxo.LookupResult, error) {
	return wrapErr(r.mgr.LookupRecord(ctx, zoneId, fqdn, recordType, nodeId))
}
func (r *dnsResolver) GetDnssec(ctx context.Context, zoneId string) (dnsluxo.DnssecStatus, error) {
	return wrapErr(r.mgr.GetDNSSEC(ctx, zoneId))
}
func (r *dnsResolver) EnableDnssec(ctx context.Context, zoneId string) (dnsluxo.DnssecStatus, error) {
	return wrapErr(r.mgr.EnableDNSSEC(ctx, zoneId))
}
func (r *dnsResolver) DisableDnssec(ctx context.Context, zoneId string) (dnsluxo.DnssecStatus, error) {
	return wrapErr(r.mgr.DisableDNSSEC(ctx, zoneId))
}
func (r *dnsResolver) RolloverDnssec(ctx context.Context, zoneId string) (dnsluxo.DnssecStatus, error) {
	return wrapErr(r.mgr.RolloverDNSSEC(ctx, zoneId))
}
func (r *dnsResolver) ListRevisions(ctx context.Context, zoneId string, limit *int64) ([]dnsluxo.ZoneRevision, error) {
	return wrapErr(r.mgr.ListRevisions(ctx, zoneId, limit))
}
func (r *dnsResolver) RollbackRevision(ctx context.Context, zoneId string, revisionId string) (dnsluxo.ZoneDetail, error) {
	return wrapErr(r.mgr.RollbackRevision(ctx, zoneId, revisionId))
}
func (r *dnsResolver) ListAuditLogs(ctx context.Context, zoneId *string, limit *int64) ([]dnsluxo.AuditLogEntry, error) {
	return wrapErr(r.mgr.ListAuditLogs(ctx, zoneId, limit))
}
func (r *dnsResolver) GetAnalytics(ctx context.Context, zoneId *string, rng *string) (dnsluxo.AnalyticsReport, error) {
	return wrapErr(r.mgr.GetAnalytics(ctx, zoneId, rng))
}
func (r *dnsResolver) ListQueryLogs(ctx context.Context, zoneName *string, limit *int64) (dnsluxo.QueryLogReport, error) {
	return wrapErr(r.mgr.ListQueryLogs(ctx, zoneName, limit))
}

// HandleWatchSyncStatus streams real-time zone sync events over Luxo WebSocket (/luvia).
func (r *dnsResolver) HandleWatchSyncStatus(ctx context.Context, params *dnsluxo.WatchSyncStatusStreamParams, _ any, stream *api.TypedStream[dnsluxo.SyncUpdate]) error {
	subID, ch := r.mgr.SubscribeSync()
	defer r.mgr.UnsubscribeSync(subID)

	filterZone := ""
	if params != nil && params.ZoneId != nil {
		filterZone = *params.ZoneId
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-ch:
			if !ok {
				return nil
			}
			if filterZone != "" && ev.ZoneId != filterZone {
				continue
			}
			if err := stream.Send(ev); err != nil {
				return err
			}
		}
	}
}
