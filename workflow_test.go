package webcap

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/goliatone/webcap/pkg/llms"
)

type recordingEngine struct {
	requests []CaptureRequest
	result   EngineResult
	err      error
}

func (e *recordingEngine) Name() string { return "recording" }

func (e *recordingEngine) Capture(ctx context.Context, req CaptureRequest) (EngineResult, error) {
	e.requests = append(e.requests, req)
	return e.result, e.err
}

func TestParseWorkflowStories(t *testing.T) {
	tempDir := t.TempDir()
	storyPath := filepath.Join(tempDir, "stories.md")
	writeWorkflowStoryFixture(t, storyPath)

	stories, err := parseWorkflowStories(storyPath)
	if err != nil {
		t.Fatalf("parseWorkflowStories returned error: %v", err)
	}
	if len(stories) != 1 {
		t.Fatalf("unexpected story count: %d", len(stories))
	}
	if stories["D1"].Priority != "P1" {
		t.Fatalf("unexpected D1 priority: %s", stories["D1"].Priority)
	}
	if !strings.Contains(stories["D1"].Title, "review a captured page") {
		t.Fatalf("unexpected D1 title: %s", stories["D1"].Title)
	}
	if len(stories["D1"].AcceptanceCriteria) == 0 {
		t.Fatal("expected D1 acceptance criteria")
	}
}

func TestLoadWorkflowScenarioWithOptions(t *testing.T) {
	tempDir := t.TempDir()
	scenarioPath := writeWorkflowScenarioFixture(t, tempDir)

	scenario, err := LoadWorkflowScenarioWithOptions(scenarioPath, WorkflowOptions{
		DefaultSelectedScenario: "fixture-scenario",
		DefaultPresentationMode: "review",
		HandoffQueryParam:       "fixture_handoff",
		BuildHandoff:            DefaultWorkflowHandoff,
	})
	if err != nil {
		t.Fatalf("LoadWorkflowScenario returned error: %v", err)
	}
	if scenario.ID != "fixture-flow" {
		t.Fatalf("unexpected scenario id: %s", scenario.ID)
	}
	if scenario.Environment.BaseURL != "http://localhost:8383" {
		t.Fatalf("unexpected base url: %s", scenario.Environment.BaseURL)
	}
	if scenario.Environment.SelectedScenario != "fixture-scenario" {
		t.Fatalf("unexpected selected scenario: %s", scenario.Environment.SelectedScenario)
	}
	if scenario.Environment.PresentationMode != "review" {
		t.Fatalf("unexpected presentation mode: %s", scenario.Environment.PresentationMode)
	}
	if len(scenario.Screens) != 1 {
		t.Fatalf("unexpected screen count: %d", len(scenario.Screens))
	}
	if scenario.Defaults.Viewport.Width != 1024 {
		t.Fatalf("unexpected default viewport: %+v", scenario.Defaults.Viewport)
	}
	if scenario.Artifacts.Root != filepath.Join(tempDir, "artifacts") {
		t.Fatalf("unexpected artifact root: %s", scenario.Artifacts.Root)
	}
	if _, ok := scenario.Stories["D1"]; !ok {
		t.Fatal("expected D1 story to be loaded from story source")
	}
	if !filepath.IsAbs(scenario.Screens[0].ReferenceImage) {
		t.Fatalf("expected absolute reference path, got %s", scenario.Screens[0].ReferenceImage)
	}
}

func TestCaptureScenarioBuildsRequestsWithConfiguredWorkflowOptions(t *testing.T) {
	tempDir := t.TempDir()
	scenarioPath := writeWorkflowScenarioFixture(t, tempDir)
	opts := WorkflowOptions{
		DefaultSelectedScenario: "fixture-scenario",
		DefaultPresentationMode: "review",
		HandoffQueryParam:       "fixture_handoff",
		BuildHandoff:            DefaultWorkflowHandoff,
	}
	scenario, err := LoadWorkflowScenarioWithOptions(scenarioPath, opts)
	if err != nil {
		t.Fatalf("LoadWorkflowScenario returned error: %v", err)
	}

	engine := &recordingEngine{
		result: EngineResult{
			Artifact: CaptureArtifact{
				Bytes:       []byte("png"),
				ImageFormat: "png",
				Mode:        CaptureModeFullPage,
				URL:         "http://localhost:8383/triage/patient",
				Viewport:    Viewport{Width: 1024, Height: 1200, ScaleFactor: 1},
			},
			Browser: BrowserInfo{Engine: "recording", Headless: true},
			Timing: CaptureTiming{
				NavigationStartedAt:   time.Unix(100, 0).UTC(),
				NavigationCompletedAt: time.Unix(101, 0).UTC(),
				ReadyAt:               time.Unix(102, 0).UTC(),
				CapturedAt:            time.Unix(103, 0).UTC(),
				TotalDuration:         "3s",
			},
		},
	}
	service := NewServiceWithOptions(engine, Options{Workflow: opts})

	result, err := service.CaptureScenario(context.Background(), scenario)
	if err != nil {
		t.Fatalf("CaptureScenario returned error: %v", err)
	}
	if len(result.Results) != 1 {
		t.Fatalf("unexpected capture count: %d", len(result.Results))
	}
	if len(engine.requests) != 1 {
		t.Fatalf("unexpected request count: %d", len(engine.requests))
	}

	first := engine.requests[0]
	if first.OutputPath != filepath.Join(scenario.Artifacts.CurrentDir, "patient.png") {
		t.Fatalf("unexpected output path: %s", first.OutputPath)
	}
	if !first.FullPage {
		t.Fatal("expected workflow requests to default to full-page capture")
	}
	parsedURL, err := url.Parse(first.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	query := parsedURL.Query()
	if query.Get("scenario") != "fixture-scenario" {
		t.Fatalf("unexpected scenario query: %s", query.Get("scenario"))
	}
	if query.Get("presentation_mode") != "review" {
		t.Fatalf("unexpected presentation mode: %s", query.Get("presentation_mode"))
	}
	if strings.TrimSpace(query.Get("fixture_handoff")) == "" {
		t.Fatal("expected configured handoff query")
	}
	if _, err := os.Stat(filepath.Join(scenario.Artifacts.CurrentDir, "patient.png.json")); err != nil {
		t.Fatalf("expected metadata sidecar to be written: %v", err)
	}
}

func TestCaptureScenarioCompilesHookScriptsInOrder(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("writeTestPNG: %v", err)
	}

	scenario := WorkflowScenario{
		ID:          "hook-order",
		Label:       "Hook Order",
		SourceDir:   tempDir,
		SourcePath:  filepath.Join(tempDir, "hook-order.yaml"),
		Stories:     map[string]WorkflowStory{"D1": {ID: "D1", Title: "Hook story"}},
		Environment: WorkflowEnvironment{BaseURL: "http://localhost:8383"},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Hooks: WorkflowHooks{
			AuthSetup: WorkflowHookSet{
				BeforeNavigate: "window.__order = (window.__order || []); window.__order.push('scenario-auth');",
			},
			Navigation: WorkflowHookSet{
				BeforeCapture: "window.__order = (window.__order || []); window.__order.push('scenario-nav-capture');",
			},
		},
		Screens: []WorkflowScreen{
			{
				ID:             "hooked",
				Route:          "/triage/patient",
				ReferenceImage: referencePath,
				PrimaryStories: []string{"D1"},
				Hooks: WorkflowHooks{
					StateSetup: WorkflowHookSet{
						BeforeNavigate: "window.__order.push('screen-state');",
					},
					Navigation: WorkflowHookSet{
						Mode:          WorkflowHookModeReplace,
						BeforeCapture: "window.__order.push('screen-nav-capture');",
					},
				},
			},
		},
	}

	engine := &recordingEngine{
		result: EngineResult{
			Artifact: CaptureArtifact{
				Bytes:       []byte("png"),
				ImageFormat: "png",
				Mode:        CaptureModeFullPage,
				URL:         "http://localhost:8383/triage/patient",
				Viewport:    Viewport{Width: 1024, Height: 1200, ScaleFactor: 1},
			},
			Browser: BrowserInfo{Engine: "recording", Headless: true},
			Timing: CaptureTiming{
				NavigationStartedAt:   time.Unix(100, 0).UTC(),
				NavigationCompletedAt: time.Unix(101, 0).UTC(),
				ReadyAt:               time.Unix(102, 0).UTC(),
				CapturedAt:            time.Unix(103, 0).UTC(),
				TotalDuration:         "3s",
			},
		},
	}
	service := NewService(engine)

	if _, err := service.CaptureScenario(context.Background(), scenario); err != nil {
		t.Fatalf("CaptureScenario returned error: %v", err)
	}
	if len(engine.requests) != 1 {
		t.Fatalf("unexpected request count: %d", len(engine.requests))
	}

	beforeNavigate := engine.requests[0].BeforeNavigateJS
	if !strings.Contains(beforeNavigate, "scenario-auth") || !strings.Contains(beforeNavigate, "screen-state") {
		t.Fatalf("expected compiled before navigate hook script, got %s", beforeNavigate)
	}
	if strings.Index(beforeNavigate, "scenario-auth") > strings.Index(beforeNavigate, "screen-state") {
		t.Fatalf("expected scenario hook before screen hook, got %s", beforeNavigate)
	}

	beforeCapture := engine.requests[0].BeforeCaptureJS
	if strings.Contains(beforeCapture, "scenario-nav-capture") {
		t.Fatalf("expected screen replace mode to omit scenario navigation hooks, got %s", beforeCapture)
	}
	if !strings.Contains(beforeCapture, "screen-nav-capture") {
		t.Fatalf("expected compiled screen before capture hook script, got %s", beforeCapture)
	}
}

