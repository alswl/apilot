package server

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
)

func registerWorkbenchUsage(api huma.API, s *services.Service) {
	registerWorkbenchContext(api, http.MethodGet, workbenchPath+"/usage", "getWorkbenchUsage",
		"Read recorded model, session or connector usage with UTC daily buckets", "Usage", []int{400},
		func(ctx context.Context, q *common.WorkbenchUsageQuery) (common.WorkbenchUsage, error) {
			return s.WorkbenchUsage(ctx, *q)
		})
}
