package server

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
)

func dispatchSettings(s *services.Service, r Request) (any, error) {
	switch r.Method {
	case "settings.get":
		var p struct{}
		if e := decode(r.Params, &p); e != nil {
			return nil, e
		}
		return s.Settings(), nil
	case "settings.update":
		var p struct {
			Patch    json.RawMessage `json:"patch"`
			Expected int64           `json:"expected_revision"`
		}
		if e := decode(r.Params, &p); e != nil {
			return nil, e
		}
		if !utf8.Valid(p.Patch) || !utf8.Valid(r.Params) {
			return nil, common.Err("INVALID_ARGUMENT", "Settings patch must be UTF-8")
		}
		v := s.Settings()
		revision := v.Revision
		if e := decode(p.Patch, &v); e != nil {
			return nil, e
		}
		if p.Expected != 0 {
			v.Revision = p.Expected
		}
		if v.Revision != revision {
			return nil, common.Err("STALE_REVISION", "Settings changed")
		}
		return s.SaveSettings(v)
	default:
		return nil, common.Err("INVALID_ARGUMENT", fmt.Sprintf("Unknown method %q", r.Method))
	}
}