func TestGenerateWorkflowReportWritesArtifacts(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{
		{R: 255, G: 255, B: 255, A: 255},
		{R: 240, G: 240, B: 240, A: 255},
	}); err != nil {
		t.Fatalf("writeTestPNG reference: %v", err)
	}
	if err := writeTestPNG(currentPath, []color.NRGBA{
		{R: 255, G: 255, B: 255, A: 255},
		{R: 230, G: 200, B: 200, A: 255},
	}); err != nil {
		t.Fatalf("writeTestPNG current: %v", err)
	}
	captureMetadata := CaptureResult{
		OutputPath:     currentPath,
		ResolvedConfig: CaptureRequest{Viewport: Viewport{Width: 1280, Height: 720}},
		Warnings:       []CaptureWarning{{Code: "capture_warning", Message: "demo warning"}},
	}
	encoded, err := json.Marshal(captureMetadata)
	if err != nil {
		t.Fatalf("marshal capture metadata: %v", err)
	}
	if writeErr := os.WriteFile(currentPath+".json", append(encoded, '\n'), 0o644); writeErr != nil {
		t.Fatalf("write capture metadata: %v", writeErr)
	}

	scenario := WorkflowScenario{
		ID:          "report-test",
		Label:       "Report Test",
		Description: "workflow report fixture",
		SourceDir:   tempDir,
		SourcePath:  filepath.Join(tempDir, "report-test.yaml"),
		Stories: map[string]WorkflowStory{
			"D1": {ID: "D1", Priority: "P1", Title: "Patient review"},
		},
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Screens: []WorkflowScreen{
			{
				ID:               "patient",
				Label:            "Patient",
				Route:            "/triage/patient",
				OutputName:       "patient",
				ReferenceImage:   referencePath,
				PrimaryStories:   []string{"D1"},
				ExpectedElements: []string{"#patient-review-proceed-btn"},
				Annotations:      []string{"Focus on patient summary hierarchy."},
				Evidence: []WorkflowEvidenceItem{
					{ID: "patient-direct-entry", Text: "Review step renders", Stories: []string{"D1"}},
				},
			},
		},
	}

	service := NewService(nil)
	service.now = func() time.Time {
		return time.Date(2026, time.March, 30, 20, 46, 0, 0, time.UTC)
	}
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	if len(result.Entries) != 1 {
		t.Fatalf("unexpected entry count: %d", len(result.Entries))
	}
	if result.Entries[0].CurrentCapture == nil {
		t.Fatal("expected report entry to include current capture metadata")
	}
	if result.Entries[0].DiffImagePath == "" {
		t.Fatal("expected diff image path")
	}
	if result.Entries[0].DiffEntry == nil {
		t.Fatal("expected diff entry metadata")
	}
	if len(result.Entries[0].Warnings) == 0 {
		t.Fatal("expected capture warnings to be carried into report entry")
	}
	if result.Entries[0].Status.Level != workflowStatusWarning {
		t.Fatalf("expected warning entry status, got %+v", result.Entries[0].Status)
	}
	if result.Stories[0].Status.Level != workflowStatusWarning {
		t.Fatalf("expected warning story status, got %+v", result.Stories[0].Status)
	}
	if result.Status.Level != workflowStatusWarning {
		t.Fatalf("expected warning report status, got %+v", result.Status)
	}
	if _, statErr := os.Stat(result.ReportPath); statErr != nil {
		t.Fatalf("expected html report: %v", statErr)
	}
	if _, statErr := os.Stat(result.MetadataPath); statErr != nil {
		t.Fatalf("expected report metadata: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(scenario.Artifacts.ReportDir, "styles.css")); statErr != nil {
		t.Fatalf("expected report stylesheet: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(scenario.Artifacts.ReportDir, "assets", "screens", "1", "current", "patient.png")); statErr != nil {
		t.Fatalf("expected staged current image asset: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(scenario.Artifacts.ReportDir, "assets", "screens", "1", "reference", filepath.Base(referencePath))); statErr != nil {
		t.Fatalf("expected staged reference image asset: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(scenario.Artifacts.ReportDir, "assets", "screens", "1", "diff", "patient.png")); statErr != nil {
		t.Fatalf("expected staged diff image asset: %v", statErr)
	}
	if _, statErr := os.Stat(result.Entries[0].DiffImagePath); statErr != nil {
		t.Fatalf("expected diff image: %v", statErr)
	}

	reportHTML, err := os.ReadFile(result.ReportPath)
	if err != nil {
		t.Fatalf("read report html: %v", err)
	}
	reportMarkup := string(reportHTML)
	reportStylesheet, err := os.ReadFile(filepath.Join(scenario.Artifacts.ReportDir, "styles.css"))
	if err != nil {
		t.Fatalf("read report stylesheet: %v", err)
	}
	reportCSS := string(reportStylesheet)
	for _, expected := range []string{
		"Print / Save PDF",
		"Mar 30, 2026 at 8:46 PM UTC",
		`<time datetime="2026-03-30T20:46:00Z"`,
		"1280 × 720",
		`class="overview-layout with-stories"`,
		"Capture Issues",
		"Focus on patient summary hierarchy.",
		"data-screen-id=\"patient\"",
		"function setCompareMode(index, mode)",
		`<dialog class="lightbox" id="lightbox"`,
		"class=\"story-list-item-main\"",
		"data-story-compare-section",
		`class="story-matrix-button"`,
		`class="compare-slider-input" type="range" min="0" max="100" value="50"`,
		`aria-label="Current image reveal"`,
	} {
		if !strings.Contains(reportMarkup, expected) {
			t.Fatalf("expected report html to contain %q", expected)
		}
	}
	if strings.Contains(reportMarkup, "%%") {
		t.Fatal("expected rendered report html to avoid invalid %% percent literals")
	}
	for _, expected := range []string{
		`.story-list-item[aria-pressed="true"]`,
		".story-list-item .pill { margin-left: auto; }",
		"clip-path: inset(0 calc(100% - var(--current-reveal)) 0 0);",
		".compare-slider:focus-within",
		"touch-action: none;",
	} {
		if !strings.Contains(reportCSS, expected) {
			t.Fatalf("expected report stylesheet to contain %q", expected)
		}
	}
	if strings.Contains(reportCSS, "%%") {
		t.Fatal("expected generated stylesheet to avoid invalid %% percent literals")
	}
	if strings.Contains(reportMarkup, "fonts.googleapis.com") {
		t.Fatal("expected report html to avoid remote font dependencies")
	}
	if !strings.Contains(reportMarkup, "document.querySelectorAll('.compare-mode-btn').forEach(btn => {") {
		t.Fatal("expected compare-mode event binding block in report html")
	}
	if !strings.Contains(reportMarkup, "document.addEventListener('keydown', (e) => {") {
		t.Fatal("expected keyboard navigation block in report html")
	}
}

func TestWorkflowRejectsDuplicateOutputNames(t *testing.T) {
	variants := []struct{ name, firstOutput, secondOutput string }{
		{"explicit duplicates", "first", "first"},
		{"normalized duplicates", " Shared Photo ", "shared-photo"},
		{"collision with default", "", "FIRST"},
	}
	for _, variant := range variants {
		t.Run(variant.name, func(t *testing.T) {
			scenario := WorkflowScenario{
				ID: "duplicate-outputs", SourceDir: t.TempDir(),
				Environment: WorkflowEnvironment{BaseURL: "http://localhost:8383"},
				Screens: []WorkflowScreen{
					{ID: "first", Route: "/first", OutputName: variant.firstOutput},
					{ID: "second", Route: "/second", OutputName: variant.secondOutput},
				},
			}
			engine := &recordingEngine{}
			service := NewService(engine)
			ctx := context.Background()
			_, captureErr := service.CaptureScenario(ctx, scenario)
			_, reportErr := service.GenerateWorkflowReport(ctx, WorkflowReportRequest{Scenario: scenario})
			for _, err := range []error{captureErr, reportErr} {
				if err == nil || !strings.Contains(err.Error(), `screens "first" and "second" share output_name`) {
					t.Fatalf("expected an actionable duplicate output error, got %v", err)
				}
			}
			if len(engine.requests) != 0 {
				t.Fatal("duplicate output names should be rejected before capture")
			}
		})
	}
}

func TestGenerateWorkflowReportGroupsCapturesAndKeepsReferencesDistinct(t *testing.T) {
	root := t.TempDir()
	const referenceName = "baseline #4 %20.png"
	scenario := WorkflowScenario{
		ID:          "gallery-test",
		SourceDir:   root,
		Environment: WorkflowEnvironment{BaseURL: "http://localhost:8383"},
		Artifacts:   WorkflowArtifactLayout{Root: root},
	}
	for index, id := range []string{"review-wide", "other", "review-narrow"} {
		group := "Review"
		if id == "other" {
			group = ""
		}
		reference := filepath.Join(root, id, referenceName)
		current := filepath.Join(root, "current", id+".png")
		pixel := color.NRGBA{R: uint8(index * 100), A: 255}
		for _, path := range []string{reference, current} {
			if err := writeTestPNG(path, []color.NRGBA{pixel}); err != nil {
				t.Fatal(err)
			}
		}
		scenario.Screens = append(scenario.Screens, WorkflowScreen{
			ID: id, Label: id, StateGroup: group, Route: "/" + id,
			ReferenceImage: reference,
			Capture:        CaptureRequest{Viewport: Viewport{Width: 1440 - index*240, Height: 900}},
		})
	}
	result, err := NewService(nil).GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatal(err)
	}

	html, err := os.ReadFile(result.ReportPath)
	if err != nil {
		t.Fatal(err)
	}
	markup := string(html)
	for _, expected := range []string{
		`id="view-overview" class="view-content active"`,
		`class="overview-layout"`,
		`<h2 class="screen-group-title">Review</h2>`,
		"1440 × 900", "960 × 900",
	} {
		if !strings.Contains(markup, expected) {
			t.Errorf("report HTML lacks %q", expected)
		}
	}
	if strings.Count(markup, `<h2 class="screen-group-title">Review</h2>`) != 1 {
		t.Fatal("expected one heading for the interleaved Review group")
	}
	previous := -1
	for _, id := range []string{"review-wide", "review-narrow", "other"} {
		position := strings.Index(markup, `data-screen-id="`+id+`" data-status=`)
		if position <= previous {
			t.Fatalf("unexpected gallery order at %s", id)
		}
		previous = position
	}
	for index, entry := range result.Entries {
		if entry.DiffEntry == nil || entry.DiffEntry.Changed {
			t.Fatalf("expected an unchanged comparison for %s: %+v", entry.ScreenID, entry.DiffEntry)
		}
		assetDir := fmt.Sprintf("assets/screens/%d/reference", index+1)
		assetURL := assetDir + "/baseline%20%234%20%2520.png"
		if !strings.Contains(markup, `data-reference="`+assetURL+`"`) || !strings.Contains(markup, `src="`+assetURL+`"`) {
			t.Errorf("missing encoded staged reference URL for %s", entry.ScreenID)
		}
		staged, err := os.ReadFile(filepath.Join(filepath.Dir(result.ReportPath), assetDir, referenceName))
		if err != nil {
			t.Fatal(err)
		}
		source, err := os.ReadFile(entry.ReferenceImage)
		if err != nil {
			t.Fatal(err)
		}
		if string(staged) != string(source) {
			t.Errorf("incorrect staged reference for %s", entry.ScreenID)
		}
	}
}

func TestGenerateWorkflowReportLinksUnstitchedTiledArtifacts(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	metadataPath := currentPath + ".json"
	tilePath := filepath.Join(tempDir, "artifacts", "current", "patient.tile-0000.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("writeTestPNG reference: %v", err)
	}
	if err := writeTestPNG(tilePath, []color.NRGBA{{R: 200, G: 200, B: 200, A: 255}}); err != nil {
		t.Fatalf("writeTestPNG tile: %v", err)
	}
	captureMetadata := CaptureResult{
		OutputPath:   currentPath,
		MetadataPath: metadataPath,
		Tiling: &CaptureTiling{
			Status:         CaptureTilingComplete,
			TargetBounds:   Bounds{Width: 1, Height: 1},
			TileCount:      1,
			CompletedCount: 1,
			MetadataPath:   metadataPath,
			Tiles: []CaptureTile{{
				Index:        0,
				SourceBounds: Bounds{Width: 1, Height: 1},
				OutputPath:   tilePath,
				ByteSize:     1,
				Status:       CaptureTileCompleted,
			}},
		},
	}
	encoded, err := json.Marshal(captureMetadata)
	if err != nil {
		t.Fatalf("marshal capture metadata: %v", err)
	}
	if writeErr := os.WriteFile(metadataPath, append(encoded, '\n'), 0o644); writeErr != nil {
		t.Fatalf("write capture metadata: %v", writeErr)
	}

	scenario := WorkflowScenario{
		ID:         "tiled-report-test",
		Label:      "Tiled Report Test",
		SourceDir:  tempDir,
		SourcePath: filepath.Join(tempDir, "tiled-report-test.yaml"),
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Screens: []WorkflowScreen{{
			ID:             "patient",
			Label:          "Patient",
			Route:          "/triage/patient",
			OutputName:     "patient",
			ReferenceImage: referencePath,
		}},
	}

	service := NewService(nil)
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	if len(result.Entries) != 1 {
		t.Fatalf("unexpected entry count: %d", len(result.Entries))
	}
	entry := result.Entries[0]
	if entry.MissingCurrent {
		t.Fatal("unstitched tiled capture should not be treated as a missing current artifact")
	}
	if entry.DiffImagePath != "" || entry.DiffEntry != nil {
		t.Fatalf("unstitched tiled capture should skip diff, got path=%q entry=%+v", entry.DiffImagePath, entry.DiffEntry)
	}
	foundWarning := false
	for _, warning := range entry.Warnings {
		if warning.Code == "tiled_capture_unstitched" {
			foundWarning = true
			break
		}
	}
	if !foundWarning {
		t.Fatalf("expected unstitched tiled warning: %+v", entry.Warnings)
	}
	stagedMetadata := filepath.Join(scenario.Artifacts.ReportDir, "assets", "tiles-patient", filepath.Base(metadataPath))
	if _, statErr := os.Stat(stagedMetadata); statErr != nil {
		t.Fatalf("expected staged tile metadata: %v", statErr)
	}
	stagedTile := filepath.Join(scenario.Artifacts.ReportDir, "assets", "tiles-patient", filepath.Base(tilePath))
	if _, statErr := os.Stat(stagedTile); statErr != nil {
		t.Fatalf("expected staged tile: %v", statErr)
	}
	reportPayload, err := os.ReadFile(result.ReportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	reportHTML := string(reportPayload)
	for _, expected := range []string{"Tiled Capture", "Tile metadata", "Tile 0000", "tiled_capture_unstitched"} {
		if !strings.Contains(reportHTML, expected) {
			t.Fatalf("expected report HTML to contain %q", expected)
		}
	}

	scenario.Screens[0].ReferenceImage = ""
	scenario.Artifacts.ReportDir = filepath.Join(tempDir, "current-only-report")
	currentOnly, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatal(err)
	}
	entry = currentOnly.Entries[0]
	if entry.ComparisonOutcome() != WorkflowComparisonCurrentOnly || entry.Status.Level != workflowStatusWarning ||
		entry.MissingCurrent || entry.MissingReference || entry.DiffEntry != nil ||
		len(entry.Warnings) != 1 || entry.Warnings[0].Code != "tiled_capture_unstitched" {
		t.Fatalf("unexpected current-only tile coverage: %+v", entry)
	}
	if _, err := os.Stat(filepath.Join(scenario.Artifacts.ReportDir, "assets", "tiles-patient", filepath.Base(tilePath))); err != nil {
		t.Fatalf("expected staged current-only tile: %v", err)
	}

	// The tile metadata describes the latest capture, even if an older full image is still present.
	writeWorkflowReferencePixel(t, currentPath, color.NRGBA{A: 255})
	if err := os.WriteFile(tilePath, []byte("truncated tile"), 0o600); err != nil {
		t.Fatal(err)
	}
	scenario.Artifacts.ReportDir = filepath.Join(tempDir, "unusable-tile-report")
	unusable, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatal(err)
	}
	entry = unusable.Entries[0]
	if !entry.MissingCurrent || entry.Status.Level != workflowStatusError || entry.ComparisonOutcome() != WorkflowComparisonCurrentOnly {
		t.Fatalf("expected an error when no tiles are usable: %+v", entry)
	}
	for _, rel := range []string{"screens/1/current/patient.png", "tiles-patient/" + filepath.Base(tilePath)} {
		if _, err := os.Stat(filepath.Join(scenario.Artifacts.ReportDir, "assets", rel)); !os.IsNotExist(err) {
			t.Fatalf("unexpected staged evidence %q: %v", rel, err)
		}
	}
}

func TestGenerateWorkflowReportRejectsUnusableCurrentEvidence(t *testing.T) {
	root := t.TempDir()
	currentDir := filepath.Join(root, "current")
	goodPath := filepath.Join(currentDir, "healthy.png")
	writeWorkflowReferencePixel(t, goodPath, color.NRGBA{A: 255})
	png, err := os.ReadFile(goodPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(currentDir, "corrupt.png"), png[:40], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(currentDir, "directory.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantDiagnostics := map[string]string{
		"corrupt":   "could not be decoded",
		"directory": "expected a regular file",
	}
	if os.Geteuid() != 0 && runtime.GOOS != "windows" {
		if err := os.WriteFile(filepath.Join(currentDir, "unreadable.png"), png, 0); err != nil {
			t.Fatal(err)
		}
		wantDiagnostics["unreadable"] = "permission denied"
	}
	scenario := WorkflowScenario{
		ID: "current-validation", SourceDir: root,
		Environment: WorkflowEnvironment{BaseURL: "http://localhost:8383"},
		Artifacts:   WorkflowArtifactLayout{Root: root},
		Screens:     []WorkflowScreen{{ID: "healthy", Route: "/healthy"}},
	}
	for id := range wantDiagnostics {
		scenario.Screens = append(scenario.Screens, WorkflowScreen{ID: id, Route: "/" + id})
	}
	report, err := NewService(nil).GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatal(err)
	}
	if healthy := report.Entries[0]; healthy.MissingCurrent || healthy.Status.Level != workflowStatusSuccess {
		t.Fatalf("expected healthy current-only capture to remain ready: %+v", healthy)
	}
	if report.Status.Level != workflowStatusError {
		t.Fatalf("expected report error from unavailable captures: %+v", report.Status)
	}
	for index, entry := range report.Entries[1:] {
		if !entry.MissingCurrent || entry.MissingReference || entry.Status.Level != workflowStatusError ||
			entry.ComparisonOutcome() != WorkflowComparisonCurrentOnly || len(entry.Warnings) != 1 ||
			!strings.Contains(entry.Warnings[0].Message, wantDiagnostics[entry.ScreenID]) {
			t.Fatalf("unexpected diagnostic for %s: %+v", entry.ScreenID, entry)
		}
		asset := filepath.Join(filepath.Dir(report.ReportPath), "assets", "screens", fmt.Sprint(index+2), "current", entry.ScreenID+".png")
		if _, err := os.Stat(asset); !os.IsNotExist(err) {
			t.Fatalf("unusable current asset %q was staged: %v", asset, err)
		}
	}
}

func TestGenerateWorkflowReportUsesComparisonAssets(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{
		{R: 255, G: 255, B: 255, A: 255},
		{R: 230, G: 230, B: 255, A: 255},
		{R: 210, G: 210, B: 255, A: 255},
		{R: 190, G: 190, B: 255, A: 255},
	}); err != nil {
		t.Fatalf("writeTestPNG reference: %v", err)
	}
	if err := writeTestPNG(currentPath, []color.NRGBA{
		{R: 255, G: 255, B: 255, A: 255},
		{R: 255, G: 245, B: 245, A: 255},
		{R: 255, G: 235, B: 235, A: 255},
		{R: 255, G: 225, B: 225, A: 255},
	}); err != nil {
		t.Fatalf("writeTestPNG current: %v", err)
	}

	scenario := WorkflowScenario{
		ID:         "report-compare-test",
		Label:      "Report Compare Test",
		SourceDir:  tempDir,
		SourcePath: filepath.Join(tempDir, "report-compare-test.yaml"),
		Stories: map[string]WorkflowStory{
			"D1": {ID: "D1", Title: "Patient review"},
		},
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Defaults: WorkflowDefaults{
			Comparison: WorkflowComparison{
				Mode: WorkflowComparisonModeContentOnly,
				CurrentCrop: &WorkflowCompareRect{
					X: 0, Y: 0, Width: 4, Height: 1,
				},
				ReferenceCrop: &WorkflowCompareRect{
					X: 1, Y: 0, Width: 2, Height: 1,
				},
				ResizeTo: WorkflowComparisonResizeCurrent,
			},
		},
		Screens: []WorkflowScreen{
			{
				ID:             "patient",
				Label:          "Patient",
				Route:          "/triage/patient",
				OutputName:     "patient",
				ReferenceImage: referencePath,
				PrimaryStories: []string{"D1"},
			},
		},
	}

	service := NewService(nil)
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	entry := result.Entries[0]
	if entry.Status.Level != workflowStatusInfo {
		t.Fatalf("expected info entry status for visual diff, got %+v", entry.Status)
	}
	if result.Stories[0].Status.Level != workflowStatusInfo {
		t.Fatalf("expected info story status for visual diff, got %+v", result.Stories[0].Status)
	}
	if result.Status.Level != workflowStatusInfo {
		t.Fatalf("expected info report status for visual diff, got %+v", result.Status)
	}
	if entry.ComparedCurrentImagePath == "" || entry.ComparedReferenceImagePath == "" {
		t.Fatalf("expected compared image paths, got current=%q reference=%q", entry.ComparedCurrentImagePath, entry.ComparedReferenceImagePath)
	}
	if filepath.Base(entry.ComparedCurrentImagePath) != "patient-current.png" {
		t.Fatalf("unexpected compared current asset: %s", entry.ComparedCurrentImagePath)
	}
	if filepath.Base(entry.ComparedReferenceImagePath) != "patient-reference.png" {
		t.Fatalf("unexpected compared reference asset: %s", entry.ComparedReferenceImagePath)
	}

	currentCompared, err := loadImage(entry.ComparedCurrentImagePath)
	if err != nil {
		t.Fatalf("load compared current: %v", err)
	}
	referenceCompared, err := loadImage(entry.ComparedReferenceImagePath)
	if err != nil {
		t.Fatalf("load compared reference: %v", err)
	}
	if currentCompared.Bounds().Size() != image.Pt(4, 1) {
		t.Fatalf("unexpected compared current size: %v", currentCompared.Bounds().Size())
	}
	if referenceCompared.Bounds().Size() != image.Pt(4, 1) {
		t.Fatalf("unexpected compared reference size: %v", referenceCompared.Bounds().Size())
	}
	if _, err := os.Stat(filepath.Join(scenario.Artifacts.ReportDir, "assets", "screens", "1", "current", "patient-current.png")); err != nil {
		t.Fatalf("expected staged compared current image asset: %v", err)
	}
	if _, err := os.Stat(filepath.Join(scenario.Artifacts.ReportDir, "assets", "screens", "1", "reference", "patient-reference.png")); err != nil {
		t.Fatalf("expected staged compared reference image asset: %v", err)
	}
}

