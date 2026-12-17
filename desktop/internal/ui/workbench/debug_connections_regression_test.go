package workbench

import (
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/egoist/mygo/ui"
)

func TestDebugGalleryEnglishExamplesAndSearch(t *testing.T) {
	previous := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previous) })

	gallery := &componentGallery{}
	scene := ui.NewTester(gallery.view, 1040, 710)
	search, ok := scene.Access("Search components")
	if !ok || !search.Search || search.Placeholder != "Name, category, or file" {
		t.Errorf("unexpected search accessibility: %+v (found=%v)", search, ok)
	}
	for _, label := range []string{"Filter by review status", "Previous component", "Next component"} {
		if _, ok := scene.Access(label); !ok {
			t.Errorf("missing accessible name %q", label)
		}
	}
	gallery.query = "zz-review-no-match"
	scene.Frame()
	if !scene.HasText("No matching components") {
		t.Error("missing English zero-match message")
	}
	if _, ok := scene.Access("Show all"); !ok {
		t.Error("missing accessible reset action")
	}

	gallery.tab = 4
	scene.Frame()
	for _, label := range []string{"Combined examples", "Buttons · Action hierarchy", "Edit fields",
		"Unavailable", "Keep connection", "Confirm disconnect", "This example shows button feedback without saving data."} {
		if _, ok := scene.Access(label); !ok {
			t.Errorf("missing localized example item %q", label)
		}
	}
	click(t, scene, "Confirm disconnect")
	if !scene.HasText("Simulated action · Confirm disconnect") {
		t.Error("example feedback was not localized")
	}
}

func TestConnectionsEnglishCompactHeatmapLastRow(t *testing.T) {
	previous := englishUI.Swap(true)
	t.Cleanup(func() { englishUI.Store(previous) })

	now := time.Date(2026, 12, 17, 16, 0, 0, 0, time.Local)
	for _, kind := range []string{managedGitHub, common.WorkbenchLocal} {
		t.Run(kind, func(t *testing.T) {
			m := connectorUIFixture()
			m.live = nil
			m.navigate(connectionsPage)
			view := &syncView{asOf: now, slot: -1}
			m.monitor = syncMonitor{kind: kind, tabs: map[string]*syncView{kind: view}}
			scene := ui.NewTester(m.view, 680, 580)
			lastDate, ok := scene.Access("12/17")
			firstDate, firstOK := scene.Access("12/11")
			if !ok || !firstOK || lastDate.Bounds.H < firstDate.Bounds.H {
				t.Errorf("missing-state last date clipped: first=%+v last=%+v", firstDate.Bounds, lastDate.Bounds)
			}

			view.rows = []common.WorkbenchSyncRun{{ID: "synthetic-run", ScopeID: "synthetic", StartedAt: now, Status: "success"}}
			scene.Frame()
			first, firstOK := scene.Access("12/11 00:00 · 0 syncs, 0 failed, 0 changes")
			last, ok := scene.Access("12/17 16:00 · 1 syncs, 0 failed, 0 changes")
			if !ok || !firstOK || last.Bounds.H != first.Bounds.H || last.Bounds.H != 18 {
				t.Fatalf("heatmap cell clipped: first=%+v last=%+v; found first=%v last=%v", first.Bounds, last.Bounds, firstOK, ok)
			}
			click(t, scene, last.Name)
			if view.slot != 6*24+16 {
				t.Errorf("last row selection did not reach the intended slot: %d", view.slot)
			}
		})
	}
}
