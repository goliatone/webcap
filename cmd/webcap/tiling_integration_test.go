package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pkgwebcap "github.com/goliatone/webcap"
	"github.com/goliatone/webcap/internal/presentation"
)

func TestChromiumTiledShot(t *testing.T) {
	if os.Getenv("WEBCAP_TEST_CHROMIUM") == "" {
		t.Skip("set WEBCAP_TEST_CHROMIUM to the Chrome or Chromium executable")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<!doctype html><style>
			body{margin:0} .target{width:320px;height:646px;background:linear-gradient(#f00 0 215px,#0f0 215px 430px,#00f 430px)}
			#small{position:absolute;top:0;width:80px;height:60px}
		</style><main class="target"></main><aside id="small"></aside>`)
	}))
	defer server.Close()

	tests := []struct {
		name  string
		flags []string
		mode  pkgwebcap.CaptureMode
		width int
	}{
		{"selector", []string{"--selector", ".target", "--tile-max-height", "240"}, pkgwebcap.CaptureModeSelector, 320},
		{"stitched full page", []string{"--tile-stitch", "--tile-overlap", "24", "--tile-max-height", "240"}, pkgwebcap.CaptureModeFullPage, 480},
		{"pixel budget alone", []string{"--selector", ".target", "--tile-max-pixels", "100000"}, pkgwebcap.CaptureModeSelector, 320},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "capture.png")
			flags := append([]string{"--oversize", "tile"}, tc.flags...)
			result := runChromiumShot(t, server.URL, output, flags...)
			if result.Artifact.Mode != tc.mode {
				t.Fatalf("mode = %s, want %s", result.Artifact.Mode, tc.mode)
			}
			assertTiledShotArtifacts(t, result, output, tc.width)
		})
	}

	t.Run("scale 2 stitched selector", func(t *testing.T) {
		assertHiDPITiledShot(t, server.URL)
	})
	t.Run("fractional scale has no stitch gaps", func(t *testing.T) {
		result := captureScaledTiledShot(t, server.URL, 1.3, pkgwebcap.CaptureTileOptions{
			MaxWidth: 101, MaxHeight: 211, Stitch: true, Overlap: 7,
		})
		stitched := decodeStitchedPNG(t, result.OutputPath)
		bounds := stitched.Bounds()
		if result.Tiling == nil || len(result.Tiling.Tiles) < 2 || bounds.Dx() != 416 || bounds.Dy() != 839 {
			t.Fatalf("expected fractional multi-tile output, got bounds %v", bounds)
		}
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				_, _, _, alpha := stitched.At(x, y).RGBA()
				if alpha != 65535 {
					t.Fatalf("stitch left a gap at (%d, %d)", x, y)
				}
			}
		}
	})
	t.Run("reports persisted progress after tile write failure", func(t *testing.T) {
		dir := t.TempDir()
		output := filepath.Join(dir, "capture.png")
		if err := os.Mkdir(filepath.Join(dir, "capture.tile-0001.png"), 0o700); err != nil {
			t.Fatal(err)
		}
		_, failure := chromiumShotJSON(t, server.URL, output, "--selector", ".target", "--oversize", "tile", "--tile-max-height", "240")
		if failure.Code != string(pkgwebcap.CodePartialCapture) || failure.Operation != "write_tiles" ||
			failure.Metadata["completed_count"] != float64(1) || failure.Metadata["failed_tile_index"] != float64(1) {
			t.Fatalf("expected structured partial tile progress, got %+v", failure)
		}
		for _, path := range []string{filepath.Join(dir, "capture.tile-0000.png"), output + ".json"} {
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("missing partial artifact: %v", err)
			}
		}
	})
	t.Run("failed finalization keeps a coherent gallery capture", func(t *testing.T) {
		assertFailedTiledFinalization(t, server.URL)
	})
	t.Run("rejects excessive tile count during preflight", func(t *testing.T) {
		output := filepath.Join(t.TempDir(), "capture.png")
		_, failure := chromiumShotJSON(t, server.URL, output, "--selector", ".target", "--oversize", "tile", "--tile-max-pixels", "1")
		if failure.Code != string(pkgwebcap.CodeOversize) || failure.Operation != "plan_tiles" ||
			failure.Metadata["max_tiles"] != float64(10000) {
			t.Fatalf("expected a preflight tile-count error, got %+v", failure)
		}
	})

	t.Run("structured oversize error", func(t *testing.T) {
		dir := t.TempDir()
		output := filepath.Join(dir, "capture.png")
		_, failure := chromiumShotJSON(t, server.URL, output, "--selector", ".target", "--oversize", "fail", "--tile-max-height", "240")
		if failure.Code != string(pkgwebcap.CodeOversize) {
			t.Fatalf("expected oversize error, got %#v", failure)
		}
		var details struct {
			Target pkgwebcap.Bounds            `json:"target_bounds"`
			Limits pkgwebcap.CaptureTileLimits `json:"limits"`
		}
		metadata, err := json.Marshal(failure.Metadata)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(metadata, &details); err != nil {
			t.Fatal(err)
		}
		if details.Target.Width != 320 || details.Target.Height != 646 || details.Limits.MaxHeight != 240 {
			t.Fatalf("unexpected oversize details: %+v", details)
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 0 {
			t.Fatalf("oversize failure wrote artifacts: %v, err=%v", files, err)
		}
	})

	t.Run("normal capture shapes", func(t *testing.T) {
		flagsByMode := map[pkgwebcap.CaptureMode][]string{
			pkgwebcap.CaptureModeViewport: {"--visible"},
			pkgwebcap.CaptureModeSelector: {"--selector", "#small"},
			pkgwebcap.CaptureModeFullPage: nil,
		}
		for mode, flags := range flagsByMode {
			t.Run(string(mode), func(t *testing.T) {
				output := filepath.Join(t.TempDir(), "capture.png")
				result := runChromiumShot(t, server.URL, output, flags...)
				if result.Tiling != nil || result.Artifact.Mode != mode || result.OutputPath != output || result.ByteSize == 0 {
					t.Fatalf("unexpected single-image result: %+v", result)
				}
			})
		}
	})
}

func assertFailedTiledFinalization(t *testing.T, url string) {
	t.Helper()
	dir := t.TempDir()
	output := filepath.Join(dir, "capture.png")
	flags := []string{"--selector", ".target", "--oversize", "tile", "--tile-max-height", "240", "--tile-stitch"}
	first := runChromiumShot(t, url, output, flags...)
	before := map[string][]byte{}
	for _, path := range []string{output, first.MetadataPath, first.Tiling.Tiles[0].OutputPath} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = data
	}
	_, oversize := chromiumShotJSON(t, url, output, append(flags, "--tile-max-stitched-pixels", "1")...)
	if oversize.Code != string(pkgwebcap.CodeOversize) || oversize.Operation != "stitch_tiles" {
		t.Fatalf("expected a stitch preflight error, got %+v", oversize)
	}

	blocked := filepath.Join(dir, "blocked.json")
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	retryFlags := append(flags, "--metadata", blocked, "--javascript", "document.querySelector('main').style.background = 'purple'")
	_, failure := chromiumShotJSON(t, url+"/retry", output, retryFlags...)
	raw, err := json.Marshal(failure.Metadata["result"])
	if err != nil {
		t.Fatal(err)
	}
	var recovery pkgwebcap.CaptureResult
	if err := json.Unmarshal(raw, &recovery); err != nil || recovery.Tiling == nil ||
		failure.Code != string(pkgwebcap.CodePartialCapture) || failure.Metadata["failed_tile_index"] != nil ||
		recovery.Tiling.CompletedCount != 3 {
		t.Fatalf("missing tiled recovery result: %+v, %v", failure, err)
	}
	for path, original := range before {
		current, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(current, original) {
			t.Fatalf("retry changed published file %s: %v", path, err)
		}
	}
	recovered, err := os.ReadFile(recovery.Tiling.Tiles[0].OutputPath)
	if err != nil || bytes.Equal(recovered, before[first.Tiling.Tiles[0].OutputPath]) {
		t.Fatalf("retry did not recover new tile content: %v", err)
	}
	assertReportUsesPublishedCapture(t, dir, url, first.Artifact.URL)
	assertReportUsesPublishedCapture(t, filepath.Dir(recovery.OutputPath), url, recovery.Artifact.URL)
}

func assertReportUsesPublishedCapture(t *testing.T, dir, url, capturedURL string) {
	t.Helper()
	scenario := filepath.Join(dir, "scenario.json")
	data, err := json.Marshal(pkgwebcap.WorkflowScenario{
		ID:          "retry",
		Environment: pkgwebcap.WorkflowEnvironment{BaseURL: url},
		Artifacts:   pkgwebcap.WorkflowArtifactLayout{Root: dir, CurrentDir: dir, ReportDir: filepath.Join(dir, "report")},
		Screens:     []pkgwebcap.WorkflowScreen{{ID: "capture", OutputName: "capture", Route: "/retry"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scenario, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	args := []string{"report", "scenario", "--json", scenario}
	if code := runCLI(t.Context(), args, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("report generation failed: %s", stderr.String())
	}
	var report pkgwebcap.WorkflowReportResult
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil || len(report.Entries) != 1 ||
		report.Entries[0].CurrentCapture == nil || report.Entries[0].CurrentCapture.Artifact.URL != capturedURL {
		t.Fatalf("report did not use the published capture: %+v, %v", report.Entries, err)
	}
}

func captureScaledTiledShot(t *testing.T, url string, scale float64, tile pkgwebcap.CaptureTileOptions) pkgwebcap.CaptureResult {
	t.Helper()
	dir := t.TempDir()
	manifest := filepath.Join(dir, "capture.json")
	payload, err := json.Marshal(pkgwebcap.Manifest{
		OutputDir: dir, Timeout: "15s", OversizePolicy: pkgwebcap.OversizePolicyTile,
		Viewport: &pkgwebcap.Viewport{Width: 480, Height: 320, ScaleFactor: scale},
		Tile:     tile,
		Shots:    []pkgwebcap.ManifestShot{{URL: url, Selector: ".target", Output: "hidpi.png"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	args := []string{"multi", "--json", "--browser-binary", os.Getenv("WEBCAP_TEST_CHROMIUM"), manifest}
	if code := runCLI(t.Context(), args, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("high-DPI capture failed: %s", stderr.String())
	}
	var batch pkgwebcap.BatchResult
	if err := json.Unmarshal(stdout.Bytes(), &batch); err != nil || len(batch.Results) != 1 {
		t.Fatalf("invalid batch result: %v", err)
	}
	return batch.Results[0]
}

func assertHiDPITiledShot(t *testing.T, url string) {
	t.Helper()
	result := captureScaledTiledShot(t, url, 2, pkgwebcap.CaptureTileOptions{MaxHeight: 240, Stitch: true, Overlap: 24})
	if result.Tiling == nil || len(result.Tiling.Tiles) != 3 {
		t.Fatalf("expected three tiles, got %+v", result.Tiling)
	}
	for _, tile := range result.Tiling.Tiles {
		data, err := os.ReadFile(tile.OutputPath)
		if err != nil {
			t.Fatal(err)
		}
		config, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width != int(tile.SourceBounds.Width*2) || config.Height != int(tile.SourceBounds.Height*2) {
			t.Fatalf("incorrect scale for tile %d: %+v, %v", tile.Index, config, err)
		}
	}
	assertStitchedPNG(t, result.OutputPath, result.Tiling, 640, 1292)
	stitched := decodeStitchedPNG(t, result.OutputPath)
	for y, want := range map[int]color.RGBA{
		50: {R: 255, A: 255}, 600: {G: 255, A: 255}, 1240: {B: 255, A: 255},
	} {
		if got := color.RGBAModel.Convert(stitched.At(319, y)); got != want {
			t.Fatalf("stitched pixel at y=%d: got %v, want %v", y, got, want)
		}
	}
}

func decodeStitchedPNG(t *testing.T, path string) image.Image {
	t.Helper()
	pixels, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	stitched, err := png.Decode(bytes.NewReader(pixels))
	if err != nil {
		t.Fatal(err)
	}
	return stitched
}

func chromiumShotJSON(t *testing.T, url, output string, flags ...string) ([]byte, presentation.ErrorEnvelope) {
	t.Helper()
	args := []string{
		"shot", "--json", "--viewport", "480x320", "--timeout", "15s", "--output", output,
		"--browser-binary", os.Getenv("WEBCAP_TEST_CHROMIUM"),
	}
	args = append(args, flags...)
	args = append(args, url)
	var stdout, stderr bytes.Buffer
	if code := runCLI(t.Context(), args, strings.NewReader(""), &stdout, &stderr); code == 0 {
		return stdout.Bytes(), presentation.ErrorEnvelope{}
	}
	var failure presentation.ErrorEnvelope
	if err := json.Unmarshal(stderr.Bytes(), &failure); err != nil {
		t.Fatalf("invalid CLI error JSON: %v\n%s", err, stderr.String())
	}
	return nil, failure
}

func runChromiumShot(t *testing.T, url, output string, flags ...string) pkgwebcap.CaptureResult {
	t.Helper()
	payload, failure := chromiumShotJSON(t, url, output, flags...)
	if failure.Message != "" {
		t.Fatalf("capture failed: %+v", failure)
	}
	var result pkgwebcap.CaptureResult
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatalf("invalid capture JSON: %v", err)
	}
	return result
}

func assertTiledShotArtifacts(t *testing.T, result pkgwebcap.CaptureResult, output string, width int) {
	t.Helper()
	const expectedHeight = 646
	tiling := result.Tiling
	if tiling == nil || tiling.Status != pkgwebcap.CaptureTilingComplete || tiling.TileCount != 3 ||
		tiling.CompletedCount != 3 || len(tiling.Tiles) != 3 ||
		tiling.TargetBounds.Width != float64(width) || tiling.TargetBounds.Height != expectedHeight {
		t.Fatalf("unexpected tiling result: %+v", tiling)
	}
	metadata, err := os.ReadFile(tiling.MetadataPath)
	if err != nil {
		t.Fatalf("read tile metadata: %v", err)
	}
	var persisted pkgwebcap.CaptureResult
	if err := json.Unmarshal(metadata, &persisted); err != nil || persisted.Tiling == nil || persisted.Tiling.TileCount != tiling.TileCount {
		t.Fatalf("unexpected persisted metadata: %+v, err=%v", persisted.Tiling, err)
	}
	for index, tile := range tiling.Tiles {
		wantPath := filepath.Join(filepath.Dir(output), fmt.Sprintf("capture.tile-%04d.png", index))
		pixels, err := os.ReadFile(wantPath)
		if tile.OutputPath != wantPath || tile.Status != pkgwebcap.CaptureTileCompleted || err != nil || len(pixels) != tile.ByteSize || tile.ByteSize == 0 {
			t.Fatalf("unexpected tile %d: %+v, err=%v", index, tile, err)
		}
	}
	if result.Artifact.Mode == pkgwebcap.CaptureModeFullPage {
		assertStitchedPNG(t, output, tiling, width, expectedHeight)
	}
}

func assertStitchedPNG(t *testing.T, output string, tiling *pkgwebcap.CaptureTiling, width, height int) {
	t.Helper()
	pixels, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read stitched PNG: %v", err)
	}
	config, err := png.DecodeConfig(bytes.NewReader(pixels))
	if err != nil || tiling.StitchedPath != output || config.Width != width || config.Height != height {
		t.Fatalf("unexpected stitched PNG: %s, %+v, err=%v", tiling.StitchedPath, config, err)
	}
}