func TestGenerateWorkflowReportRunsSemanticDiffChangedOnly(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("write reference: %v", err)
	}
	if err := writeTestPNG(currentPath, []color.NRGBA{{R: 200, G: 200, B: 200, A: 255}}); err != nil {
		t.Fatalf("write current: %v", err)
	}
	provider := &fakeSemanticProvider{resp: SemanticProviderResponse{
		Provider: "openai",
		Model:    "gpt-test",
		RawText:  `{"summary":"Primary CTA moved","verdict":"needs_review","severity":"major","differences":[{"area":"CTA","description":"CTA moved lower","severity":"major","evidence":"button appears lower"}]}`,
	}}
	scenario := WorkflowScenario{
		ID:         "semantic-report-test",
		Label:      "Semantic Report Test",
		SourceDir:  tempDir,
		SourcePath: filepath.Join(tempDir, "semantic-report-test.yaml"),
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Defaults: WorkflowDefaults{
			SemanticDiff: WorkflowSemanticDiff{
				Enabled:  new(true),
				Provider: "openai",
				Model:    "gpt-test",
				Mode:     SemanticDiffModeFocused,
				Run:      SemanticDiffRunChangedOnly,
				Focus:    []string{"primary CTA"},
			},
		},
		Screens: []WorkflowScreen{{
			ID:             "patient",
			Label:          "Patient",
			Route:          "/triage/patient",
			OutputName:     "patient",
			ReferenceImage: referencePath,
		}},
	}
	service := NewServiceWithOptions(nil, Options{
		SemanticDiff: SemanticDiffOptions{
			Providers: map[string]SemanticDiffProvider{"openai": provider},
		},
	})
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	entry := result.Entries[0]
	if entry.SemanticDiff == nil {
		t.Fatal("expected semantic diff result")
	}
	if entry.SemanticDiff.Summary != "Primary CTA moved" || entry.SemanticMetadataPath == "" {
		t.Fatalf("unexpected semantic result: %#v", entry.SemanticDiff)
	}
	if len(provider.lastReq.Images) != 3 {
		t.Fatalf("expected semantic provider to receive current/reference/diff images, got %d", len(provider.lastReq.Images))
	}
	if _, err := os.Stat(entry.SemanticMetadataPath); err != nil {
		t.Fatalf("expected semantic metadata path: %v", err)
	}
	reportHTML, err := os.ReadFile(result.ReportPath)
	if err != nil {
		t.Fatalf("read report html: %v", err)
	}
	if !strings.Contains(string(reportHTML), "Semantic Diff") || !strings.Contains(string(reportHTML), "Primary CTA moved") || !strings.Contains(string(reportHTML), "CTA moved lower") {
		t.Fatalf("expected semantic findings in report html")
	}
}

