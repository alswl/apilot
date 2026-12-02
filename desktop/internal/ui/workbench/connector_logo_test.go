package workbench

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/egoist/mygo/ui"
)

func TestInstalledConnectorMarks(t *testing.T) {
	makePNG := func(width int, pixel color.NRGBA) string {
		t.Helper()
		img := image.NewNRGBA(image.Rect(0, 0, width, 16))
		img.SetNRGBA(0, 0, pixel)
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(data.Bytes())
	}
	const orbit = "sample-orbit"
	const grove = "sample-grove"
	icons := []services.WorkbenchPlugin{
		{ID: orbit, Imported: true, Enabled: true, IconPNG: makePNG(32, color.NRGBA{R: 200, A: 120})},
		{ID: grove, Imported: true, Enabled: true},
		{ID: common.WorkbenchLocal, Enabled: true},
	}
	m := connectorUIFixture()
	m.connectorParents = []common.WorkbenchConnectorOverview{
		{Connection: common.WorkbenchConnectorConnection{ID: "alpha", ConnectorID: orbit, EndpointRef: "QA Orbit Alpha", AuthState: "authorized"}},
		{Connection: common.WorkbenchConnectorConnection{ID: "beta", ConnectorID: orbit, EndpointRef: "QA Orbit Beta", AuthState: "authorized"}},
		{Connection: common.WorkbenchConnectorConnection{ID: "grove", ConnectorID: grove, EndpointRef: "QA Grove Control", AuthState: "authorized"}},
	}
	for i := range icons[:2] {
		icons[i].Release = &common.WorkbenchConnectorRelease{ConnectorID: icons[i].ID, ReleaseVersion: "0.2.0"}
	}
	m.updateLivePlugins(icons)
	first := m.connectorBitmaps[orbit].bitmap
	if first == nil {
		t.Fatal("missing bitmap for verified plugin icon")
	}
	if w, h := ui.ImageSize(first); w != 32 || h != 16 {
		t.Fatalf("bitmap proportions changed: %v × %v", w, h)
	}
	if m.connectorBitmaps[grove].bitmap != nil || m.connectorBitmaps[common.WorkbenchLocal].bitmap != nil {
		t.Fatal("an iconless plugin received another plugin's bitmap")
	}
	settings := ui.NewTester(m.livePluginSettings, 520, 420)
	check, ok := settings.AccessByRole(ui.RoleCheckBox, connectorLabel(orbit)+" · 0.2.0")
	if !ok || !check.Focusable || !check.Checked {
		t.Fatalf("missing accessible Extensions checkbox: %+v", check)
	}
	connections := ui.NewTester(m.managedConnections, 680, 580)
	for _, label := range []string{"QA Orbit Alpha", "QA Orbit Beta", "QA Grove Control"} {
		if !connections.HasText(label) {
			t.Errorf("missing account label %q", label)
		}
	}
	for _, view := range []*ui.Tester{settings, connections} {
		for _, element := range view.AccessAll() {
			if element.Role == ui.RoleImage {
				t.Error("decorative connector image is exposed to accessibility")
			}
		}
	}

	icons[0].Enabled, icons[0].Release = false, nil
	m.updateLivePlugins(icons)
	if m.connectorBitmaps[orbit].bitmap != first {
		t.Fatal("disabling a plugin replaced its bitmap")
	}
	icons[0].IconPNG = makePNG(32, color.NRGBA{B: 200, A: 255})
	m.updateLivePlugins(icons)
	if next := m.connectorBitmaps[orbit].bitmap; next == nil || next == first {
		t.Fatal("updated plugin icon did not replace the cached bitmap")
	}
	for _, invalid := range []string{"", "invalid base64", base64.StdEncoding.EncodeToString([]byte("not a PNG")), makePNG(129, color.NRGBA{})} {
		icons[0].IconPNG = invalid
		m.updateLivePlugins(icons)
		if m.connectorBitmaps[orbit].bitmap != nil {
			t.Errorf("unusable icon retained a bitmap")
		}
	}
	m.updateLivePlugins(icons[1:])
	if _, ok := m.connectorBitmaps[orbit]; ok {
		t.Fatal("removed plugin retained its cached icon")
	}
}
