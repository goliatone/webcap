package webcap

import (
	"context"
	"encoding/json"
	"image/color"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// TestWorkflowReportReviewFlowInBrowser drives the generated report's review script in headless Chrome.
func TestWorkflowReportReviewFlowInBrowser(t *testing.T) {
	if testing.Short() {
		t.Skip("browser test")
	}
	root := t.TempDir()
	scenario := WorkflowScenario{
		ID:        "browser-review",
		Label:     "Browser review",
		SourceDir: root,
		Stories: map[string]WorkflowStory{
			"S1": {ID: "S1", Title: "Review a change", AcceptanceCriteria: []string{"Primary action is visible"}},
		},
		Environment: WorkflowEnvironment{BaseURL: "http://localhost:8383"},
		Artifacts:   WorkflowArtifactLayout{Root: root},
	}
	for _, item := range []struct {
		id               string
		reference, after color.NRGBA
		missingCurrent   bool
		stories          []string
	}{
		{id: "changed", reference: color.NRGBA{B: 10, A: 255}, after: color.NRGBA{B: 250, A: 255}, stories: []string{"S1"}},
		{id: "same", reference: color.NRGBA{R: 10, A: 255}, after: color.NRGBA{R: 10, A: 255}, stories: []string{"S1"}},
		{id: "broken", reference: color.NRGBA{G: 10, A: 255}, missingCurrent: true},
	} {
		screen := WorkflowScreen{ID: item.id, Label: item.id, Route: "/" + item.id, PrimaryStories: item.stories,
			ReferenceImage: filepath.Join(root, "refs", item.id+".png")}
		if err := writeTestPNG(screen.ReferenceImage, []color.NRGBA{item.reference}); err != nil {
			t.Fatal(err)
		}
		if !item.missingCurrent {
			if err := writeTestPNG(filepath.Join(root, "current", item.id+".png"), []color.NRGBA{item.after}); err != nil {
				t.Fatal(err)
			}
		}
		scenario.Screens = append(scenario.Screens, screen)
	}
	result, err := NewService(nil).GenerateWorkflowReport(context.Background(), WorkflowReportRequest{Scenario: scenario})
	if err != nil {
		t.Fatal(err)
	}

	// A zone other than UTC, so the page's local-time rewrite is visible.
	options := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.Env("TZ=America/Los_Angeles"))
	allocator, cancelAllocator := chromedp.NewExecAllocator(context.Background(), options...)
	defer cancelAllocator()
	browser, cancelBrowser := chromedp.NewContext(allocator)
	defer cancelBrowser()
	ctx, cancel := context.WithTimeout(browser, 45*time.Second)
	defer cancel()
	reportURL := (&url.URL{Scheme: "file", Path: result.ReportPath}).String()
	if err := chromedp.Run(ctx, chromedp.Navigate(reportURL)); err != nil {
		t.Skipf("chromium unavailable: %v", err)
	}

	// The script runs in the page's global scope, where the report's top-level functions live.
	const flow = `(() => {
	  const click = selector => document.querySelector(selector).click();
	  const key = (value, shiftKey = false) => document.dispatchEvent(new KeyboardEvent('keydown', {key: value, shiftKey, bubbles: true}));
	  const out = {};
	  out.generated = document.querySelector('time[data-local-time]').textContent;
	  click('[data-triage-screen="changed"]');
	  out.firstTriage = document.querySelector('[data-triage-screen]').dataset.triageScreen;
	  key('f');
	  out.afterFlag = reviewSummary().result;
	  click('[data-queue-screen="broken"]');
	  out.rebaselineDisabled = document.querySelector('[data-decision-bar="broken"] [data-decision="rebaseline"]').disabled;
	  setScreenDecision('broken', 'rebaseline');
	  out.brokenAfterRebaseline = screenDecision('broken');
	  key('a');
	  out.blockersWithoutNote = reviewSummary().blockers.map(blocker => blocker.kind);
	  const note = document.querySelector('[data-decision-bar="broken"] [data-decision-note]');
	  note.value = 'Audit page is retired';
	  note.dispatchEvent(new Event('input'));
	  out.blockersWithNote = reviewSummary().blockers.map(blocker => blocker.kind);
	  setScreenDecision('changed', 'approve');
	  setScreenDecision('same', 'approve');
	  const signOff = document.querySelector('[data-story-signoff="S1"] [data-story-decision="signed_off"]');
	  out.signOffDisabledBeforeCriteria = signOff.disabled;
	  click('[data-check-key="story:S1:criteria:0"]');
	  out.signOffDisabledAfterCriteria = signOff.disabled;
	  signOff.click();
	  out.result = reviewSummary().result;
	  key('1', true);
	  out.viewAfterShiftedDigit = document.querySelector('.view-content.active').id;
	  out.exported = buildReviewExport();
	  out.stored = JSON.parse(localStorage.getItem(document.getElementById('view-overview').dataset.reviewKey));
	  return JSON.stringify(out);
	})()`
	var raw string
	if err := chromedp.Run(ctx, chromedp.Evaluate(flow, &raw)); err != nil {
		t.Fatalf("run review flow: %v", err)
	}
	var got struct {
		Generated                     string   `json:"generated"`
		FirstTriage                   string   `json:"firstTriage"`
		AfterFlag                     string   `json:"afterFlag"`
		RebaselineDisabled            bool     `json:"rebaselineDisabled"`
		BrokenAfterRebaseline         string   `json:"brokenAfterRebaseline"`
		BlockersWithoutNote           []string `json:"blockersWithoutNote"`
		BlockersWithNote              []string `json:"blockersWithNote"`
		SignOffDisabledBeforeCriteria bool     `json:"signOffDisabledBeforeCriteria"`
		SignOffDisabledAfterCriteria  bool     `json:"signOffDisabledAfterCriteria"`
		Result                        string   `json:"result"`
		ViewAfterShiftedDigit         string   `json:"viewAfterShiftedDigit"`
		Exported                      struct {
			Scenario string `json:"scenario"`
			Result   string `json:"result"`
			Screens  map[string]struct {
				Decision string `json:"decision"`
				Note     string `json:"note"`
			} `json:"screens"`
			Stories map[string]struct {
				Title    string `json:"title"`
				Signoff  string `json:"signoff"`
				Criteria []bool `json:"criteria"`
			} `json:"stories"`
		} `json:"exported"`
		Stored struct {
			Screens map[string]struct {
				Decision string `json:"decision"`
			} `json:"screens"`
		} `json:"stored"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("decode review flow: %v (%s)", err, raw)
	}
	if got.Generated == "" || strings.Contains(got.Generated, "UTC") {
		t.Errorf("expected the generated time in the viewer's zone, got %q", got.Generated)
	}
	if got.FirstTriage != "broken" {
		t.Errorf("expected the Error-level capture first in triage, got %q", got.FirstTriage)
	}
	if got.AfterFlag != "blocked" {
		t.Errorf("expected a flagged capture to block sign-off, got %q", got.AfterFlag)
	}
	if !got.RebaselineDisabled || got.BrokenAfterRebaseline != "" {
		t.Errorf("expected rebaseline to be unavailable without a current image: disabled=%v decision=%q", got.RebaselineDisabled, got.BrokenAfterRebaseline)
	}
	if !contains(got.BlockersWithoutNote, "Approval needs a note") || contains(got.BlockersWithNote, "Approval needs a note") {
		t.Errorf("expected an Error-level approval to need a note: without=%v with=%v", got.BlockersWithoutNote, got.BlockersWithNote)
	}
	if !got.SignOffDisabledBeforeCriteria || got.SignOffDisabledAfterCriteria {
		t.Errorf("expected story sign-off to wait for its criteria: before=%v after=%v", got.SignOffDisabledBeforeCriteria, got.SignOffDisabledAfterCriteria)
	}
	if got.Result != "ready" || got.Exported.Result != "ready" {
		t.Errorf("expected a ready review, got %q / %q", got.Result, got.Exported.Result)
	}
	if got.ViewAfterShiftedDigit != "view-overview" {
		t.Errorf("expected a shifted digit to switch views, got %q", got.ViewAfterShiftedDigit)
	}
	if got.Exported.Scenario != "browser-review" || got.Exported.Screens["broken"].Note != "Audit page is retired" ||
		got.Exported.Screens["changed"].Decision != "approve" {
		t.Errorf("unexpected export: %+v", got.Exported)
	}
	if story := got.Exported.Stories["S1"]; story.Title != "Review a change" || story.Signoff != "signed_off" || len(story.Criteria) != 1 || !story.Criteria[0] {
		t.Errorf("unexpected story export: %+v", story)
	}
	if got.Stored.Screens["broken"].Decision != "approve" {
		t.Errorf("expected decisions to be saved in localStorage: %+v", got.Stored)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