func TestGenerateWorkflowReportUsesDefaultBuiltInSemanticProvider(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer workflow-key" {
			t.Fatalf("expected OpenAI auth header, got %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"gpt-test","output":[{"type":"message","content":[{"type":"output_text","text":"{\"summary\":\"Workflow semantic ok\",\"verdict\":\"needs_review\",\"severity\":\"minor\"}"}]}]}`))
	}))
	defer server.Close()

	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("write reference: %v", err)
	}
	if err := writeTestPNG(currentPath, []color.NRGBA{{R: 200, G: 200, B: 200, A: 255}}); err != nil {
		t.Fatalf("write current: %v", err)
	}

	scenario := WorkflowScenario{
		ID:        "semantic-default-provider-test",
		SourceDir: tempDir,
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Defaults: WorkflowDefaults{
			SemanticDiff: WorkflowSemanticDiff{
				Enabled:  new(true),
				Provider: "openai",
				Model:    "gpt-test",
				Run:      SemanticDiffRunAlways,
			},
		},
		Screens: []WorkflowScreen{{
			ID:             "patient",
			Route:          "/triage/patient",
			OutputName:     "patient",
			ReferenceImage: referencePath,
		}},
	}
	service := NewServiceWithOptions(nil, Options{SemanticDiff: SemanticDiffOptions{
		CredentialResolver: func(context.Context, string) (string, error) { return "workflow-key", nil },
		OpenAIBaseURL:      server.URL,
	}})
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected one built-in provider call, got %d", calls)
	}
	if result.Entries[0].SemanticDiff == nil || result.Entries[0].SemanticDiff.Summary != "Workflow semantic ok" {
		t.Fatalf("unexpected semantic result: %#v", result.Entries[0].SemanticDiff)
	}
}

func TestGenerateWorkflowReportUsesCodexCLIProvider(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fake uses POSIX sh")
	}
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("write reference: %v", err)
	}
	if err := writeTestPNG(currentPath, []color.NRGBA{{R: 200, G: 200, B: 200, A: 255}}); err != nil {
		t.Fatalf("write current: %v", err)
	}
	fake := writeWorkflowFakeCodex(t, tempDir, `#!/bin/sh
