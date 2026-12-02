//go:build darwin || linux

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/server"
	"github.com/alswl/apilot/core/pkg/services"
)

func TestWorkbenchSignedConnectorIconLifecycle(t *testing.T) {
	const id = "synthetic-icons"
	data, packages := t.TempDir(), t.TempDir()
	t.Setenv("APILOT_DATA_DIR", data)
	t.Setenv("APILOT_DEV_CONNECTOR_MANIFEST", "")

	for _, version := range []string{"0.1.0", "0.2.0", "0.4.0"} {
		build := exec.Command("bash", "../../../scripts/build-scoped-connector-fixture.sh", packages, version, id)
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build fixture: %v\n%s", err, output)
		}
	}
	fixture := func(version string) string {
		return filepath.Join(packages, id+"-"+version+".apilotconnector")
	}
	write := func(path string, contents []byte) {
		t.Helper()
		if err := os.WriteFile(path, contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) []byte {
		t.Helper()
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return contents
	}
	write(filepath.Join(data, "connector-publishers.json"), read(filepath.Join(packages, "connector-publishers.json")))
	key := ed25519.PrivateKey(read(filepath.Join(packages, "fixture-publisher.key")))

	// A native candidate that would leave evidence even before reading stdin.
	marker := filepath.Join(packages, "rejected-code-started")
	source := filepath.Join(packages, "marker.go")
	write(source, []byte(fmt.Sprintf("package main\nimport \"os\"\nfunc main() { if err := os.WriteFile(%q, nil, 0600); err != nil { panic(err) } }\n", marker)))
	binary := filepath.Join(packages, "marker")
	if output, err := exec.Command("go", "build", "-o", binary, source).CombinedOutput(); err != nil {
		t.Fatalf("build rejected candidate: %v\n%s", err, output)
	}
	rejectedBinary := read(binary)
	archive, err := zip.OpenReader(fixture("0.2.0"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	member := func(name string) []byte {
		t.Helper()
		value, err := fs.ReadFile(archive, name)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	rawManifest := member("manifest.json")
	validBinary := member("connector")
	point := color.NRGBA{R: 29, G: 143, B: 215, A: 120}
	makePNG := func(width int, pixel color.NRGBA) []byte {
		t.Helper()
		img := image.NewNRGBA(image.Rect(0, 0, width, 1))
		img.SetNRGBA(0, 0, pixel)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	icon := makePNG(128, point)
	replacement := makePNG(2, color.NRGBA{R: 255, A: 255})
	makePackage := func(name string, executable, signedIcon, resource []byte, changeSignature bool) string {
		t.Helper()
		var manifest map[string]any
		if err := json.Unmarshal(rawManifest, &manifest); err != nil {
			t.Fatal(err)
		}
		manifest["manifest_version"] = 2
		if name != "valid" {
			manifest["release_version"] = "0.3.0"
		}
		manifest["entrypoint_sha256"] = fmt.Sprintf("%x", sha256.Sum256(executable))
		manifest["icon"] = map[string]string{"path": "icon.png", "sha256": fmt.Sprintf("%x", sha256.Sum256(signedIcon))}
		marshal := func() []byte {
			t.Helper()
			raw, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			return raw
		}
		raw := marshal()
		signature := ed25519.Sign(key, raw)
		if changeSignature {
			manifest["icon"] = map[string]string{"path": "icon.png", "sha256": fmt.Sprintf("%x", sha256.Sum256(resource))}
			raw = marshal()
		}
		var buf bytes.Buffer
		writer := zip.NewWriter(&buf)
		for name, contents := range map[string][]byte{
			"manifest.json": raw, "manifest.sig": signature, "connector": executable, "icon.png": resource,
		} {
			entry, err := writer.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := entry.Write(contents); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(packages, name+".apilotconnector")
		write(path, buf.Bytes())
		return path
	}

	runtime, err := server.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Error(err)
		}
	})
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", config.HTTPSocketPath(data))
	}}}
	t.Cleanup(client.CloseIdleConnections)
	api := func(method, path string, body []byte, status int) []byte {
		t.Helper()
		req, err := http.NewRequest(method, "http://localhost/v1/workbench"+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != status {
			t.Fatalf("%s %s returned %d: %s (%v)", method, path, resp.StatusCode, raw, err)
		}
		return raw
	}
	cli := func(want string, args ...string) json.RawMessage {
		t.Helper()
		var out, errs bytes.Buffer
		full := append([]string{"--json", "workbench", "plugin"}, args...)
		code := execute(full, &out, &errs)
		if want != "" {
			if code == 0 || !strings.Contains(out.String()+errs.String(), want) ||
				!strings.Contains(out.String()+errs.String(), "INVALID_ARGUMENT") {
				t.Fatalf("%v exit=%d: %s%s", args, code, &out, &errs)
			}
			return nil
		}
		var envelope struct{ Data json.RawMessage }
		if code != 0 || json.Unmarshal(out.Bytes(), &envelope) != nil {
			t.Fatalf("%v exit=%d: %s%s", args, code, &out, &errs)
		}
		return envelope.Data
	}
	decode := func(raw []byte, dst any) {
		t.Helper()
		if err := json.Unmarshal(raw, dst); err != nil {
			t.Fatal(err)
		}
	}
	assertInventories := func(want services.WorkbenchPlugin) {
		t.Helper()
		for _, raw := range [][]byte{cli("", "list"), api("GET", "/plugins", nil, 200)} {
			var list struct{ Items []json.RawMessage }
			decode(raw, &list)
			found := false
			for _, item := range list.Items {
				var got services.WorkbenchPlugin
				decode(item, &got)
				if got.ID != id {
					continue
				}
				found = true
				if got.Enabled != want.Enabled || got.Imported != want.Imported ||
					got.IconPNG != want.IconPNG || got.Release == nil || *got.Release != *want.Release ||
					(want.IconPNG == "" && bytes.Contains(item, []byte(`"icon_png"`))) {
					t.Fatalf("plugin inventory mismatch: %s", item)
				}
			}
			if !found {
				t.Fatal("imported plugin missing from inventory")
			}
		}
	}
	install := func(path, version string, hasIcon bool) services.WorkbenchPlugin {
		t.Helper()
		raw := cli("", "import", path)
		var plugin services.WorkbenchPlugin
		decode(raw, &plugin)
		if plugin.ID != id || plugin.Release == nil || plugin.Release.ReleaseVersion != version ||
			!plugin.Enabled || !plugin.Imported || (plugin.IconPNG != "") != hasIcon ||
			(!hasIcon && bytes.Contains(raw, []byte(`"icon_png"`))) {
			t.Fatalf("unexpected import response: %s", raw)
		}
		signed, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer signed.Close()
		manifest, err := fs.ReadFile(signed, "manifest.json")
		if err != nil || plugin.Release.PackageDigest != fmt.Sprintf("%x", sha256.Sum256(manifest)) {
			t.Fatalf("incorrect active manifest digest: %+v (%v)", plugin.Release, err)
		}
		assertInventories(plugin)
		return plugin
	}
	install(fixture("0.1.0"), "0.1.0", false)
	active := install(makePackage("valid", validBinary, icon, icon, false), "0.2.0", true)
	display, err := base64.StdEncoding.DecodeString(active.IconPNG)
	if err != nil || len(display) > 128<<10 {
		t.Fatalf("invalid display PNG payload: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(display))
	if err != nil || decoded.Bounds() != image.Rect(0, 0, 128, 1) || decoded.At(0, 0) != point {
		t.Fatalf("display PNG pixels or dimensions changed: %v", err)
	}

	oversize := makePNG(129, point)
	nonPNG := []byte("synthetic invalid image")
	for _, tc := range []struct {
		name, reason     string
		signed, resource []byte
		modified         bool
	}{
		{"non-png", "static PNG", nonPNG, nonPNG, false},
		{"oversize", "static PNG", oversize, oversize, false},
		{"substituted", "digest", icon, replacement, false},
		{"descriptor-modified", "signature", icon, replacement, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := makePackage(tc.name, rejectedBinary, tc.signed, tc.resource, tc.modified)
			cli(tc.reason, "import", path)
			assertInventories(active)
			body, err := json.Marshal(map[string]string{"path": path})
			if err != nil {
				t.Fatal(err)
			}
			if problem := api("POST", "/plugins/import", body, 400); !bytes.Contains(problem, []byte(tc.reason)) {
				t.Fatalf("wrong API problem: %s", problem)
			}
			assertInventories(active)
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("rejected candidate started: %v", err)
			}
			staged, err := filepath.Glob(filepath.Join(data, "connector-packages", ".candidate-*"))
			if err != nil || len(staged) != 0 {
				t.Fatalf("staging not cleaned: %v (%v)", staged, err)
			}
		})
	}
	enablePath := "/plugins/" + id + "/enabled"
	assertDisabled := func() {
		t.Helper()
		var list struct{ Items []services.WorkbenchPlugin }
		decode(cli("", "list"), &list)
		for _, got := range list.Items {
			if got.ID == id && !got.Enabled && got.Release == nil && got.IconPNG == active.IconPNG {
				return
			}
		}
		t.Fatalf("disabled plugin lost its icon or exposed an active release: %+v", list.Items)
	}
	api("PUT", enablePath, []byte(`{"enabled":false}`), 200)
	assertDisabled()
	client.CloseIdleConnections()
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	runtime, err = server.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	assertDisabled()
	installedIcon := filepath.Join(data, "connector-packages", id, active.Release.PackageDigest, "icon.png")
	write(installedIcon, replacement)
	if problem := api("PUT", enablePath, []byte(`{"enabled":true}`), 400); !bytes.Contains(problem, []byte("digest")) {
		t.Fatalf("re-enable did not verify the installed icon: %s", problem)
	}
	assertDisabled()
	write(installedIcon, icon)
	api("PUT", enablePath, []byte(`{"enabled":true}`), 200)
	assertInventories(active)
	install(fixture("0.4.0"), "0.4.0", false)
}
