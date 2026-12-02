package workbench

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"image/png"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/services"
	"github.com/alswl/apilot/desktop/internal/ui/components"
	"github.com/egoist/mygo/ui"
)

// The GitHub and Obsidian marks are bundled from Simple Icons 16.0.0.
// https://github.com/simple-icons/simple-icons/tree/16.0.0/icons

//go:embed assets/github.svg
var githubMark []byte

//go:embed assets/obsidian.svg
var obsidianMark []byte

var githubLogo = parseConnectorLogo(githubMark)
var obsidianLogo = parseConnectorLogo(obsidianMark)

func parseConnectorLogo(mark []byte) *ui.SVG {
	logo, err := ui.ParseSVG(mark)
	if err != nil {
		panic("invalid bundled connector logo: " + err.Error())
	}
	return logo
}

type connectorBitmap struct {
	png    string
	bitmap *ui.Bitmap
}

func (m *mockup) updateLivePlugins(plugins []services.WorkbenchPlugin) {
	icons := make(map[string]connectorBitmap)
	for _, plugin := range plugins {
		if !plugin.Imported || plugin.IconPNG == "" {
			continue
		}
		icon, ok := m.connectorBitmaps[plugin.ID]
		if !ok || icon.png != plugin.IconPNG {
			icon = connectorBitmap{png: plugin.IconPNG, bitmap: decodeConnectorBitmap(plugin.IconPNG)}
		}
		icons[plugin.ID] = icon
	}
	m.connectorBitmaps = icons
	m.livePlugins = plugins
}

func decodeConnectorBitmap(encoded string) *ui.Bitmap {
	const maxPNG = 128 << 10
	if len(encoded) > base64.StdEncoding.EncodedLen(maxPNG) {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) > maxPNG {
		return nil
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 128 || config.Height > 128 {
		return nil
	}
	bitmap, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil
	}
	return bitmap
}

// This mark is decorative. The surrounding checkbox or account title names the connector.
func (m *mockup) installedConnectorLogo(c *ui.Context, id string, size float32) {
	if icon := m.connectorBitmaps[id].bitmap; icon != nil {
		ui.Image(c, icon).Size(size, size).Shrink(0).Fit(ui.Contain)
		return
	}
	ui.Box(c).Size(size, size).Shrink(0).Center().Children(func() {
		connectorMarkWithRole(c, id, size, connectorLogoColor(c, id), ui.RoleNone)
	})
}

func connectorLogo(c *ui.Context, kind string, size float32) {
	connectorMark(c, kind, size, connectorLogoColor(c, kind))
}

func connectorLogoColor(c *ui.Context, kind string) ui.Color {
	color := ui.Hex("#7C3AED")
	if kind == managedGitHub || kind == githubIssues || kind == common.WorkbenchGitHubRepository {
		color = c.Theme().Text
	}
	if kind == common.WorkbenchLocal {
		color = c.Theme().TextMuted
	}
	return color
}

func connectorMark(c *ui.Context, kind string, size float32, color ui.Color) {
	connectorMarkWithRole(c, kind, size, color, ui.RoleImage)
}

func connectorMarkWithRole(c *ui.Context, kind string, size float32, color ui.Color, symbolRole ui.Role) {
	switch kind {
	case common.WorkbenchLocal:
		ui.Box(c).Size(size, size).Shrink(0).Children(func() { components.Symbol(c, "internaldrive", color).Role(symbolRole) })
	case managedGitHub, githubIssues, common.WorkbenchGitHubRepository:
		ui.Icon(c, githubLogo).Size(size, size).TextColor(color).Shrink(0)
	case obsidianTasks:
		ui.Icon(c, obsidianLogo).Size(size, size).TextColor(color).Shrink(0)
	default:
		components.Symbol(c, "doc.text", color).Role(symbolRole)
	}
}