cat >/dev/null
printf '{"summary":"Workflow codex ok","verdict":"no_meaningful_change","severity":"info"}\n'
`)

	scenario := WorkflowScenario{
		ID:        "semantic-codex-provider-test",
		SourceDir: tempDir,
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Defaults: WorkflowDefaults{
			SemanticDiff: WorkflowSemanticDiff{
				Enabled:  new(true),
				Provider: "codex-cli",
				Model:    "gpt-test",
				Run:      SemanticDiffRunAlways,
			},
		},
		Screens: []WorkflowScreen{{
			ID:             "patient",
			Route:          "/triage/patient",
			OutputName:     "patient",
			ReferenceImage: referencePath,
		}},
	}
	service := NewServiceWithOptions(nil, Options{SemanticDiff: SemanticDiffOptions{
		LLMs: llms.Options{CodexCLI: llms.CodexCLIOptions{CommandPath: fake}},
	}})
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	if result.Entries[0].SemanticDiff == nil || result.Entries[0].SemanticDiff.Summary != "Workflow codex ok" {
		t.Fatalf("unexpected semantic result: %#v", result.Entries[0].SemanticDiff)
	}
}

func TestGenerateWorkflowReportUsesRegisteredLLMSProvider(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("write reference: %v", err)
	}
	if err := writeTestPNG(currentPath, []color.NRGBA{{R: 200, G: 200, B: 200, A: 255}}); err != nil {
		t.Fatalf("write current: %v", err)
	}
	provider := &recordingLLMSProvider{name: "local-fake", resp: llms.Response{
		Provider: "local-fake",
		Model:    "local-model",
		RawText:  `{"summary":"Workflow local provider ok","verdict":"no_meaningful_change","severity":"info"}`,
	}}
	scenario := WorkflowScenario{
		ID:        "semantic-local-provider-test",
		SourceDir: tempDir,
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Defaults: WorkflowDefaults{
			SemanticDiff: WorkflowSemanticDiff{
				Enabled:  new(true),
				Provider: "local-fake",
				Model:    "local-model",
				Run:      SemanticDiffRunAlways,
			},
		},
		Screens: []WorkflowScreen{{
			ID:             "patient",
			Route:          "/triage/patient",
			OutputName:     "patient",
			ReferenceImage: referencePath,
		}},
	}
	service := NewServiceWithOptions(nil, Options{SemanticDiff: SemanticDiffOptions{
		LLMs: llms.Options{Providers: map[string]llms.Provider{"local-fake": provider}},
	}})
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	if provider.lastReq.Provider != "local-fake" || provider.lastReq.Model != "local-model" {
		t.Fatalf("registered LLM provider was not selected: %#v", provider.lastReq)
	}
	if result.Entries[0].SemanticDiff == nil || result.Entries[0].SemanticDiff.Summary != "Workflow local provider ok" {
		t.Fatalf("unexpected semantic result: %#v", result.Entries[0].SemanticDiff)
	}
}

func TestWorkflowSemanticDiffChangedOnlySkipsUnchanged(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("write reference: %v", err)
	}
	if err := writeTestPNG(currentPath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("write current: %v", err)
	}
	provider := &fakeSemanticProvider{resp: SemanticProviderResponse{
		Provider: "openai",
		RawText:  `{"summary":"ok","verdict":"no_meaningful_change","severity":"info"}`,
	}}
	scenario := WorkflowScenario{
		ID:        "semantic-skip-test",
		SourceDir: tempDir,
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Defaults: WorkflowDefaults{
			SemanticDiff: WorkflowSemanticDiff{
				Enabled:  new(true),
				Provider: "openai",
				Run:      SemanticDiffRunChangedOnly,
			},
		},
		Screens: []WorkflowScreen{{
			ID:             "patient",
			Route:          "/triage/patient",
			OutputName:     "patient",
			ReferenceImage: referencePath,
		}},
	}
	service := NewServiceWithOptions(nil, Options{SemanticDiff: SemanticDiffOptions{Providers: map[string]SemanticDiffProvider{"openai": provider}}})
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	if result.Entries[0].SemanticDiff != nil {
		t.Fatalf("expected semantic diff to be skipped for unchanged pixel diff")
	}
	if provider.lastReq.Prompt != "" {
		t.Fatalf("expected provider not to be called")
	}
}

func TestWorkflowSemanticDiffProviderFailureBecomesWarning(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("write reference: %v", err)
	}
	if err := writeTestPNG(currentPath, []color.NRGBA{{R: 200, G: 200, B: 200, A: 255}}); err != nil {
		t.Fatalf("write current: %v", err)
	}
	scenario := WorkflowScenario{
		ID:        "semantic-warning-test",
		SourceDir: tempDir,
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Defaults: WorkflowDefaults{
			SemanticDiff: WorkflowSemanticDiff{
				Enabled:  new(true),
				Provider: "openai",
				Model:    "gpt-test",
				Run:      SemanticDiffRunAlways,
			},
		},
		Screens: []WorkflowScreen{{
			ID:             "patient",
			Route:          "/triage/patient",
			OutputName:     "patient",
			ReferenceImage: referencePath,
		}},
	}
	providerErr := newCaptureError(CodeProviderRateLimited, "semantic_llms_provider", "openai rate limited the semantic diff request; retry after 10", nil).
		WithMetadata("provider", "openai").
		WithMetadata("status_code", "429").
		WithMetadata("retry_after", "10")
	service := NewServiceWithOptions(nil, Options{SemanticDiff: SemanticDiffOptions{
		Providers: map[string]SemanticDiffProvider{"openai": &fakeSemanticProvider{name: "openai", err: providerErr}},
	}})
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	if result.Entries[0].SemanticDiff != nil {
		t.Fatal("expected no semantic result after provider failure")
	}
	if len(result.Entries[0].Warnings) == 0 || result.Entries[0].Status.Level != workflowStatusWarning {
		t.Fatalf("expected semantic provider failure warning, got entry %#v", result.Entries[0])
	}
	warning := result.Entries[0].Warnings[0]
	if warning.Code != string(CodeProviderRateLimited) || warning.Metadata["retry_after"] != "10" || strings.Contains(fmt.Sprint(warning.Metadata), "OPENAI_API_KEY") {
		t.Fatalf("expected safe provider diagnostics in warning, got %#v", warning)
	}
}

func TestWorkflowSemanticDiffRawResponseRequiresProcessEnablement(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	currentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	rawPath := filepath.Join(tempDir, "semantic.raw.txt")
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("write reference: %v", err)
	}
	if err := writeTestPNG(currentPath, []color.NRGBA{{R: 200, G: 200, B: 200, A: 255}}); err != nil {
		t.Fatalf("write current: %v", err)
	}
	scenario := WorkflowScenario{
		ID:        "semantic-raw-test",
		SourceDir: tempDir,
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Defaults: WorkflowDefaults{
			SemanticDiff: WorkflowSemanticDiff{
				Enabled:            new(true),
				Provider:           "openai",
				Model:              "gpt-test",
				Run:                SemanticDiffRunAlways,
				PersistRawResponse: true,
				RawResponsePath:    rawPath,
			},
		},
		Screens: []WorkflowScreen{{
			ID:             "patient",
			Route:          "/triage/patient",
			OutputName:     "patient",
			ReferenceImage: referencePath,
		}},
	}
	service := NewServiceWithOptions(nil, Options{SemanticDiff: SemanticDiffOptions{
		Providers: map[string]SemanticDiffProvider{"openai": &fakeSemanticProvider{name: "openai", resp: SemanticProviderResponse{
			Provider: "openai",
			Model:    "gpt-test",
			RawText:  `{"summary":"ok","verdict":"no_meaningful_change","severity":"info"}`,
		}}},
	}})
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	if result.Entries[0].SemanticDiff == nil {
		t.Fatal("expected semantic diff result")
	}
	if result.Entries[0].SemanticDiff.RawResponsePath != "" {
		t.Fatalf("expected raw response path to be omitted without process enablement: %#v", result.Entries[0].SemanticDiff)
	}
	if _, err := os.Stat(rawPath); !os.IsNotExist(err) {
		t.Fatalf("expected raw response file to be absent, stat err=%v", err)
	}
}

func TestWorkflowSemanticDiffRejectsCredentialFields(t *testing.T) {
	tempDir := t.TempDir()
	referencePath := filepath.Join(tempDir, "reference.png")
	if err := writeTestPNG(referencePath, []color.NRGBA{{A: 255}}); err != nil {
		t.Fatalf("write reference: %v", err)
	}
	scenario := WorkflowScenario{
		ID:        "semantic-credential-test",
		SourceDir: tempDir,
		Environment: WorkflowEnvironment{
			BaseURL: "http://localhost:8383",
		},
		Defaults: WorkflowDefaults{
			SemanticDiff: WorkflowSemanticDiff{
				Enabled: new(true),
				APIKey:  "secret",
			},
		},
		Screens: []WorkflowScreen{{
			ID:             "patient",
			Route:          "/triage/patient",
			ReferenceImage: referencePath,
		}},
	}
	if err := normalizeWorkflowScenario(&scenario, WorkflowOptions{}); err == nil {
		t.Fatal("expected semantic diff credential validation error")
	}
}

func TestWorkflowSemanticDiffPolicyCanEscalate(t *testing.T) {
	result := SemanticDiffResult{Severity: SemanticDiffSeverityMajor, Verdict: SemanticDiffVerdictRegression}
	if workflowSemanticDiffFailsPolicy(WorkflowSemanticDiff{AdvisoryPolicy: SemanticDiffAdvisoryOnly, FailureSeverity: SemanticDiffSeverityMajor}, result) {
		t.Fatal("expected advisory policy to avoid semantic failure")
	}
	if !workflowSemanticDiffFailsPolicy(WorkflowSemanticDiff{AdvisoryPolicy: SemanticDiffAdvisoryEnforce, FailureSeverity: SemanticDiffSeverityMajor}, result) {
		t.Fatal("expected major severity to fail explicit policy")
	}
	if !workflowSemanticDiffFailsPolicy(WorkflowSemanticDiff{AdvisoryPolicy: SemanticDiffAdvisoryEnforce, FailureVerdicts: []SemanticDiffVerdict{SemanticDiffVerdictRegression}}, result) {
		t.Fatal("expected regression verdict to fail explicit policy")
	}
}

func TestApplyWorkflowCaptureDefaultsWaitForFunction(t *testing.T) {
	req := CaptureRequest{}
	applyWorkflowCaptureDefaults(&req, WorkflowDefaults{
		WaitForFunction: "window.defaultReady",
	})
	if req.WaitForFunction != "window.defaultReady" {
		t.Fatalf("expected workflow default wait_for_function, got %q", req.WaitForFunction)
	}

	req = CaptureRequest{WaitForFunction: "window.screenReady"}
	applyWorkflowCaptureDefaults(&req, WorkflowDefaults{
		WaitForFunction: "window.defaultReady",
	})
	if req.WaitForFunction != "window.screenReady" {
		t.Fatalf("screen wait_for_function should override default, got %q", req.WaitForFunction)
	}
}

func TestApplyWorkflowCaptureDefaultsMergesAuthAndGuards(t *testing.T) {
	req := CaptureRequest{
		Auth: CaptureAuth{
			Headers: []CaptureHeader{{Name: "X-Test", Value: "screen-secret"}},
		},
		Guards: CaptureGuards{FailOnSelector: []string{"form.login"}},
	}
	applyWorkflowCaptureDefaults(&req, WorkflowDefaults{
		Auth: CaptureAuth{
			CookieJar: "cookies.txt",
			Headers:   []CaptureHeader{{Name: "X-Test", Value: "default-secret"}, {Name: "X-Default", Value: "default"}},
			Cookies:   []CaptureCookie{{Name: "sid", Value: "cookie", Path: "/"}},
		},
		Guards: CaptureGuards{
			ExpectURL: "/admin",
			FailOnURL: []string{"/login"},
		},
	})
	if req.Auth.CookieJar != "cookies.txt" || len(req.Auth.Cookies) != 1 {
		t.Fatalf("auth defaults were not applied: %#v", req.Auth)
	}
	if len(req.Auth.Headers) != 2 || req.Auth.Headers[0].Name != "X-Test" || req.Auth.Headers[0].Value != "screen-secret" {
		t.Fatalf("headers were not merged/replaced: %#v", req.Auth.Headers)
	}
	if req.Guards.ExpectURL != "/admin" || len(req.Guards.FailOnURL) != 1 || len(req.Guards.FailOnSelector) != 1 {
		t.Fatalf("guards were not merged: %#v", req.Guards)
	}
}

func TestGenerateWorkflowReportRendersMultiScreenStoryComparison(t *testing.T) {
	tempDir := t.TempDir()
	patientReferencePath := filepath.Join(tempDir, "patient-reference.png")
	recommendationReferencePath := filepath.Join(tempDir, "recommendation-reference.png")
	patientCurrentPath := filepath.Join(tempDir, "artifacts", "current", "patient.png")
	recommendationCurrentPath := filepath.Join(tempDir, "artifacts", "current", "recommendation.png")

	for _, fixture := range []struct {
		path   string
		pixels []color.NRGBA
	}{
		{
			path: patientReferencePath,
			pixels: []color.NRGBA{
				{R: 255, G: 255, B: 255, A: 255},
				{R: 245, G: 245, B: 255, A: 255},
			},
		},
		{
			path: recommendationReferencePath,
			pixels: []color.NRGBA{
				{R: 255, G: 255, B: 255, A: 255},
				{R: 255, G: 245, B: 245, A: 255},
			},
		},
		{
			path: patientCurrentPath,
			pixels: []color.NRGBA{
				{R: 255, G: 255, B: 255, A: 255},
				{R: 235, G: 235, B: 255, A: 255},
			},
		},
		{
			path: recommendationCurrentPath,
			pixels: []color.NRGBA{
				{R: 255, G: 255, B: 255, A: 255},
				{R: 255, G: 235, B: 235, A: 255},
			},
		},
	} {
		if err := writeTestPNG(fixture.path, fixture.pixels); err != nil {
			t.Fatalf("writeTestPNG %s: %v", filepath.Base(fixture.path), err)
		}
	}

	scenario := WorkflowScenario{
		ID:         "report-multi-story-test",
		Label:      "Report Multi Story Test",
		SourceDir:  tempDir,
		SourcePath: filepath.Join(tempDir, "report-multi-story-test.yaml"),
		Stories: map[string]WorkflowStory{
			"D1": {ID: "D1", Title: "Provider reviews multiple linked screens"},
		},
		Environment: WorkflowEnvironment{
			BaseURL:      "http://localhost:8383",
			ReportFormat: WorkflowReportFormatHTML,
		},
		Artifacts: WorkflowArtifactLayout{
			Root:       filepath.Join(tempDir, "artifacts"),
			CurrentDir: filepath.Join(tempDir, "artifacts", "current"),
			DiffDir:    filepath.Join(tempDir, "artifacts", "diff"),
			ReportDir:  filepath.Join(tempDir, "artifacts", "report"),
		},
		Screens: []WorkflowScreen{
			{
				ID:             "patient",
				Label:          "Patient",
				Route:          "/triage/patient",
				OutputName:     "patient",
				ReferenceImage: patientReferencePath,
				PrimaryStories: []string{"D1"},
			},
			{
				ID:             "recommendation",
				Label:          "Recommendation",
				Route:          "/triage/recommendation",
				OutputName:     "recommendation",
				ReferenceImage: recommendationReferencePath,
				PrimaryStories: []string{"D1"},
			},
		},
	}

	service := NewService(nil)
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatalf("GenerateWorkflowReport returned error: %v", err)
	}
	if len(result.Stories) != 1 {
		t.Fatalf("unexpected story count: %d", len(result.Stories))
	}
	if got := result.Stories[0].ScreenIDs; len(got) != 2 || got[0] != "patient" || got[1] != "recommendation" {
		t.Fatalf("unexpected story screen ids: %#v", got)
	}

	reportHTML, err := os.ReadFile(result.ReportPath)
	if err != nil {
		t.Fatalf("read report html: %v", err)
	}
	reportMarkup := string(reportHTML)
	for _, expected := range []string{
		`data-story="D1"`,
		`data-screen-id="patient" data-thumb-index="0"`,
		`data-screen-id="recommendation" data-thumb-index="1"`,
		`aria-controls="story-detail-0"`,
		`aria-label="Current image reveal"`,
		`aria-label="Next story capture"`,
	} {
		if !strings.Contains(reportMarkup, expected) {
			t.Fatalf("expected report html to contain %q", expected)
		}
	}
	if strings.Count(reportMarkup, "data-thumb-index=") != 2 {
		t.Fatalf("expected exactly two story comparison thumbnails, got %d", strings.Count(reportMarkup, "data-thumb-index="))
	}
}

func writeWorkflowStoryFixture(t *testing.T, path string) {
	t.Helper()
	payload := `# Workflow Stories

