package services

import (
	"context"
	"log"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

type workbenchUsageStore interface {
	ReserveWorkbenchUsage(context.Context, string, int64, string, string, string, string) error
	FinishWorkbenchUsage(context.Context, string, int64, common.WorkbenchProviderUsage) error
	WorkbenchUsage(context.Context, common.WorkbenchUsageQuery, time.Time, time.Time) (common.WorkbenchUsage, error)
}

func (s *Service) reserveWorkbenchUsage(purpose, conversation string) integrations.WorkbenchUsageReservation {
	return func(ctx context.Context, provider, model string) (func(common.WorkbenchProviderUsage), error) {
		store, ok := s.store.(workbenchUsageStore)
		if !ok {
			return nil, integrations.BYOKRuntimeUnavailable
		}
		id := common.ID()
		if err := store.ReserveWorkbenchUsage(ctx, id, time.Now().UnixMilli(), provider, model, purpose, conversation); err != nil {
			log.Print("workbench: could not reserve model usage")
			return nil, integrations.BYOKRuntimeUnavailable
		}
		return func(usage common.WorkbenchProviderUsage) {
			finish, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := store.FinishWorkbenchUsage(finish, id, time.Now().UnixMilli(), usage); err != nil {
				log.Print("workbench: could not finalize model usage")
			}
		}, nil
	}
}

func (s *Service) WorkbenchUsage(ctx context.Context, q common.WorkbenchUsageQuery) (common.WorkbenchUsage, error) {
	var empty common.WorkbenchUsage
	if err := validateWorkbenchSyncQuery(&q.WorkbenchSyncQuery); err != nil {
		return empty, err
	}
	from, errFrom := time.Parse(time.RFC3339Nano, q.From)
	to, errTo := time.Parse(time.RFC3339Nano, q.To)
	if errFrom != nil || errTo != nil || !from.Before(to) || to.After(from.UTC().Truncate(24*time.Hour).AddDate(0, 0, 90)) {
		return empty, common.Err("INVALID_ARGUMENT", "Usage requires an increasing RFC3339 interval of at most 90 UTC day buckets")
	}
	switch q.View {
	case "models", "sessions":
		if q.GroupBy != "" || q.ConnectorID != "" || q.ConnectionID != "" || q.ScopeID != "" || q.Mode != "" || q.Status != "" {
			return empty, common.Err("INVALID_ARGUMENT", "Sync filters require the sync usage view")
		}
	case "sync":
		if q.GroupBy == "" {
			q.GroupBy = "connection"
		}
		if q.GroupBy != "connection" && q.GroupBy != "scope" {
			return empty, common.Err("INVALID_ARGUMENT", "Invalid sync usage grouping")
		}
	default:
		return empty, common.Err("INVALID_ARGUMENT", "Select models, sessions or sync usage")
	}
	store, ok := s.store.(workbenchUsageStore)
	if !ok {
		return empty, common.Err("INTERNAL", "Usage storage unavailable")
	}
	return store.WorkbenchUsage(ctx, q, from.UTC(), to.UTC())
}
