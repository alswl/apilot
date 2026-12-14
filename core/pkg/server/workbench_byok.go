package server

import (
	"context"
	"net/http"
	"unicode/utf8"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/danielgtaylor/huma/v2"
)

const workbenchBYOKConfigPath = workbenchPath + "/byok/config"
const workbenchBYOKRunsPath = workbenchPath + "/byok/runs"

type workbenchBYOKStartBody struct {
	Body    common.WorkbenchBYOKRunInput
	RawBody []byte
}

func registerWorkbenchBYOK(api huma.API, s *services.Service) {
	const tag = "BYOK"
	registerWorkbench(api, http.MethodGet, workbenchBYOKConfigPath, "getWorkbenchBYOKConfig", "Read redacted Provider configuration and inference status", tag, []int{503},
		func(_ *struct{}) (common.WorkbenchBYOKStatus, error) { return s.WorkbenchBYOKStatus() })
	registerWorkbenchContext(api, http.MethodPut, workbenchBYOKConfigPath, "saveWorkbenchBYOKConfig", "Configure the approved Provider with a write-only credential", tag, []int{400, 409, 503},
		func(ctx context.Context, in *workbenchBody[common.WorkbenchBYOKConfigInput]) (common.WorkbenchBYOKStatus, error) {
			return s.SaveWorkbenchBYOK(ctx, in.Body)
		})
	registerWorkbenchContext(api, http.MethodDelete, workbenchBYOKConfigPath, "clearWorkbenchBYOKConfig", "Remove the configured Provider credential", tag, []int{409, 503},
		func(ctx context.Context, _ *struct{}) (common.WorkbenchBYOKStatus, error) {
			return s.ClearWorkbenchBYOK(ctx)
		})
	registerWorkbench(api, http.MethodPost, workbenchBYOKRunsPath, "startWorkbenchBYOKRun", "Explicitly start an approved Provider inference", tag, []int{400, 403, 404, 409, 503},
		func(in *workbenchBYOKStartBody) (common.WorkbenchBYOKRun, error) {
			if in.Body.Purpose == "assistant_chat" && !utf8.Valid(in.RawBody) {
				return common.WorkbenchBYOKRun{}, common.Err("INVALID_ARGUMENT", "Assistant request must be UTF-8")
			}
			return s.StartWorkbenchBYOK(in.Body)
		})
	registerWorkbench(api, http.MethodGet, workbenchBYOKRunsPath+"/{id}", "getWorkbenchBYOKRun", "Read bounded inference status", tag, []int{404},
		func(in *workbenchID) (common.WorkbenchBYOKRun, error) { return s.WorkbenchBYOKRun(in.ID) })
	registerWorkbench(api, http.MethodDelete, workbenchBYOKRunsPath+"/{id}", "cancelWorkbenchBYOKRun", "Cancel active inference", tag, []int{404},
		func(in *workbenchID) (common.WorkbenchBYOKRun, error) { return s.CancelWorkbenchBYOK(in.ID) })
}