| Code | Priority | User Story | Acceptance Criteria | Notes |
| ---- | -------- | ---------- | ------------------- | ----- |
| D1 | P1 | As a tester, I want to review a captured page. | Page renders<br>Capture is stable | Fixture story |

## Wireframe References
`
	if err := os.WriteFile(path, []byte(payload), 0o644); err != nil {
		t.Fatalf("write story fixture: %v", err)
	}
}

func writeWorkflowFakeCodex(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "codex-fake")
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("write fake codex: %v", err)
	}
	return path
}

func writeWorkflowScenarioFixture(t *testing.T, dir string) string {
	t.Helper()
	storyPath := filepath.Join(dir, "stories.md")
	referencePath := filepath.Join(dir, "reference.png")
	writeWorkflowStoryFixture(t, storyPath)
	if err := writeTestPNG(referencePath, []color.NRGBA{{R: 255, G: 255, B: 255, A: 255}}); err != nil {
		t.Fatalf("write reference fixture: %v", err)
	}
	scenarioPath := filepath.Join(dir, "scenario.yaml")
	payload := `id: fixture-flow
label: Fixture Flow
story_source: stories.md
environment:
  base_url: http://localhost:8383
artifacts:
  root: artifacts
  reference_dir: .
defaults:
  viewport:
    width: 1024
    height: 1200
  full_page: true
