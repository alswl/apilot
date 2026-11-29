package services

import (
	"slices"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

func TestWorkbenchTaskQuerySyntaxGrammar(t *testing.T) {
	task := common.WorkbenchTask{Kind: "github-issues", State: "in_progress", NativeFields: map[string]string{"repo": "alswl/issues"}}
	for _, tc := range []struct {
		query string
		match bool
	}{
		{`is:issue repo:ALSWL/ISSUES (status:Open OR (status:"In progress" status:"IN PROGRESS"))`, true},
		{`status:"In  progress"`, false},
		{`repo:alswl/issues-extra`, false},
		{`repo:alswl/other OR status:"In progress"`, true},
	} {
		syntax, err := parseWorkbenchTaskSyntax(tc.query)
		if err != nil || syntax.match(task, common.WorkbenchConnection{}) != tc.match {
			t.Errorf("%q: want match=%v, error=%v", tc.query, tc.match, err)
		}
	}
	for _, malformed := range []string{
		`is:pull`, `repo:alswl//issues`, `(status:Open`, `status:Open)`,
		`status:"In progress`, `status:"Open"junk`, `status:Open OR`, `(sort:updated-desc)`,
		`()`, `sort:updated-desc sort:updated-desc`,
	} {
		_, err := parseWorkbenchTaskSyntax(malformed)
		if err == nil || common.ProtocolError(err).Details["column"] == nil {
			t.Errorf("%q: expected positional error, got %v", malformed, err)
		}
	}
}

func TestWorkbenchTaskQuerySyntaxUsesOnlyValidSourceInstants(t *testing.T) {
	item := func(id, updated string) common.WorkbenchQueryItem {
		return common.WorkbenchQueryItem{Task: common.WorkbenchTask{
			ID: id, NativeFields: map[string]string{"updated_at": updated},
			Activity: []common.WorkbenchTaskEvent{{Time: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)}},
		}}
	}
	items := []common.WorkbenchQueryItem{
		item("a", "invalid"), item("b", "0001-01-01T00:00:00Z"), item("c", ""), item("z", "2026-01-01T00:00:00Z"),
	}
	var result common.WorkbenchTaskQueryResult
	aggregateWorkbenchQuery(&result, items, common.WorkbenchQueryDisplay{}, common.WorkbenchTaskQuery{}, true)
	var ids []string
	for _, item := range result.Items {
		ids = append(ids, item.Task.ID)
	}
	if !slices.Equal(ids, []string{"z", "a", "b", "c"}) {
		t.Fatalf("source timestamp order: %v", ids)
	}
}