stories: {}
screens:
  - id: patient
    label: Patient
    route: /triage/patient
    output_name: patient
    reference_image: reference.png
    primary_stories:
      - D1
`
	if err := os.WriteFile(scenarioPath, []byte(payload), 0o644); err != nil {
		t.Fatalf("write scenario fixture: %v", err)
	}
	return scenarioPath
}

func TestLoadWorkflowScenarioReferenceValidation(t *testing.T) {
	root := t.TempDir()
	unreadable := filepath.Join(root, "private.png")
	if err := os.WriteFile(unreadable, []byte("fixture"), 0); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path, source, want string
	}{
		{name: "omitted", path: "  "},
		{name: "source without reference", source: "Fixture A", want: "reference_source requires reference_image"},
		{name: "missing", path: "missing.png", want: "no such file"},
		{name: "directory", path: ".", want: "regular file"},
		{name: "unreadable", path: "private.png", want: "permission denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "unreadable" && os.Geteuid() == 0 {
				t.Skip("root can open files with no read permissions")
			}
			scenarioPath := filepath.Join(root, "workflow.yaml")
			content := fmt.Sprintf("id: fixture\nenvironment:\n  base_url: http://localhost:8383\nscreens:\n  - id: reviewed-page\n    route: /review\n    reference_image: %q\n    reference_source: %q\n", tc.path, tc.source)
			if err := os.WriteFile(scenarioPath, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			scenario, err := LoadWorkflowScenario(scenarioPath)
			if tc.want == "" {
				if err != nil || scenario.Screens[0].ReferenceImage != "" {
					t.Fatalf("expected intentional reference omission, got %+v, %v", scenario, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "reviewed-page") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected screen and diagnostic %q, got %v", tc.want, err)
			}
			if tc.path != "" && !strings.Contains(err.Error(), filepath.Join(root, tc.path)) {
				t.Fatalf("expected configured path in error: %v", err)
			}
		})
	}
}

func TestGenerateWorkflowReportReferenceCoverage(t *testing.T) {
	root := t.TempDir()
	scenario := WorkflowScenario{
		ID: "reference-coverage", SourceDir: root,
		Environment: WorkflowEnvironment{BaseURL: "http://localhost:8383"},
		Artifacts: WorkflowArtifactLayout{
			CurrentDir: filepath.Join(root, "current"), DiffDir: filepath.Join(root, "diff"),
			ReportDir: filepath.Join(root, "report"),
		},
		Stories: map[string]WorkflowStory{"D1": {ID: "D1", Title: "Review evidence"}},
		Defaults: WorkflowDefaults{SemanticDiff: WorkflowSemanticDiff{
			Enabled: new(true), Provider: "openai", Model: "gpt-test", Run: SemanticDiffRunAlways,
		}},
	}
	fixtures := []struct {
		id, level string
		outcome   WorkflowComparisonOutcome
	}{
		{"changed", workflowStatusInfo, WorkflowComparisonChanged},
		{"current", workflowStatusSuccess, WorkflowComparisonCurrentOnly},
		{"unchanged", workflowStatusSuccess, WorkflowComparisonUnchanged},
		{"corrupt", workflowStatusWarning, WorkflowComparisonUnavailable},
	}
	capturePixel := color.NRGBA{A: 255}
	for _, fixture := range fixtures {
		screen := WorkflowScreen{ID: fixture.id, Route: "/" + fixture.id, PrimaryStories: []string{"D1"}}
		writeWorkflowReferencePixel(t, filepath.Join(scenario.Artifacts.CurrentDir, fixture.id+".png"), capturePixel)
		switch fixture.id {
		case "changed":
			screen.ReferenceImage = filepath.Join(root, "changed-reference.png")
			screen.ReferenceSource = "  Fixture <A>  "
			writeWorkflowReferencePixel(t, screen.ReferenceImage, color.NRGBA{R: 255, A: 255})
		case "unchanged":
			screen.ReferenceImage = filepath.Join(root, "legacy-reference.png")
			writeWorkflowReferencePixel(t, screen.ReferenceImage, capturePixel)
		case "corrupt":
			screen.ReferenceImage = filepath.Join(root, "corrupt-reference.png")
			if err := os.WriteFile(screen.ReferenceImage, []byte("bad image"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if fixture.id == "current" || fixture.id == "corrupt" {
			writeWorkflowReferencePixel(t, filepath.Join(scenario.Artifacts.DiffDir, fixture.id+".png"), capturePixel)
		}
		scenario.Screens = append(scenario.Screens, screen)
	}
	scenario.Screens[0].SupportingStories = []string{"D1"}
	providerCalls := 0
	provider := &fakeSemanticProvider{
		resp:      SemanticProviderResponse{RawText: "{\"summary\":\"Fixture review\",\"verdict\":\"no_meaningful_change\",\"severity\":\"info\"}"},
		onCompare: func(SemanticProviderRequest) { providerCalls++ },
	}
	service := NewServiceWithOptions(nil, Options{SemanticDiff: SemanticDiffOptions{
		Providers: map[string]SemanticDiffProvider{"openai": provider},
	}})
	report, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatal(err)
	}
	wantCoverage := WorkflowComparisonCoverage{Changed: 1, Unchanged: 1, CurrentOnly: 1, Unavailable: 1}
	if report.ComparisonCoverage() != wantCoverage || len(report.Stories) != 1 || report.Stories[0].Coverage != wantCoverage {
		t.Fatalf("expected one of each outcome in report and story, got %v and %+v", report.ComparisonCoverage(), report.Stories)
	}
	if providerCalls != 2 {
		t.Fatalf("expected provider calls for completed comparisons only, got %d", providerCalls)
	}
	for i, fixture := range fixtures {
		entry := report.Entries[i]
		if entry.ComparisonOutcome() != fixture.outcome || entry.Status.Level != fixture.level || entry.MissingReference {
			t.Fatalf("%s has unexpected coverage/severity: %+v", fixture.id, entry)
		}
		if (fixture.id == "current" || fixture.id == "corrupt") && (entry.DiffImagePath != "" || entry.DiffEntry != nil || entry.SemanticDiff != nil) {
			t.Fatalf("%s exposed unusable or stale comparison evidence: %+v", fixture.id, entry)
		}
	}
	if report.Entries[0].ReferenceSource != "Fixture <A>" || len(report.Entries[1].Warnings) != 0 || len(report.Entries[3].Warnings) == 0 {
		t.Fatalf("unexpected provenance or warnings: %+v", report.Entries)
	}
	for _, rel := range []string{"2/diff/current.png", "4/diff/corrupt.png", "4/reference/corrupt-reference.png"} {
		if _, err := os.Stat(filepath.Join(scenario.Artifacts.ReportDir, "assets", "screens", rel)); !os.IsNotExist(err) {
			t.Fatalf("unusable asset %s was staged: %v", rel, err)
		}
	}
	payload, err := os.ReadFile(report.MetadataPath)
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Entries []map[string]any
	}
	if err := json.Unmarshal(payload, &metadata); err != nil {
		t.Fatal(err)
	}
	if current := metadata.Entries[1]; current["reference_image"] != "" || current["current_only"] != true || current["missing_reference"] != nil || current["diff_entry"] != nil {
		t.Fatalf("unexpected current-only JSON: %+v", current)
	}
	if legacy := metadata.Entries[2]; legacy["reference_image"] == "" || legacy["current_only"] != nil || legacy["reference_source"] != nil {
		t.Fatalf("unexpected legacy JSON: %+v", legacy)
	}
	if metadata.Entries[0]["reference_source"] != "Fixture <A>" {
		t.Fatalf("missing reference source in JSON: %s", payload)
	}
}

func TestGenerateWorkflowReportLateReferenceLoss(t *testing.T) {
	root := t.TempDir()
	scenario := WorkflowScenario{
		ID: "late-reference-loss", SourceDir: root,
		Environment: WorkflowEnvironment{BaseURL: "http://localhost:8383"},
		Artifacts: WorkflowArtifactLayout{
			CurrentDir: filepath.Join(root, "current"), ReportDir: filepath.Join(root, "report"),
		},
	}
	for _, id := range []string{"after-comparison", "before-comparison", "remaining"} {
		reference := filepath.Join(root, id+".png")
		pixel := color.NRGBA{A: 255}
		writeWorkflowReferencePixel(t, reference, pixel)
		writeWorkflowReferencePixel(t, filepath.Join(scenario.Artifacts.CurrentDir, id+".png"), pixel)
		scenario.Screens = append(scenario.Screens, WorkflowScreen{ID: id, Route: "/" + id, ReferenceImage: reference})
	}
	scenario.Screens = append(scenario.Screens, WorkflowScreen{ID: "missing-current", Route: "/missing"})
	service := NewService(nil)
	removedReferences := false
	service.now = func() time.Time {
		if !removedReferences {
			removedReferences = true
			for _, screen := range scenario.Screens[:2] {
				if err := os.Remove(screen.ReferenceImage); err != nil {
					t.Fatal(err)
				}
			}
		}
		return time.Unix(100, 0)
	}
	report, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatal(err)
	}
	after, before, remaining, missing := report.Entries[0], report.Entries[1], report.Entries[2], report.Entries[3]
	if !after.MissingReference || after.Status.Level != workflowStatusError || after.ComparisonOutcome() != WorkflowComparisonUnchanged {
		t.Fatalf("late staging loss must preserve completed comparison: %+v", after)
	}
	if !before.MissingReference || before.Status.Level != workflowStatusError || before.ComparisonOutcome() != WorkflowComparisonUnavailable {
		t.Fatalf("late comparison loss must be unavailable: %+v", before)
	}
	if remaining.MissingReference || remaining.ComparisonOutcome() != WorkflowComparisonUnchanged || remaining.Status.Level != workflowStatusSuccess {
		t.Fatalf("remaining comparison did not render normally: %+v", remaining)
	}
	if !missing.MissingCurrent || missing.MissingReference || missing.ComparisonOutcome() != WorkflowComparisonCurrentOnly || missing.Status.Level != workflowStatusError {
		t.Fatalf("missing current image must retain both current-only intent and error: %+v", missing)
	}
}

func writeWorkflowReferencePixel(t *testing.T, path string, pixel color.NRGBA) {
	t.Helper()
	if err := writeTestPNG(path, []color.NRGBA{pixel}); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateWorkflowReportRendersReviewWorkflow(t *testing.T) {
	root := t.TempDir()
	scenario := WorkflowScenario{
		ID:        "review-flow",
		Label:     "Review flow",
		SourceDir: root,
		Stories: map[string]WorkflowStory{
			"S1": {ID: "S1", Title: "Review a change", AcceptanceCriteria: []string{"Primary action is visible"}},
		},
		Environment: WorkflowEnvironment{BaseURL: "http://localhost:8383"},
		Artifacts:   WorkflowArtifactLayout{Root: root},
	}
	screens := []struct {
		id               string
		reference, after color.NRGBA
		currentOnly      bool
	}{
		{id: "same", reference: color.NRGBA{R: 10, A: 255}, after: color.NRGBA{R: 10, A: 255}},
		{id: "fresh", after: color.NRGBA{G: 10, A: 255}, currentOnly: true},
		{id: "changed", reference: color.NRGBA{B: 10, A: 255}, after: color.NRGBA{B: 250, A: 255}},
	}
	for _, item := range screens {
		screen := WorkflowScreen{ID: item.id, Label: item.id, Route: "/" + item.id, PrimaryStories: []string{"S1"},
			ExpectedElements: []string{"Primary action"}}
		if err := writeTestPNG(filepath.Join(root, "current", item.id+".png"), []color.NRGBA{item.after}); err != nil {
			t.Fatal(err)
		}
		if !item.currentOnly {
			screen.ReferenceImage = filepath.Join(root, "refs", item.id+".png")
			if err := writeTestPNG(screen.ReferenceImage, []color.NRGBA{item.reference}); err != nil {
				t.Fatal(err)
			}
		}
		scenario.Screens = append(scenario.Screens, screen)
	}
	service := NewService(nil)
	service.now = func() time.Time { return time.Date(2026, time.December, 2, 14, 32, 0, 0, time.UTC) }
	result, err := service.GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(result.ReportPath)
	if err != nil {
		t.Fatal(err)
	}
	markup := string(payload)
	for _, expected := range []string{
		`data-review-key="webcap-review:review-flow:2026-12-02T14:32:00Z"`,
		`id="view-signoff" class="view-content"`,
		`data-nav="signoff"`,
		`data-decision-bar="changed"`,
		`data-decision="approve"`, `data-decision="flag"`, `data-decision="rebaseline"`,
		`data-check-key="screen:changed:expected:0"`,
		`data-check-key="story:S1:criteria:0"`,
		`data-story-signoff="S1" data-story-screens="same fresh changed"`,
		`data-queue-screen="fresh"`,
		`data-mode="swipe"`,
		"Download review.json",
		"Comparison</span> Changed 1 · Unchanged 1 · Current only 1 · Comparison unavailable 0",
	} {
		if !strings.Contains(markup, expected) {
			t.Errorf("report HTML lacks %q", expected)
		}
	}
	// Triage lists the most severe captures first; the gallery keeps scenario order.
	if strings.Index(markup, `data-triage-screen="changed"`) > strings.Index(markup, `data-triage-screen="same"`) {
		t.Error("expected the changed capture before the unchanged capture in triage order")
	}
	if strings.Index(markup, `data-screen-id="same" data-status=`) > strings.Index(markup, `data-screen-id="changed" data-status=`) {
		t.Error("expected the gallery to keep scenario order")
	}
	if strings.Count(markup, `data-mode="swipe"`) != 2 {
		t.Errorf("expected swipe only for the two captures with a reference, got %d", strings.Count(markup, `data-mode="swipe"`))
	}
	if strings.Contains(markup, "evidence-checkbox") {
		t.Error("expected native, persisted checkboxes instead of class toggles")
	}
	if strings.Contains(workflowReportStylesheet, "border-left: 3px") {
		t.Error("expected no coloured left-edge accents in the report stylesheet")
	}
}
