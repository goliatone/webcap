package webcap

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"image"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// workflowReportFuncs provides template helper functions for arithmetic operations.
var workflowReportFuncs = template.FuncMap{
	"add": func(a, b int) int { return a + b },
}

const (
	workflowStatusSuccess = "success"
	workflowStatusInfo    = "info"
	workflowStatusWarning = "warning"
	workflowStatusError   = "error"
)

const workflowReportStylesheet = `/* Webcap Review Report - Dark Developer Tool Theme */
:root {
  color-scheme: dark;
  --sidebar-width: 240px;
  --sidebar-collapsed: 64px;
  /* Core Backgrounds */
  --bg: #09090b;
  --bg-subtle: #0c0c0e;
  --bg-card: #18181b;
  --bg-elevated: #1f1f23;
  --bg-muted: #27272a;
  --bg-accent: #2d2d32;
  /* Borders */
  --border: #27272a;
  --border-muted: #1f1f23;
  --border-focus: #3f3f46;
  --border-accent: #52525b;
  /* Text */
  --text: #fafafa;
  --text-secondary: #a1a1aa;
  --text-muted: #71717a;
  --text-dim: #52525b;
  /* Accent - Violet */
  --accent: #a78bfa;
  --accent-hover: #c4b5fd;
  --accent-muted: #7c3aed;
  --accent-bg: rgba(167, 139, 250, 0.1);
  --accent-border: rgba(167, 139, 250, 0.3);
  /* Semantic */
  --success: #22c55e;
  --success-bg: rgba(34, 197, 94, 0.1);
  --success-border: rgba(34, 197, 94, 0.3);
  --warning: #f59e0b;
  --warning-bg: rgba(245, 158, 11, 0.1);
  --warning-border: rgba(245, 158, 11, 0.3);
  --error: #ef4444;
  --error-bg: rgba(239, 68, 68, 0.1);
  --error-border: rgba(239, 68, 68, 0.3);
  --info: #3b82f6;
  --info-bg: rgba(59, 130, 246, 0.1);
  --info-border: rgba(59, 130, 246, 0.3);
  /* Radius */
  --radius-sm: 4px;
  --radius: 6px;
  --radius-lg: 8px;
  /* Shadows */
  --shadow-sm: 0 1px 2px rgba(0, 0, 0, 0.4);
  --shadow: 0 2px 4px rgba(0, 0, 0, 0.3);
}
* { box-sizing: border-box; }
body {
  margin: 0;
  font-family: "Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif;
  font-size: 14px;
  line-height: 1.6;
  color: var(--text);
  background: var(--bg);
  -webkit-font-smoothing: antialiased;
}
code, pre, .mono {
  font-family: "JetBrains Mono", "Fira Code", ui-monospace, monospace;
}
a { color: var(--accent); text-decoration: none; }
a:hover { color: var(--accent-hover); }

/* Layout with Sidebar */
.app { min-height: 100vh; display: flex; }

/* Sidebar */
.sidebar {
  position: fixed; top: 0; left: 0; bottom: 0;
  width: var(--sidebar-width); background: var(--bg-card);
  border-right: 1px solid var(--border);
  display: flex; flex-direction: column;
  transition: width 0.2s ease;
  z-index: 60;
}
.sidebar.collapsed { width: var(--sidebar-collapsed); }
.sidebar-header {
  padding: 16px; border-bottom: 1px solid var(--border);
  display: flex; align-items: center; gap: 12px;
}
.sidebar-logo {
  display: flex; align-items: center; gap: 10px;
  color: var(--text); text-decoration: none;
}
.sidebar-logo-icon { width: 32px; height: 32px; color: var(--accent); flex-shrink: 0; }
.sidebar-logo-text { font-weight: 600; font-size: 15px; white-space: nowrap; overflow: hidden; }
.sidebar-logo-text span { color: var(--accent); }
.sidebar.collapsed .sidebar-logo-text { display: none; }

.sidebar-nav { flex: 1; padding: 12px 8px; display: flex; flex-direction: column; gap: 4px; }
.sidebar-nav-item {
  display: flex; align-items: center; gap: 12px;
  padding: 10px 12px; border-radius: var(--radius);
  color: var(--text-secondary); cursor: pointer;
  transition: all 0.15s; border: none; background: none;
  font-family: inherit; font-size: 13px; font-weight: 500;
  text-align: left; width: 100%;
}
.sidebar-nav-item:hover { background: var(--bg-muted); color: var(--text); }
.sidebar-nav-item.active { background: var(--accent-bg); color: var(--accent); }
.sidebar-nav-icon { width: 20px; height: 20px; flex-shrink: 0; }
.sidebar-nav-label { white-space: nowrap; overflow: hidden; }
.sidebar.collapsed .sidebar-nav-label { display: none; }
.sidebar.collapsed .sidebar-nav-item { justify-content: center; padding: 10px; }

.sidebar-footer {
  padding: 12px 8px; border-top: 1px solid var(--border);
  display: flex; flex-direction: column; gap: 4px;
}
.sidebar-toggle {
  display: flex; align-items: center; gap: 12px;
  padding: 10px 12px; border-radius: var(--radius);
  color: var(--text-muted); cursor: pointer;
  transition: all 0.15s; border: none; background: none;
  font-family: inherit; font-size: 12px; width: 100%;
}
.sidebar-toggle:hover { background: var(--bg-muted); color: var(--text); }
.sidebar-toggle-icon { width: 20px; height: 20px; flex-shrink: 0; transition: transform 0.2s; }
.sidebar.collapsed .sidebar-toggle-icon { transform: rotate(180deg); }
.sidebar-toggle-label { white-space: nowrap; }
.sidebar.collapsed .sidebar-toggle-label { display: none; }
.sidebar.collapsed .sidebar-toggle { justify-content: center; }

/* Main Content */
.main-content {
  flex: 1; margin-left: var(--sidebar-width);
  transition: margin-left 0.2s ease;
  min-height: 100vh; display: flex; flex-direction: column;
}
.sidebar.collapsed ~ .main-content { margin-left: var(--sidebar-collapsed); }
.content { flex: 1; padding: 24px; max-width: 1600px; margin: 0 auto; width: 100%; }

/* Top Bar */
.topbar {
  display: flex; align-items: center; justify-content: space-between;
  padding: 12px 24px; background: var(--bg-subtle);
  border-bottom: 1px solid var(--border);
}
.topbar-title { font-size: 14px; font-weight: 500; color: var(--text-secondary); }
.topbar-actions { display: flex; gap: 8px; }

@media (max-width: 720px) {
  .app { display: block; }
  .sidebar, .sidebar.collapsed { position: static; width: auto; border-right: none; border-bottom: 1px solid var(--border); }
  .sidebar-header, .sidebar-footer { display: none; }
  .sidebar-nav { flex-direction: row; }
  .sidebar-nav-item, .sidebar.collapsed .sidebar-nav-item { justify-content: center; padding: 10px 6px; gap: 4px; }
  .sidebar.collapsed .sidebar-nav-label { display: inline; }
  .main-content, .sidebar.collapsed ~ .main-content { margin-left: 0; }
  .content { padding: 16px; }
  .topbar { padding: 12px 16px; flex-wrap: wrap; gap: 8px; }
}

/* Buttons */
.btn {
  display: inline-flex; align-items: center; justify-content: center; gap: 6px;
  padding: 8px 16px; font-size: 13px; font-weight: 500; font-family: inherit;
  border: 1px solid transparent; border-radius: var(--radius);
  cursor: pointer; transition: all 0.15s;
}
.btn-sm { padding: 6px 12px; font-size: 12px; }
.btn-primary { background: var(--accent); color: #000; border-color: var(--accent); }
.btn-primary:hover { background: var(--accent-hover); border-color: var(--accent-hover); }
.btn-secondary { background: var(--bg-muted); color: var(--text); border-color: var(--border-focus); }
.btn-secondary:hover { background: var(--bg-accent); border-color: var(--border-accent); }
.btn-ghost { background: transparent; color: var(--text-secondary); }
.btn-ghost:hover { background: var(--bg-muted); color: var(--text); }

/* Summary Header */
.summary-header { margin-bottom: 24px; }
.summary-header h1 { font-size: 24px; font-weight: 600; margin: 0 0 4px; }
.summary-header .lede { color: var(--text-secondary); font-size: 14px; margin: 0; }
.summary-meta { display: flex; gap: 16px; margin-top: 12px; flex-wrap: wrap; }
.summary-meta-item {
  display: flex; align-items: center; gap: 6px;
  font-size: 12px; color: var(--text-muted);
}
.summary-meta-item .mono { color: var(--text-secondary); }

/* Metric Cards */
.metrics { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: 12px; margin: 20px 0; }
.metric-card {
  background: var(--bg-card); border: 1px solid var(--border);
  border-radius: var(--radius-lg); padding: 16px;
}
.metric-card:hover { border-color: var(--border-focus); }
.metric-label {
  font-size: 11px; font-weight: 600; text-transform: uppercase;
  letter-spacing: 0.05em; color: var(--text-muted); margin-bottom: 8px;
}
.metric-value { font-size: 28px; font-weight: 600; color: var(--text); }
.metric-value.success { color: var(--success); }
.metric-value.warning { color: var(--warning); }
.metric-value.error { color: var(--error); }
.metric-suffix { font-size: 14px; color: var(--text-secondary); margin-left: 4px; }

/* Filter Chips */
.filter-bar { display: flex; gap: 8px; margin-bottom: 20px; flex-wrap: wrap; align-items: center; }
.filter-chip {
  display: inline-flex; align-items: center; gap: 6px;
  padding: 6px 12px; font-size: 12px; font-weight: 500;
  background: var(--bg-card); border: 1px solid var(--border);
  border-radius: 9999px; cursor: pointer; transition: all 0.15s;
  font-family: inherit; color: var(--text-secondary);
}
.filter-chip:hover { border-color: var(--border-focus); color: var(--text); }
.filter-chip.active { background: var(--accent-bg); border-color: var(--accent-border); color: var(--accent); }
.filter-chip-count {
  font-size: 11px; padding: 1px 6px; background: var(--bg-muted);
  border-radius: 9999px; color: var(--text-muted);
}
.filter-chip.active .filter-chip-count { background: var(--accent-border); color: var(--accent); }

/* View Content */
.view-content { display: none; }
.view-content.active { display: block; }

/* Screen Grid */
.overview-layout.with-stories { display: grid; grid-template-columns: minmax(0, 1fr) minmax(240px, 380px); gap: 20px; }
@media (max-width: 1100px) { .overview-layout.with-stories { grid-template-columns: 1fr; } }
.screen-group + .screen-group { margin-top: 24px; }
.screen-group-title { margin: 0 0 10px; font-size: 16px; }
.screen-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(240px, 100%), 1fr)); gap: 16px; }
.screen-card {
  background: var(--bg-card); border: 1px solid var(--border);
  border-radius: var(--radius-lg); overflow: hidden; cursor: pointer;
  display: block; padding: 0; font: inherit; color: inherit; text-align: left;
  transition: border-color 0.15s, transform 0.15s;
}
.screen-card:hover { border-color: var(--border-focus); transform: translateY(-2px); }
.screen-card.active { border-color: var(--accent-border); box-shadow: inset 0 0 0 1px var(--accent-border); }
.screen-card[hidden] { display: none; }
.screen-card:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.screen-card-thumb {
  aspect-ratio: 16/10; background: var(--bg-subtle);
  display: flex; align-items: center; justify-content: center; overflow: hidden;
  position: relative;
}
.screen-card-thumb img { width: 100%; height: 100%; object-fit: cover; }
.screen-card-diff-indicator {
  position: absolute; top: 8px; right: 8px;
  padding: 2px 6px; font-size: 10px; font-weight: 600;
  border-radius: var(--radius-sm); font-family: "JetBrains Mono", monospace;
}
.screen-card-diff-indicator.changed { background: var(--info-bg); color: var(--info); border: 1px solid var(--info-border); }
.screen-card-diff-indicator.unchanged { background: var(--success-bg); color: var(--success); border: 1px solid var(--success-border); }
.screen-card-body { display: block; padding: 14px; }
.screen-card-title { display: block; font-size: 14px; font-weight: 600; margin: 0 0 6px; }
.screen-card-meta { display: flex; gap: 6px; flex-wrap: wrap; }

/* Pills & Badges */
.pill {
  display: inline-flex; align-items: center; gap: 4px;
  padding: 2px 8px; font-size: 11px; font-weight: 500;
  border-radius: 9999px; background: var(--bg-muted);
  color: var(--text-secondary); border: 1px solid var(--border);
  font-family: "JetBrains Mono", monospace;
  white-space: nowrap; flex-shrink: 0;
}
.pill-accent { background: var(--accent-bg); color: var(--accent); border-color: var(--accent-border); }
.pill-info { background: var(--info-bg); color: var(--info); border-color: var(--info-border); }
.pill-success { background: var(--success-bg); color: var(--success); border-color: var(--success-border); }
.pill-warning { background: var(--warning-bg); color: var(--warning); border-color: var(--warning-border); }
.pill-error { background: var(--error-bg); color: var(--error); border-color: var(--error-border); }
.badge {
  display: inline-flex; align-items: center; gap: 4px;
  padding: 4px 8px; font-size: 11px; font-weight: 600;
  text-transform: uppercase; letter-spacing: 0.03em;
  border-radius: var(--radius-sm); border: 1px solid transparent;
  white-space: nowrap; flex-shrink: 0;
}
.badge-success { background: var(--success-bg); color: var(--success); border-color: var(--success-border); }
.badge-info { background: var(--info-bg); color: var(--info); border-color: var(--info-border); }
.badge-warning { background: var(--warning-bg); color: var(--warning); border-color: var(--warning-border); }
.badge-error { background: var(--error-bg); color: var(--error); border-color: var(--error-border); }
.badge::before { content: ''; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }

/* Story Matrix */
.story-matrix { background: var(--bg-card); border: 1px solid var(--border); border-radius: var(--radius-lg); overflow: hidden; }
.story-matrix-header { padding: 14px 16px; border-bottom: 1px solid var(--border); background: var(--bg-subtle); }
.story-matrix-header h3 { font-size: 14px; font-weight: 600; margin: 0; }
.story-matrix-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.story-matrix-table th {
  text-align: left; padding: 10px 12px; font-size: 11px; font-weight: 600;
  text-transform: uppercase; letter-spacing: 0.05em;
  color: var(--text-muted); background: var(--bg-subtle); border-bottom: 1px solid var(--border);
}
.story-matrix-table td { padding: 10px 12px; border-bottom: 1px solid var(--border); }
.story-matrix-table tr:last-child td { border-bottom: none; }
.story-matrix-table tr:hover td { background: var(--bg-muted); }
.story-matrix-table tr[data-open-story] { cursor: pointer; }
.story-matrix-button {
  padding: 4px 0; border: 0; background: transparent; color: var(--accent);
  font: 12px "JetBrains Mono", monospace; text-align: left; cursor: pointer;
}

/* Screen Review Detail */
.screen-detail { display: grid; grid-template-columns: 1fr 320px; gap: 20px; }
@media (max-width: 1200px) { .screen-detail { grid-template-columns: 1fr; } }
.screen-detail-main { min-width: 0; }
.screen-detail-sidebar { display: flex; flex-direction: column; gap: 16px; }

/* Compare Area */
.compare-header {
  display: flex; justify-content: space-between; align-items: flex-start;
  margin-bottom: 16px; flex-wrap: wrap; gap: 12px;
}
.compare-title { font-size: 18px; font-weight: 600; margin: 0; }
.compare-controls { display: flex; gap: 8px; flex-wrap: wrap; }
.compare-mode-btn {
  padding: 6px 12px; font-size: 12px; font-weight: 500;
  background: var(--bg-muted); color: var(--text-secondary);
  border: 1px solid var(--border); border-radius: var(--radius);
  cursor: pointer; transition: all 0.15s; font-family: inherit;
}
.compare-mode-btn:hover { background: var(--bg-accent); color: var(--text); }
.compare-mode-btn.active { background: var(--accent-bg); color: var(--accent); border-color: var(--accent-border); }

.compare-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 200px), 1fr)); gap: 12px; }
@media (max-width: 900px) { .compare-grid { grid-template-columns: 1fr; } }
.screen-detail-view[data-compare-mode="diff-only"] .compare-grid { grid-template-columns: 1fr; }
.screen-detail-view[data-compare-mode="diff-only"] .compare-panel[data-panel-kind="current"],
.screen-detail-view[data-compare-mode="diff-only"] .compare-panel[data-panel-kind="reference"] { display: none; }
.compare-panel {
  background: var(--bg-card); border: 1px solid var(--border);
  border-radius: var(--radius-lg); overflow: hidden;
}
.compare-panel-header {
  display: flex; justify-content: space-between; align-items: center;
  padding: 10px 14px; background: var(--bg-subtle); border-bottom: 1px solid var(--border);
}
.compare-panel-title { font-size: 13px; font-weight: 600; }
.compare-panel-body { padding: 12px; background: #0a0a0a; }
.compare-panel-body img {
  display: block; width: 100%; height: auto; border-radius: var(--radius);
  cursor: zoom-in;
}
.compare-panel-body .missing {
  padding: 40px 20px; text-align: center; color: var(--text-muted);
  font-size: 13px;
}
.comparison-context {
  margin: 8px 0 0; font-size: 13px; color: var(--text-secondary); overflow-wrap: anywhere;
}
#view-overview > .comparison-context { margin: 0 0 12px; }

/* Warning Block */
.warning-block {
  background: var(--warning-bg); border: 1px solid var(--warning-border);
  border-left: 3px solid var(--warning); border-radius: var(--radius);
  padding: 12px 16px; margin: 16px 0;
}
.warning-block-title { font-size: 13px; font-weight: 600; color: var(--warning); margin: 0 0 4px; }
.warning-block-list { margin: 8px 0 0; padding-left: 20px; font-size: 13px; color: var(--warning); }
.semantic-summary { color: var(--text-secondary); font-size: 13px; margin: 8px 0 12px; }
.semantic-diff-list { display: flex; flex-direction: column; gap: 10px; }
.semantic-diff-item { border-top: 1px solid var(--border); padding-top: 10px; }
.semantic-diff-title { display: flex; justify-content: space-between; gap: 8px; font-size: 12px; font-weight: 600; color: var(--text); }
.semantic-diff-description { color: var(--text-secondary); font-size: 12px; margin-top: 4px; }
.semantic-diff-evidence { color: var(--text-muted); font-size: 12px; margin-top: 4px; }

/* Evidence Panel */
.evidence-panel {
  background: var(--bg-card); border: 1px solid var(--border);
  border-radius: var(--radius-lg); overflow: hidden;
}
.evidence-panel-header {
  display: flex; justify-content: space-between; align-items: center;
  padding: 12px 16px; background: var(--bg-subtle); border-bottom: 1px solid var(--border);
}
.evidence-panel-title { font-size: 13px; font-weight: 600; display: flex; align-items: center; gap: 8px; }
.evidence-panel-count {
  font-size: 11px; padding: 2px 6px; background: var(--bg-muted);
  border-radius: 9999px; color: var(--text-muted);
}
.evidence-panel-body { max-height: 400px; overflow-y: auto; }
.evidence-item {
  display: flex; align-items: flex-start; gap: 12px;
  padding: 12px 16px; border-bottom: 1px solid var(--border);
  transition: background 0.15s;
}
.evidence-item:hover { background: var(--bg-muted); }
.evidence-item:last-child { border-bottom: none; }
.evidence-checkbox {
  width: 18px; height: 18px; border: 1px solid var(--border-focus);
  border-radius: var(--radius-sm); background: var(--bg-subtle);
  cursor: pointer; flex-shrink: 0; margin-top: 2px;
  display: flex; align-items: center; justify-content: center;
}
.evidence-checkbox.checked { background: var(--accent); border-color: var(--accent); }
.evidence-checkbox.checked::after { content: '✓'; color: #000; font-size: 12px; font-weight: 700; }
.evidence-content { flex: 1; min-width: 0; }
.evidence-id { font-size: 12px; font-weight: 600; color: var(--accent); font-family: "JetBrains Mono", monospace; }
.evidence-text { font-size: 13px; color: var(--text-secondary); margin-top: 2px; }
.evidence-stories { display: flex; gap: 4px; margin-top: 6px; flex-wrap: wrap; }

/* Story View */
.story-layout { display: flex; gap: 20px; }
.story-list {
  display: flex; flex-direction: column; gap: 4px;
  width: 280px; flex-shrink: 0; max-height: calc(100vh - 200px); overflow-y: auto;
}
@media (max-width: 1000px) {
  .story-layout { flex-direction: column; }
  .story-list { width: 100%; max-height: none; }
}
.story-list-item {
  display: flex; align-items: center; gap: 12px; min-width: 0;
  padding: 12px 14px; background: var(--bg-card); border: 1px solid var(--border);
  border-radius: var(--radius); cursor: pointer; transition: all 0.15s;
  font: inherit; text-align: left;
}
.story-list-item:hover { background: var(--bg-muted); border-color: var(--border-focus); }
.story-list-item[aria-pressed="true"] { background: var(--accent-bg); border-color: var(--accent-border); }
.story-list-item-main { flex: 1 1 auto; min-width: 0; overflow: hidden; display: grid; }
.story-list-item-id { font-size: 12px; font-weight: 600; color: var(--accent); font-family: "JetBrains Mono", monospace; }
.story-list-item-title { font-size: 13px; color: var(--text-secondary); margin-top: 2px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.story-list-item .pill { margin-left: auto; }

.story-detail {
  flex: 1; background: var(--bg-card); border: 1px solid var(--border);
  border-radius: var(--radius-lg); padding: 20px; min-width: 0;
}
.story-detail-header { margin-bottom: 20px; }
.story-detail-id { font-size: 12px; font-weight: 600; color: var(--accent); font-family: "JetBrains Mono", monospace; }
.story-detail-title { font-size: 18px; font-weight: 600; margin: 8px 0; }
.story-detail-section { margin-top: 24px; }
.story-detail-section-title {
  font-size: 12px; font-weight: 600; text-transform: uppercase;
  letter-spacing: 0.05em; color: var(--text-muted); margin-bottom: 12px;
}
.acceptance-criteria { list-style: none; padding: 0; margin: 0; }
.acceptance-criteria li {
  display: flex; align-items: flex-start; gap: 12px;
  padding: 10px 0; border-bottom: 1px solid var(--border);
  font-size: 14px; color: var(--text-secondary);
}
.acceptance-criteria li:last-child { border-bottom: none; }

/* Story Screen Comparison Slider */
.story-screen-compare {
  background: var(--bg-subtle); border: 1px solid var(--border);
  border-radius: var(--radius-lg); overflow: hidden; margin-bottom: 16px;
}
.story-screen-compare-header {
  display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 8px;
  padding: 10px 14px; background: var(--bg-card); border-bottom: 1px solid var(--border);
}
.story-screen-compare-title { font-size: 13px; font-weight: 600; color: var(--text); }
.story-screen-compare-nav { display: flex; gap: 4px; }
.story-screen-compare-nav button {
  padding: 4px 8px; font-size: 11px; background: var(--bg-muted);
  border: 1px solid var(--border); border-radius: var(--radius-sm);
  color: var(--text-secondary); cursor: pointer; font-family: inherit;
}
.story-screen-compare-nav button:hover { background: var(--bg-accent); color: var(--text); }
.story-screen-compare-nav button:disabled { opacity: 0.5; cursor: not-allowed; }
.story-evidence { padding: 12px 14px; }
.story-evidence img { display: block; width: 100%; max-height: 520px; object-fit: contain; }
.story-evidence img[hidden] { display: none; }
.story-evidence .evidence-panel { margin-top: 8px; }

.compare-slider {
  --current-reveal: 50%;
  position: relative; aspect-ratio: 16/10; overflow: hidden;
  user-select: none;
}
.compare-slider-reference {
  position: absolute; inset: 0;
  display: flex; align-items: center; justify-content: center;
}
.compare-slider-reference img { width: 100%; height: 100%; object-fit: contain; }
.compare-slider-current {
  position: absolute; inset: 0; overflow: hidden;
  clip-path: inset(0 calc(100% - var(--current-reveal)) 0 0);
}
.compare-slider-current img { width: 100%; height: 100%; object-fit: contain; }
.compare-slider-handle {
  position: absolute; top: 0; bottom: 0;
  left: clamp(2px, var(--current-reveal), calc(100% - 2px));
  width: 4px; background: var(--accent);
  cursor: ew-resize; transform: translateX(-50%);
}
.compare-slider-handle::before {
  content: ''; position: absolute; top: 50%; left: 50%;
  transform: translate(-50%, -50%);
  width: 32px; height: 32px; background: var(--accent);
  border-radius: 50%; border: 3px solid var(--bg);
}
.compare-slider-handle::after {
  content: '◀▶'; position: absolute; top: 50%; left: 50%;
  transform: translate(-50%, -50%);
  font-size: 10px; color: var(--bg); font-weight: bold;
}
.compare-slider-labels {
  position: absolute; bottom: 8px; left: 8px; right: 8px;
  display: flex; justify-content: space-between; pointer-events: none;
}
.compare-slider-label {
  padding: 4px 8px; font-size: 11px; font-weight: 600;
  background: rgba(0,0,0,0.7); border-radius: var(--radius-sm);
  color: var(--text);
}
.compare-slider-input {
  position: absolute; inset: 0; width: 100%; height: 100%; margin: 0;
  appearance: none; opacity: 0; touch-action: none; cursor: ew-resize;
}
.compare-slider-input::-webkit-slider-runnable-track { height: 100%; }
.compare-slider-input::-webkit-slider-thumb { appearance: none; width: 1px; height: 100%; }
.compare-slider-input::-moz-range-track { height: 100%; }
.compare-slider-input::-moz-range-thumb { width: 1px; height: 100%; }
.compare-slider:focus-within { outline: 2px solid var(--accent); outline-offset: -2px; }
.story-list-item:focus-visible, .story-matrix-button:focus-visible, .linked-screen-thumb:focus-visible {
  outline: 2px solid var(--accent); outline-offset: -2px;
}

/* Linked Screens */
.linked-screens { display: flex; gap: 12px; flex-wrap: wrap; }
.linked-screen-thumb {
  width: 140px; background: var(--bg-subtle); border: 1px solid var(--border);
  border-radius: var(--radius); overflow: hidden; cursor: pointer; padding: 0; font: inherit;
  transition: border-color 0.15s;
}
.linked-screen-thumb:hover { border-color: var(--accent-border); }
.linked-screen-thumb[aria-pressed="true"] { border-color: var(--accent); box-shadow: 0 0 0 2px var(--accent-border); }
.linked-screen-thumb img { width: 100%; aspect-ratio: 16/10; object-fit: cover; display: block; }
.linked-screen-thumb img[hidden] { display: none; }
.linked-screen-thumb-label {
  display: block; padding: 6px 8px; font-size: 11px; color: var(--text-muted);
  text-align: center; background: var(--bg-card);
}

/* Capture navigation */
.screen-nav {
  display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between;
  gap: 8px; margin-bottom: 16px;
}
.screen-nav-info { font-size: 13px; color: var(--text-muted); }
.compare-image {
  display: block; width: 100%; padding: 0; border: 0; background: transparent; cursor: zoom-in;
}
.compare-image:focus-visible, .lightbox button:focus-visible,
.lightbox-image-region:focus-visible, .lightbox-disclosure:focus-visible {
  outline: 2px solid var(--accent); outline-offset: 2px;
}

/* Expanded comparison */
.lightbox {
  position: fixed; inset: 0; margin: 0;
  width: 100%; max-width: none; height: 100%; max-height: none;
  padding: 0; border: none; color: var(--text); background: var(--bg);
  overflow: hidden;
}
.lightbox[open] { display: flex; flex-direction: column; }
.lightbox::backdrop { background: var(--bg); }
.lightbox-heading {
  display: grid; flex: none; grid-template-columns: minmax(0, 1fr) auto; align-items: start;
  gap: 8px; padding: 10px 20px 0; background: var(--bg-card);
}
.lightbox-toolbar {
  display: flex; flex: 0 1 auto; flex-direction: column; gap: 8px; min-height: 0; overflow: auto;
  padding: 12px 20px; background: var(--bg-card); border-bottom: 1px solid var(--border);
}
.lightbox-actions, .lightbox-disclosure-actions {
  display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px;
}
.lightbox-disclosure-actions { justify-content: flex-start; }
.lightbox-context { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 12px; }
.lightbox-title {
  font-size: 16px; font-weight: 600; margin: 0; overflow: hidden;
  white-space: nowrap; text-overflow: ellipsis;
}
.lightbox-viewport { color: var(--text-secondary); font-size: 13px; }
.lightbox-controls { display: flex; flex-wrap: wrap; gap: 4px; }
.lightbox-mode-btn {
  padding: 6px 12px; font-size: 12px; font-weight: 500;
  background: var(--bg-muted); color: var(--text-secondary);
  border: 1px solid var(--border); border-radius: var(--radius);
  cursor: pointer; font-family: inherit;
}
.lightbox-mode-btn:hover:not(:disabled) { background: var(--bg-accent); color: var(--text); }
.lightbox-mode-btn.active { background: var(--accent-bg); color: var(--accent); border-color: var(--accent-border); }
.lightbox button:disabled, .screen-nav button:disabled, .compare-controls button:disabled {
  opacity: 0.5; cursor: default;
}
.lightbox-message { margin: 0; color: var(--text-secondary); font-size: 13px; overflow-wrap: anywhere; }
.lightbox-guidance-body {
  display: flex; flex-direction: column; gap: 8px;
}
.lightbox-content {
  display: flex; flex: 1 0 min(28dvh, 145px); min-height: 0; align-items: center; justify-content: center;
  padding: 20px; gap: 20px; overflow: auto;
}
.lightbox-panel {
  min-width: 0; min-height: 0; flex: 1 1 0; height: 100%;
  display: flex; flex-direction: column; gap: 12px;
}
.lightbox-panel[hidden], .lightbox button[hidden] { display: none; }
.lightbox-panel-label { font-size: 13px; font-weight: 600; text-align: center; }
.lightbox-image-region {
  display: flex; flex: 1; min-width: 0; min-height: 0; overflow: hidden;
}
.lightbox[data-scale="actual"] .lightbox-image-region { overflow: auto; }
.lightbox-image-region img { display: block; flex: none; margin: auto; }
.lightbox-disclosure {
  flex: 0 1 auto; min-height: 0; max-height: min(38dvh, 360px); overflow: auto; padding: 12px 20px;
  border-bottom: 1px solid var(--border); background: var(--bg-subtle);
}
.lightbox-jump-list {
  display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 145px), 1fr)); gap: 10px;
  list-style: none; padding: 0; margin: 0;
}
.lightbox-jump-item {
  display: flex; flex-direction: column; align-items: stretch; gap: 5px; width: 100%; height: 100%;
  padding: 8px; border: 1px solid var(--border); border-radius: var(--radius);
  background: var(--bg-card); color: var(--text); font: inherit; text-align: left; cursor: pointer;
}
.lightbox-jump-item:hover { background: var(--bg-accent); color: var(--text); }
.lightbox-jump-item[aria-current="true"] { border-color: var(--accent); background: var(--accent-bg); }
.lightbox-jump-preview {
  display: grid; place-items: center; aspect-ratio: 16 / 9; overflow: hidden;
  border-radius: var(--radius); background: var(--bg); color: var(--text-secondary); font-size: 12px;
}
.lightbox-jump-preview img { display: block; width: 100%; height: 100%; object-fit: contain; }
.lightbox-jump-title { font-size: 13px; font-weight: 600; overflow-wrap: anywhere; }
.lightbox-jump-meta { color: var(--text-secondary); font-size: 12px; }
.lightbox-jump-current { display: none; color: var(--accent); font-size: 12px; font-weight: 600; }
.lightbox-jump-item[aria-current="true"] .lightbox-jump-current { display: block; }
@media (max-width: 720px) {
  .lightbox-heading { padding: 8px 12px 0; }
  .lightbox-toolbar { padding: 10px 12px; }
  .lightbox-disclosure { padding: 10px 12px; }
}
@media (max-height: 480px) {
  .lightbox-toolbar { gap: 5px; padding-block: 5px; }
  .lightbox-actions, .lightbox-disclosure-actions { gap: 5px; }
  .lightbox-disclosure { max-height: 30dvh; }
  .lightbox-content { padding: 8px 12px; }
  .lightbox-panel { gap: 4px; }
}
@media (max-width: 720px) and (orientation: portrait) {
  .lightbox-content { flex-direction: column; align-items: stretch; justify-content: flex-start; padding: 12px; }
  .lightbox-panel { flex: 0 0 auto; height: auto; }
  .lightbox-image-region { flex: none; height: min(45dvh, 360px); }
}

/* Keyboard Hints Panel */
.kbd-hints {
  position: fixed; bottom: 20px; right: 20px; z-index: 50;
  background: var(--bg-card); border: 1px solid var(--border);
  border-radius: var(--radius-lg); padding: 12px 16px;
  font-size: 12px; box-shadow: var(--shadow);
  max-width: 280px;
}
.kbd-hints-toggle {
  position: absolute; top: -10px; right: -10px;
  width: 24px; height: 24px; border-radius: 50%;
  background: var(--bg-muted); border: 1px solid var(--border);
  color: var(--text-muted); cursor: pointer;
  display: flex; align-items: center; justify-content: center;
  font-size: 14px;
}
.kbd-hints-toggle:hover { background: var(--bg-accent); color: var(--text); }
.kbd-hints.collapsed { padding: 8px; }
.kbd-hints.collapsed .kbd-hints-content { display: none; }
.kbd-hints.collapsed .kbd-hints-toggle { position: static; width: auto; height: auto; border-radius: var(--radius); padding: 4px 8px; }
.kbd-hints-title { font-weight: 600; color: var(--text); margin-bottom: 8px; }
.kbd-hints-list { display: flex; flex-direction: column; gap: 6px; }
.kbd-hint { display: flex; align-items: center; gap: 8px; color: var(--text-secondary); }
.kbd {
  display: inline-flex; align-items: center; justify-content: center;
  min-width: 22px; padding: 2px 6px; font-size: 11px; font-weight: 500;
  font-family: "JetBrains Mono", monospace;
  background: var(--bg-muted); border: 1px solid var(--border);
  border-bottom-width: 2px; border-radius: var(--radius-sm); color: var(--text-secondary);
}

/* Empty State */
.empty-state {
  display: flex; flex-direction: column; align-items: center;
  justify-content: center; padding: 60px 20px; text-align: center;
}
.empty-state-icon { width: 64px; height: 64px; color: var(--text-dim); margin-bottom: 16px; }
.empty-state-title { font-size: 16px; font-weight: 600; color: var(--text); margin-bottom: 8px; }
.empty-state-description { font-size: 14px; color: var(--text-muted); max-width: 400px; }

/* Scrollbar */
::-webkit-scrollbar { width: 8px; height: 8px; }
::-webkit-scrollbar-track { background: var(--bg-subtle); }
::-webkit-scrollbar-thumb { background: var(--bg-accent); border-radius: 4px; }
::-webkit-scrollbar-thumb:hover { background: var(--border-accent); }

/* Utility */
.hidden { display: none !important; }
.flex { display: flex; }
.gap-2 { gap: 8px; }
.gap-4 { gap: 16px; }
.items-center { align-items: center; }
.justify-between { justify-content: space-between; }
.mt-4 { margin-top: 16px; }
.mb-4 { margin-bottom: 16px; }

/* Print Styles */
@media print {
  .sidebar, .kbd-hints, .lightbox, .topbar-actions, .filter-bar { display: none !important; }
  .main-content { margin-left: 0 !important; }
  .app { display: block; }
  .view-content { display: block !important; page-break-inside: avoid; margin-bottom: 40px; }
  .screen-card, .story-list-item, .metric-card { break-inside: avoid; }
  body { background: #fff; color: #000; }
  .summary-header h1, .compare-title, .story-detail-title { color: #000; }
  .pill, .badge { border-color: #ccc; }
}
`

var workflowReportTemplate = template.Must(template.New("workflow-report").Funcs(workflowReportFuncs).Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>{{ .ScenarioLabel }} Review Report</title>
  <link rel="stylesheet" href="styles.css">
</head>
<body>
  <div class="app">
    <!-- Sidebar -->
    <aside class="sidebar" id="sidebar">
      <div class="sidebar-header">
        <a href="#" class="sidebar-logo">
          <svg class="sidebar-logo-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <rect x="3" y="3" width="18" height="18" rx="2"/><path d="M9 9h6v6H9z"/>
          </svg>
          <span class="sidebar-logo-text">QA <span>Review</span></span>
        </a>
      </div>
      <nav class="sidebar-nav">
        <button type="button" class="sidebar-nav-item active" data-nav="overview" aria-label="Overview">
          <svg class="sidebar-nav-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <rect x="3" y="3" width="7" height="7"/><rect x="14" y="3" width="7" height="7"/>
            <rect x="3" y="14" width="7" height="7"/><rect x="14" y="14" width="7" height="7"/>
          </svg>
          <span class="sidebar-nav-label">Overview</span>
        </button>
        <button type="button" class="sidebar-nav-item" data-nav="screens" aria-label="Screens">
          <svg class="sidebar-nav-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <rect x="3" y="3" width="18" height="18" rx="2"/>
            <circle cx="8.5" cy="8.5" r="1.5"/><path d="M21 15l-5-5L5 21"/>
          </svg>
          <span class="sidebar-nav-label">Screens</span>
        </button>
        <button type="button" class="sidebar-nav-item" data-nav="stories" aria-label="Stories">
          <svg class="sidebar-nav-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20"/>
            <path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z"/>
          </svg>
          <span class="sidebar-nav-label">Stories</span>
        </button>
      </nav>
      <div class="sidebar-footer">
        <button type="button" class="sidebar-toggle" id="sidebar-toggle">
          <svg class="sidebar-toggle-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <polyline points="11 17 6 12 11 7"/><polyline points="18 17 13 12 18 7"/>
          </svg>
          <span class="sidebar-toggle-label">Collapse</span>
        </button>
      </div>
    </aside>

    <!-- Main Content -->
    <div class="main-content">
      <div class="topbar">
        <div class="topbar-title">{{ .ScenarioLabel }}</div>
        <div class="topbar-actions">
          <button type="button" class="btn btn-sm btn-secondary" onclick="window.print()">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <polyline points="6 9 6 2 18 2 18 9"/><path d="M6 18H4a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-2"/>
              <rect x="6" y="14" width="12" height="8"/>
            </svg>
            Print / Save PDF
          </button>
        </div>
      </div>

      <main class="content">
        <!-- Summary Header -->
        <div class="summary-header">
          <h1>{{ .ScenarioLabel }}</h1>
          <p class="lede">{{ .ScenarioDescription }}</p>
          <div class="summary-meta">
            <span class="summary-meta-item">
              <span class="badge badge-{{ .ReportStatus.Level }}">{{ .ReportStatus.Label }}</span>
            </span>
            <span class="summary-meta-item">
              <span class="mono">Generated {{ .GeneratedAt }}</span>
            </span>
            <span class="summary-meta-item">
              <span class="mono">{{ .BaseURL }}</span>
            </span>
            {{ if .ReportStatus.Summary }}
            <span class="summary-meta-item">{{ .ReportStatus.Summary }}</span>
            {{ end }}
          </div>
        </div>

        <!-- Metrics -->
        <div class="metrics">
          <div class="metric-card">
            <div class="metric-label">Screens</div>
            <div class="metric-value">{{ .ScreenCount }}</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">Stories</div>
            <div class="metric-value">{{ .StoryCount }}</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">Review</div>
            <div class="metric-value{{ if gt .ReviewCount 0 }} success{{ end }}">{{ .ReviewCount }}</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">Attention</div>
            <div class="metric-value{{ if gt .AttentionCount 0 }} warning{{ end }}">{{ .AttentionCount }}</div>
          </div>
          <div class="metric-card">
            <div class="metric-label">Missing</div>
            <div class="metric-value{{ if gt (add .MissingCurrent .MissingReference) 0 }} error{{ end }}">{{ add .MissingCurrent .MissingReference }}</div>
          </div>
        </div>

        <!-- Overview View -->
        <div id="view-overview" class="view-content active">
          <p class="comparison-context" data-comparison-coverage>{{ .Coverage }}</p>
          <!-- Filter Chips -->
          <div class="filter-bar">
            <button type="button" class="filter-chip active" data-filter="all" aria-pressed="true">
              All <span class="filter-chip-count">{{ .ScreenCount }}</span>
            </button>
            <button type="button" class="filter-chip" data-filter="success" aria-pressed="false">
              Ready <span class="filter-chip-count" data-count-success>0</span>
            </button>
            <button type="button" class="filter-chip" data-filter="info" aria-pressed="false">
              Review <span class="filter-chip-count" data-count-info>0</span>
            </button>
            <button type="button" class="filter-chip" data-filter="warning" aria-pressed="false">
              Warning <span class="filter-chip-count" data-count-warning>0</span>
            </button>
            <button type="button" class="filter-chip" data-filter="error" aria-pressed="false">
              Error <span class="filter-chip-count" data-count-error>0</span>
            </button>
          </div>

          <div class="overview-layout{{ if gt .StoryCount 0 }} with-stories{{ end }}">
            <div>
              {{ if eq .ScreenCount 0 }}
              <div class="empty-state">
                <svg class="empty-state-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
                  <rect x="3" y="3" width="18" height="18" rx="2"/><path d="M9 9h6v6H9z"/>
                </svg>
                <div class="empty-state-title">No Screens Captured</div>
                <div class="empty-state-description">Run the capture workflow to generate screen comparisons.</div>
              </div>
              {{ else }}
              {{ range .ScreenGroups }}
              <section class="screen-group">
                {{ if .Label }}<h2 class="screen-group-title">{{ .Label }}</h2>{{ end }}
                <div class="screen-grid">
                  {{ range .Entries }}
                  {{ $outcome := .ComparisonOutcome }}
                  <button type="button" class="screen-card" data-screen-id="{{ .ScreenID }}" data-status="{{ .Status.Level }}">
                    <span class="screen-card-thumb">
                      {{ if .CurrentImageRelative }}<img src="{{ .CurrentImageRelative }}" alt="" loading="lazy">{{ end }}
                      {{ if eq $outcome "Changed" }}
                      <span class="screen-card-diff-indicator changed">{{ printf "%.1f%%" .DiffEntry.ChangedPercent }} changed</span>
                      {{ else if eq $outcome "Unchanged" }}
                      <span class="screen-card-diff-indicator unchanged" aria-label="Unchanged">✓</span>
                      {{ end }}
                    </span>
                    <span class="screen-card-body">
                      <span class="screen-card-title">{{ .Label }}</span>
                      <span class="screen-card-meta">
                        {{ if .ViewportLabel }}<span class="pill">{{ .ViewportLabel }}</span>{{ end }}
                        <span class="pill pill-{{ .Status.Level }}">{{ .Status.Label }}</span>
                        {{ if ne $outcome .Status.Label }}<span class="pill">{{ $outcome }}</span>{{ end }}
                      </span>
                    </span>
                  </button>
                  {{ end }}
                </div>
              </section>
              {{ end }}
              <div class="empty-state" id="filter-empty" hidden>
                <p role="status">No captures match this filter.</p>
                <button type="button" class="btn btn-secondary" id="clear-filter">Clear filter</button>
              </div>
              {{ end }}
            </div>
            {{ if gt .StoryCount 0 }}
              <div class="story-matrix">
                <div class="story-matrix-header">
                  <h3>Story Matrix</h3>
                </div>
                <table class="story-matrix-table">
                  <thead>
                    <tr><th>Story</th><th>Screens</th><th>Status</th></tr>
                  </thead>
                  <tbody>
                    {{ range .Stories }}
                    <tr data-open-story="{{ .StoryID }}">
                      <td><button type="button" class="story-matrix-button" aria-label="Review story {{ .StoryID }} · {{ .Story.Title }}">{{ .StoryID }}</button></td>
                      <td>{{ len .ScreenIDs }}</td>
                      <td><span class="badge badge-{{ .Status.Level }}">{{ .Status.Label }}</span></td>
                    </tr>
                    {{ end }}
                  </tbody>
                </table>
              </div>
            {{ end }}
          </div>
        </div>

        <!-- Screens View -->
        <div id="view-screens" class="view-content">
          {{ if eq .ScreenCount 0 }}
          <div class="empty-state">
            <svg class="empty-state-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
              <rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="M21 15l-5-5L5 21"/>
            </svg>
            <div class="empty-state-title">No Screens to Review</div>
            <div class="empty-state-description">Screens will appear here after capture.</div>
          </div>
          {{ else }}
          {{ range $index, $entry := .Entries }}
          {{ $outcome := $entry.ComparisonOutcome }}
          <div class="screen-detail-view" data-screen-index="{{ $index }}" data-screen-id="{{ $entry.ScreenID }}"
               data-current="{{ $entry.CurrentImageRelative }}" data-reference="{{ $entry.ReferenceImageRelative }}" data-diff="{{ $entry.DiffImageRelative }}"
               data-coverage="{{ $outcome }}" data-reference-source="{{ $entry.ReferenceLabel }}"
               data-compare-mode="side-by-side" data-viewport="{{ $entry.ViewportLabel }}"{{ if ne $index 0 }} hidden{{ end }}>
            <div class="screen-detail">
              <div class="screen-detail-main">
                <div class="compare-header">
                  <div>
                    <h2 class="compare-title" tabindex="-1">{{ $entry.Label }}</h2>
                    <div class="screen-card-meta" style="margin-top: 8px;">
                      <span class="pill">{{ $entry.ScreenID }}</span>
                      {{ if $entry.ViewportLabel }}<span class="pill">{{ $entry.ViewportLabel }}</span>{{ end }}
                      <span class="pill pill-{{ $entry.Status.Level }}">{{ $entry.Status.Label }}</span>
                      {{ if ne $outcome $entry.Status.Label }}<span class="pill">{{ $outcome }}</span>{{ end }}
                      {{ if eq $outcome "Changed" }}<span class="pill pill-info">{{ printf "%.2f%%" $entry.DiffEntry.ChangedPercent }} changed</span>{{ end }}
                      {{ range $entry.PrimaryStories }}<span class="pill pill-accent">{{ .ID }}</span>{{ end }}
                    </div>
                    {{ if $entry.ReferenceLabel }}<p class="comparison-context">Reference source · {{ $entry.ReferenceLabel }}</p>{{ end }}
                  </div>
                  <div class="compare-controls">
                    {{ if and $entry.CurrentImageRelative $entry.ReferenceImageRelative }}
                    <button type="button" class="compare-mode-btn active" data-screen-index="{{ $index }}" data-mode="side-by-side" aria-pressed="true">Side by Side</button>
                    <button type="button" class="compare-mode-btn" data-screen-index="{{ $index }}" data-mode="diff-only" aria-pressed="false"{{ if not $entry.DiffImageRelative }} disabled{{ end }}>Diff Only</button>
                    {{ end }}
                    <button type="button" class="btn btn-sm btn-secondary" data-expand onclick="openLightbox()">
                      <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                        <polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/>
                        <line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/>
                      </svg>
                      Expand
                    </button>
                  </div>
                </div>

                <div class="screen-nav">
                  <span class="screen-nav-info" data-review-position aria-live="polite">Screen {{ add $index 1 }} of {{ $.ScreenCount }}</span>
                  <div class="flex gap-2">
                    <button type="button" class="btn btn-secondary btn-sm" data-review-step="-1">← Previous</button>
                    <button type="button" class="btn btn-secondary btn-sm" data-review-step="1">Next →</button>
                  </div>
                </div>

                {{ if $entry.Warnings }}
                <div class="warning-block">
                  <div class="warning-block-title">{{ len $entry.Warnings }} Warning(s)</div>
                  <ul class="warning-block-list">
                    {{ range $entry.Warnings }}<li><strong>{{ .Code }}</strong>: {{ .Message }}</li>{{ end }}
                  </ul>
                </div>
                {{ end }}

                <div class="compare-grid">
                  <div class="compare-panel" data-panel-kind="current">
                    <div class="compare-panel-header"><span class="compare-panel-title">Current</span></div>
                    <div class="compare-panel-body">
                      {{ if $entry.CurrentImageRelative }}<button type="button" class="compare-image" aria-label="Expand current image" onclick="openLightbox('current')"><img src="{{ $entry.CurrentImageRelative }}" alt="Current"></button>
                      {{ else if $entry.TileArtifactLinks }}<div class="missing">Current capture is available as tiles.</div>
                      {{ else }}<div class="missing">Current capture unavailable</div>{{ end }}
                    </div>
                  </div>
                  {{ if $entry.ReferenceImageRelative }}
                  <div class="compare-panel" data-panel-kind="reference">
                    <div class="compare-panel-header"><span class="compare-panel-title">Reference</span></div>
                    <div class="compare-panel-body">
                      <button type="button" class="compare-image" aria-label="Expand reference image" onclick="openLightbox('reference')"><img src="{{ $entry.ReferenceImageRelative }}" alt="Reference"></button>
                    </div>
                  </div>
                  {{ end }}
                  {{ if $entry.DiffImageRelative }}
                  <div class="compare-panel" data-panel-kind="diff">
                    <div class="compare-panel-header"><span class="compare-panel-title">Diff</span></div>
                    <div class="compare-panel-body">
                      <button type="button" class="compare-image" aria-label="Expand diff image" onclick="openLightbox('diff')"><img src="{{ $entry.DiffImageRelative }}" alt="Diff"></button>
                    </div>
                  </div>
                  {{ end }}
                </div>

              </div>

	              <div class="screen-detail-sidebar">
	                {{ if or $entry.TileMetadataRelative $entry.TileArtifactLinks }}
	                <div class="evidence-panel" data-capture-tiles>
	                  <div class="evidence-panel-header">
	                    <span class="evidence-panel-title">Tiled Capture</span>
	                  </div>
	                  <div class="evidence-panel-body">
	                    {{ if $entry.TileMetadataRelative }}
	                    <div class="evidence-item">
	                      <div class="evidence-content"><a href="{{ $entry.TileMetadataRelative }}">Tile metadata</a></div>
	                    </div>
	                    {{ end }}
	                    {{ range $entry.TileArtifactLinks }}
	                    <div class="evidence-item">
	                      <div class="evidence-content"><a href="{{ .RelativePath }}">{{ .Label }}</a></div>
	                    </div>
	                    {{ end }}
	                  </div>
	                </div>
	                {{ end }}

	                {{ if $entry.SemanticDiff }}
	                <div class="evidence-panel">
                  <div class="evidence-panel-header">
                    <span class="evidence-panel-title">Semantic Diff</span>
                  </div>
                  <div class="evidence-panel-body">
                    <div class="screen-card-meta">
                      <span class="pill pill-info">{{ $entry.SemanticDiff.Verdict }}</span>
                      <span class="pill pill-{{ if or (eq $entry.SemanticDiff.Severity "major") (eq $entry.SemanticDiff.Severity "blocking") }}warning{{ else }}info{{ end }}">{{ $entry.SemanticDiff.Severity }}</span>
                    </div>
                    <div class="semantic-summary">{{ $entry.SemanticDiff.Summary }}</div>
                    {{ if $entry.SemanticDiff.Differences }}
                    <div class="semantic-diff-list">
                      {{ range $entry.SemanticDiff.Differences }}
                      <div class="semantic-diff-item">
                        <div class="semantic-diff-title">
                          <span>{{ if .Area }}{{ .Area }}{{ else }}Difference{{ end }}</span>
                          <span class="pill">{{ .Severity }}</span>
                        </div>
                        <div class="semantic-diff-description">{{ .Description }}</div>
                        {{ if .Evidence }}<div class="semantic-diff-evidence">{{ .Evidence }}</div>{{ end }}
                        {{ if .Recommendation }}<div class="semantic-diff-evidence">{{ .Recommendation }}</div>{{ end }}
                      </div>
                      {{ end }}
                    </div>
                    {{ end }}
                  </div>
                </div>
                {{ end }}

                {{ if $entry.ExpectedElements }}
                <div class="evidence-panel" data-inspection-guidance>
                  <div class="evidence-panel-header">
                    <span class="evidence-panel-title">Expected <span class="evidence-panel-count">{{ len $entry.ExpectedElements }}</span></span>
                  </div>
                  <div class="evidence-panel-body">
                    {{ range $entry.ExpectedElements }}
                    <div class="evidence-item">
                      <div class="evidence-checkbox" onclick="this.classList.toggle('checked')"></div>
                      <div class="evidence-content"><div class="evidence-text">{{ . }}</div></div>
                    </div>
                    {{ end }}
                  </div>
                </div>
                {{ end }}

                {{ if $entry.Evidence }}
                <div class="evidence-panel" data-inspection-guidance>
                  <div class="evidence-panel-header">
                    <span class="evidence-panel-title">Evidence <span class="evidence-panel-count">{{ len $entry.Evidence }}</span></span>
                  </div>
                  <div class="evidence-panel-body">
                    {{ range $entry.Evidence }}
                    <div class="evidence-item">
                      <div class="evidence-checkbox" onclick="this.classList.toggle('checked')"></div>
                      <div class="evidence-content">
                        <div class="evidence-id">{{ .ID }}</div>
                        <div class="evidence-text">{{ .Text }}</div>
                        {{ range .Notes }}<div class="evidence-text">{{ . }}</div>{{ end }}
                        {{ range .ExpectedSelectors }}<div class="evidence-text"><code>{{ . }}</code></div>{{ end }}
                      </div>
                    </div>
                    {{ end }}
                  </div>
                </div>
                {{ end }}

                {{ if $entry.Notes }}
                <div class="evidence-panel" data-inspection-guidance>
                  <div class="evidence-panel-header">
                    <span class="evidence-panel-title">Notes</span>
                  </div>
                  <div class="evidence-panel-body">
                    {{ range $entry.Notes }}
                    <div class="evidence-item">
                      <div class="evidence-content"><div class="evidence-text">{{ . }}</div></div>
                    </div>
                    {{ end }}
                  </div>
                </div>
                {{ end }}

                {{ if $entry.Annotations }}
                <div class="evidence-panel">
                  <div class="evidence-panel-header">
                    <span class="evidence-panel-title">Annotations</span>
                  </div>
                  <div class="evidence-panel-body">
                    {{ range $entry.Annotations }}
                    <div class="evidence-item">
                      <div class="evidence-content"><div class="evidence-text">{{ . }}</div></div>
                    </div>
                    {{ end }}
                  </div>
                </div>
                {{ end }}
              </div>
            </div>
          </div>
          {{ end }}
          {{ end }}
        </div>

        <!-- Stories View -->
        <div id="view-stories" class="view-content">
          {{ if eq .StoryCount 0 }}
          <div class="empty-state">
            <svg class="empty-state-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
              <path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20"/><path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z"/>
            </svg>
            <div class="empty-state-title">No Stories Defined</div>
            <div class="empty-state-description">Add stories to your scenario to track acceptance criteria.</div>
          </div>
          {{ else }}
          <div class="story-layout">
            <div class="story-list">
              {{ range $index, $story := .Stories }}
              <button type="button" class="story-list-item" data-story="{{ $story.StoryID }}"
                      aria-pressed="{{ eq $index 0 }}" aria-controls="story-detail-{{ $index }}">
                <span class="story-list-item-main">
                  <span class="story-list-item-id">{{ $story.StoryID }}</span>
                  <span class="story-list-item-title">{{ $story.Story.Title }}</span>
                </span>
                <span class="pill pill-{{ $story.Status.Level }}">{{ $story.Status.Label }}</span>
              </button>
              {{ end }}
            </div>
            <div style="flex: 1; min-width: 0;">
              {{ range $storyIndex, $story := .Stories }}
              <div class="story-detail" id="story-detail-{{ $storyIndex }}" data-story-detail="{{ $story.StoryID }}" data-story-index="{{ $storyIndex }}"{{ if ne $storyIndex 0 }} hidden{{ end }}>
                <div class="story-detail-header">
                  <div class="story-detail-id">{{ $story.StoryID }}</div>
                  <h2 class="story-detail-title" tabindex="-1">{{ $story.Story.Title }}</h2>
                  <div class="screen-card-meta">
                    <span class="badge badge-{{ $story.Status.Level }}">{{ $story.Status.Label }}</span>
                  </div>
                  <p class="comparison-context" data-comparison-coverage>{{ $story.Coverage }}</p>
                </div>

                {{ if $story.ScreenIDs }}
                <div class="story-detail-section" data-story-compare-section>
                  <div class="story-detail-section-title">Screen evidence</div>
                  <div class="story-screen-compare" data-story="{{ $story.StoryID }}">
                    <div class="story-screen-compare-header">
                      <div aria-live="polite">
                        <span class="story-screen-compare-title" data-screen-label>Select a screen</span>
                        <div class="comparison-context" data-story-coverage></div>
                        <div class="comparison-context" data-story-reference hidden></div>
                      </div>
                      <button type="button" class="btn btn-secondary btn-sm" data-open-story-screen disabled>Open screen</button>
                      <div class="story-screen-compare-nav">
                        <button type="button" data-action="prev-screen" aria-label="Previous story capture" disabled>←</button>
                        <span data-screen-counter>0/0</span>
                        <button type="button" data-action="next-screen" aria-label="Next story capture" disabled>→</button>
                      </div>
                    </div>
                    <div class="compare-slider" data-slider hidden>
                      <div class="compare-slider-reference"><img alt="Reference" data-img-reference></div>
                      <div class="compare-slider-current"><img alt="Current" data-img-current></div>
                      <div class="compare-slider-handle" aria-hidden="true"></div>
                      <div class="compare-slider-labels">
                        <span class="compare-slider-label">Current</span>
                        <span class="compare-slider-label">Reference</span>
                      </div>
                      <input class="compare-slider-input" type="range" min="0" max="100" value="50"
                             aria-label="Current image reveal" disabled>
                    </div>
                    <div class="story-evidence" data-story-evidence hidden>
                      <img alt="" data-story-single-image hidden>
                      <div data-story-tiles></div>
                      <p class="comparison-context" data-story-no-image hidden>No capture images are available.</p>
                    </div>
                  </div>
                  <div class="linked-screens" style="margin-top: 12px;">
                    {{ range $screenIdx, $screenID := $story.ScreenIDs }}
                    <button type="button" class="linked-screen-thumb" data-screen-id="{{ $screenID }}" data-thumb-index="{{ $screenIdx }}" aria-pressed="false">
                      <img alt="" data-thumb-img hidden>
                      <span class="linked-screen-thumb-label" data-thumb-label>{{ $screenID }}</span>
                    </button>
                    {{ end }}
                  </div>
                </div>
                {{ end }}

                {{ if $story.Story.AcceptanceCriteria }}
                <div class="story-detail-section">
                  <div class="story-detail-section-title">Acceptance Criteria</div>
                  <ul class="acceptance-criteria">
                    {{ range $story.Story.AcceptanceCriteria }}
                    <li>
                      <div class="evidence-checkbox" onclick="this.classList.toggle('checked')"></div>
                      <span>{{ . }}</span>
                    </li>
                    {{ end }}
                  </ul>
                </div>
                {{ end }}

                {{ if $story.MissingPaths }}
                <div class="warning-block">
                  <div class="warning-block-title">Missing Assets</div>
                  <ul class="warning-block-list">
                    {{ range $story.MissingPaths }}<li>{{ . }}</li>{{ end }}
                  </ul>
                </div>
                {{ end }}
              </div>
              {{ end }}
            </div>
          </div>
          {{ end }}
        </div>
      </main>
    </div>
  </div>

  <dialog class="lightbox" id="lightbox" aria-labelledby="lightbox-title" data-scale="fit">
    <div class="lightbox-heading">
      <div aria-live="polite" aria-atomic="true">
        <h2 class="lightbox-title" id="lightbox-title"></h2>
        <div class="lightbox-context">
          <div class="lightbox-viewport" id="lightbox-viewport"></div>
          <div class="screen-nav-info" data-review-position></div>
          <div class="lightbox-message" id="lightbox-coverage"></div>
        </div>
      </div>
      <button type="button" class="btn btn-secondary btn-sm" id="lightbox-close" autofocus>Close</button>
    </div>
    <div class="lightbox-toolbar">
      <div class="lightbox-actions">
        <div class="flex gap-2">
          <button type="button" class="btn btn-secondary btn-sm" data-review-step="-1">← Previous</button>
          <button type="button" class="btn btn-secondary btn-sm" data-review-step="1">Next →</button>
        </div>
        <div class="lightbox-controls" role="group" aria-label="Comparison mode">
          <button type="button" class="lightbox-mode-btn" data-lb-mode="side-by-side">Side by Side</button>
          <button type="button" class="lightbox-mode-btn" data-lb-mode="current">Current</button>
          <button type="button" class="lightbox-mode-btn" data-lb-mode="reference">Reference</button>
          <button type="button" class="lightbox-mode-btn" data-lb-mode="diff">Diff</button>
        </div>
        <div class="lightbox-controls" role="group" aria-label="Image scale">
          <button type="button" class="lightbox-mode-btn active" data-lb-scale="fit" aria-pressed="true" disabled>Fit</button>
          <button type="button" class="lightbox-mode-btn" data-lb-scale="actual" aria-pressed="false" disabled>100%</button>
        </div>
      </div>
      <div class="lightbox-disclosure-actions">
        <button type="button" class="btn btn-secondary btn-sm" id="lightbox-jump" aria-expanded="false" aria-controls="lightbox-jump-panel">Jump to capture</button>
        <button type="button" class="btn btn-secondary btn-sm" id="lightbox-guidance-toggle" aria-expanded="false" aria-controls="lightbox-guidance" hidden>Inspection guidance</button>
        <button type="button" class="btn btn-secondary btn-sm" id="lightbox-details" hidden>View capture details</button>
      </div>
      <p class="lightbox-message" id="lightbox-reference-source" hidden></p>
      <p class="lightbox-message" id="lightbox-message" role="status" hidden></p>
      <p class="lightbox-message" id="lightbox-pan-note" hidden>Scroll each image independently.</p>
    </div>
    <section class="lightbox-disclosure" id="lightbox-guidance" tabindex="0" aria-labelledby="lightbox-guidance-toggle" hidden>
      <div class="lightbox-guidance-body"></div>
    </section>
    <section class="lightbox-disclosure" id="lightbox-jump-panel" aria-label="Captures in this review" hidden>
      <ul class="lightbox-jump-list"></ul>
    </section>
    <div class="lightbox-content">
      <div class="lightbox-panel" data-panel="current" hidden>
        <div class="lightbox-panel-label">Current</div>
        <div class="lightbox-image-region" data-image-region role="region" aria-label="Current image" tabindex="0"></div>
      </div>
      <div class="lightbox-panel" data-panel="reference" hidden>
        <div class="lightbox-panel-label">Reference</div>
        <div class="lightbox-image-region" data-image-region role="region" aria-label="Reference image" tabindex="0"></div>
      </div>
      <div class="lightbox-panel" data-panel="diff" hidden>
        <div class="lightbox-panel-label">Diff</div>
        <div class="lightbox-image-region" data-image-region role="region" aria-label="Diff image" tabindex="0"></div>
      </div>
    </div>
  </dialog>

  <!-- Keyboard Hints -->
  <div class="kbd-hints collapsed" id="kbd-hints">
    <button type="button" class="kbd-hints-toggle" aria-label="Keyboard shortcuts" aria-expanded="false" aria-controls="kbd-hints-content" onclick="toggleKbdHints(this)">?</button>
    <div class="kbd-hints-content" id="kbd-hints-content">
      <div class="kbd-hints-title">Keyboard Shortcuts</div>
      <div class="kbd-hints-list">
        <div class="kbd-hint"><kbd class="kbd">1</kbd> Overview</div>
        <div class="kbd-hint"><kbd class="kbd">2</kbd> Screens</div>
        <div class="kbd-hint"><kbd class="kbd">3</kbd> Stories</div>
        <div class="kbd-hint"><kbd class="kbd">←</kbd><kbd class="kbd">→</kbd> Navigate screens</div>
        <div class="kbd-hint"><kbd class="kbd">Esc</kbd> Close lightbox</div>
        <div class="kbd-hint"><kbd class="kbd">C</kbd><kbd class="kbd">R</kbd><kbd class="kbd">S</kbd><kbd class="kbd">D</kbd> Lightbox modes</div>
      </div>
    </div>
  </div>

  <script>
    // State
    const sidebar = document.getElementById('sidebar');
    const lightbox = document.getElementById('lightbox');
    const screenCards = document.querySelectorAll('.screen-card');
    const screenDetailViews = document.querySelectorAll('.screen-detail-view');
    const filterChips = document.querySelectorAll('.filter-chip');
    const screenByID = new Map(Array.from(screenDetailViews, view => [view.dataset.screenId, view]));
    const scenarioSequence = Array.from(screenByID.keys());
    const cardByID = new Map(Array.from(screenCards, card => [card.dataset.screenId, card]));
    let activeScreenID = scenarioSequence[0];
    let reviewSequence = scenarioSequence;
    let reviewFromOverview = false;
    let reviewFilter = 'all';
    let activeFilter = 'all';

    // Sidebar
    try {
      sidebar.classList.toggle('collapsed', localStorage.getItem('sidebar-collapsed') === 'true');
    } catch {
      // Local reports can run with storage disabled.
    }

    document.getElementById('sidebar-toggle').addEventListener('click', () => {
      sidebar.classList.toggle('collapsed');
      try { localStorage.setItem('sidebar-collapsed', sidebar.classList.contains('collapsed')); } catch {}
    });

    // Navigation
    function switchView(viewName) {
      document.querySelectorAll('.sidebar-nav-item').forEach(item => {
        item.classList.toggle('active', item.dataset.nav === viewName);
      });
      document.querySelectorAll('.view-content').forEach(content => {
        content.classList.toggle('active', content.id === 'view-' + viewName);
      });
    }

    document.querySelectorAll('.sidebar-nav-item').forEach(item => {
      item.addEventListener('click', () => openView(item.dataset.nav));
    });

    // Filter chips
    function updateFilterCounts() {
      const counts = { success: 0, info: 0, warning: 0, error: 0 };
      screenCards.forEach(card => {
        const status = card.dataset.status;
        if (counts[status] !== undefined) counts[status]++;
      });
      Object.keys(counts).forEach(key => {
        const el = document.querySelector('[data-count-' + key + ']');
        if (el) el.textContent = counts[key];
      });
    }
    updateFilterCounts();

    function applyFilter(filter) {
      activeFilter = filter;
      filterChips.forEach(chip => {
        const active = chip.dataset.filter === filter;
        chip.classList.toggle('active', active);
        chip.setAttribute('aria-pressed', String(active));
      });
      screenCards.forEach(card => {
        card.hidden = filter !== 'all' && card.dataset.status !== filter;
      });
      document.querySelectorAll('.screen-group').forEach(group => {
        group.hidden = !group.querySelector('.screen-card:not([hidden])');
      });
      const empty = document.getElementById('filter-empty');
      if (empty) empty.hidden = Array.from(screenCards).some(card => !card.hidden);
    }

    filterChips.forEach(chip => {
      chip.addEventListener('click', () => applyFilter(chip.dataset.filter));
    });

    document.getElementById('clear-filter')?.addEventListener('click', () => {
      applyFilter('all');
      filterChips[0].focus();
    });

    // A review keeps its entry sequence until the next entry from Overview, Screens, or Stories.
    function startReview(screenID, fromOverview = false) {
      reviewFromOverview = fromOverview;
      reviewFilter = fromOverview ? activeFilter : 'all';
      reviewSequence = fromOverview
        ? Array.from(screenCards).filter(card => !card.hidden).map(card => card.dataset.screenId)
        : scenarioSequence;
      switchView('screens');
      if (screenByID.has(screenID)) {
        selectScreen(screenID).querySelector('.compare-title').focus();
      }
    }

    function openView(viewName) {
      if (viewName === 'screens') startReview(activeScreenID);
      else switchView(viewName);
    }

    screenCards.forEach(card => {
      card.addEventListener('click', () => startReview(card.dataset.screenId, true));
    });

    function selectScreen(screenID) {
      activeScreenID = screenID;
      screenDetailViews.forEach(view => { view.hidden = view.dataset.screenId !== screenID; });
      screenCards.forEach(card => card.classList.toggle('active', card.dataset.screenId === screenID));
      const view = screenByID.get(screenID);
      updateReviewPosition(view);
      return view;
    }

    function updateReviewPosition(container) {
      const position = reviewSequence.indexOf(activeScreenID);
      const info = container.querySelector('[data-review-position]');
      const filter = Array.from(filterChips).find(chip => chip.dataset.filter === reviewFilter);
      const label = filter?.firstChild.textContent.trim();
      const context = reviewFilter === 'all' ? 'Screen' : label;
      info.textContent = context + ' · ' + (position + 1) + ' of ' + reviewSequence.length;
      container.querySelector('[data-review-step="-1"]').disabled = position <= 0;
      container.querySelector('[data-review-step="1"]').disabled = position >= reviewSequence.length - 1;
    }

    function stepReview(step) {
      const next = reviewSequence[reviewSequence.indexOf(activeScreenID) + step];
      if (next) moveReviewTo(next);
    }

    function moveReviewTo(screenID) {
      if (screenID === activeScreenID) return;
      const previousFocus = document.activeElement;
      const previousStep = previousFocus?.dataset.reviewStep;
      const view = selectScreen(screenID);
      if (lightbox.open) {
        renderLightbox(view);
      } else {
        const stepButton = previousStep && view.querySelector('[data-review-step="' + previousStep + '"]:enabled');
        (stepButton || view.querySelector('.compare-title')).focus();
      }
    }

    document.querySelectorAll('[data-review-step]').forEach(button => {
      button.addEventListener('click', () => stepReview(Number(button.dataset.reviewStep)));
    });

    function setCompareMode(index, mode) {
      const view = screenDetailViews[index];
      if (!view) return;
      view.dataset.compareMode = mode;
      view.querySelectorAll('.compare-mode-btn').forEach(btn => {
        const selected = btn.dataset.mode === mode;
        btn.classList.toggle('active', selected);
        btn.setAttribute('aria-pressed', String(selected));
      });
    }

    document.querySelectorAll('.compare-mode-btn').forEach(btn => {
      btn.addEventListener('click', () => {
        const index = Number.parseInt(btn.dataset.screenIndex, 10);
        if (!Number.isNaN(index)) setCompareMode(index, btn.dataset.mode);
      });
    });

    // Story selection
    const storyButtons = document.querySelectorAll('.story-list-item');
    const storyPanels = new Map(Array.from(document.querySelectorAll('[data-story-detail]'),
      panel => [panel.dataset.storyDetail, panel]));
    const storyCompareIndex = new Map();

    function selectStory(storyID) {
      storyButtons.forEach(button => {
        button.setAttribute('aria-pressed', String(button.dataset.story === storyID));
      });
      storyPanels.forEach((panel, id) => { panel.hidden = id !== storyID; });
      initStoryCompare(storyID);
    }

    document.querySelectorAll('[data-open-story]').forEach(row => {
      row.addEventListener('click', () => {
        const storyID = row.dataset.openStory;
        switchView('stories');
        selectStory(storyID);
        storyPanels.get(storyID).querySelector('.story-detail-title').focus();
      });
    });
    storyButtons.forEach(button => {
      button.addEventListener('click', () => selectStory(button.dataset.story));
    });

    function initStoryCompare(storyID) {
      const section = storyPanels.get(storyID)?.querySelector('[data-story-compare-section]');
      if (!section) return;
      if (storyCompareIndex.has(storyID)) return;

      section.querySelectorAll('.linked-screen-thumb').forEach((thumb, index) => {
        const view = screenByID.get(thumb.dataset.screenId);
        if (!view) {
          thumb.disabled = true;
          return;
        }
        const title = view.querySelector('.compare-title').textContent;
        const img = thumb.querySelector('[data-thumb-img]');
        const source = view.dataset.current || view.dataset.reference;
        setStoryImage(img, source);
        img.hidden = !source;
        thumb.querySelector('[data-thumb-label]').textContent = title + ' · ' + view.dataset.coverage;
        thumb.addEventListener('click', () => setStoryCompareScreen(storyID, index));
      });
      setStoryCompareScreen(storyID, 0);
    }

    function setStoryCompareScreen(storyID, index) {
      const section = storyPanels.get(storyID)?.querySelector('[data-story-compare-section]');
      if (!section) return;
      const container = section.querySelector('.story-screen-compare');
      const thumbs = section.querySelectorAll('.linked-screen-thumb');
      if (!container || index < 0 || index >= thumbs.length) return;

      const screenID = thumbs[index].dataset.screenId;
      const view = screenByID.get(screenID);
      storyCompareIndex.set(storyID, index);

      updateStoryEvidence(container, view);

      // Update header
      const labelEl = container.querySelector('[data-screen-label]');
      const counterEl = container.querySelector('[data-screen-counter]');
      if (labelEl) labelEl.textContent = view?.querySelector('.compare-title').textContent || screenID;
      const openScreen = container.querySelector('[data-open-story-screen]');
      openScreen.disabled = !view;
      openScreen.onclick = () => startReview(screenID);
      if (counterEl) counterEl.textContent = (index + 1) + '/' + thumbs.length;

      // Update nav buttons
      const prevBtn = container.querySelector('[data-action="prev-screen"]');
      const nextBtn = container.querySelector('[data-action="next-screen"]');
      const focused = document.activeElement;
      prevBtn.disabled = index === 0;
      prevBtn.onclick = () => setStoryCompareScreen(storyID, index - 1);
      nextBtn.disabled = index >= thumbs.length - 1;
      nextBtn.onclick = () => setStoryCompareScreen(storyID, index + 1);
      if (focused === prevBtn && prevBtn.disabled) nextBtn.focus();
      else if (focused === nextBtn && nextBtn.disabled) prevBtn.focus();

      // Highlight active thumbnail
      thumbs.forEach((t, i) => {
        t.setAttribute('aria-pressed', String(i === index));
      });
    }

    function setStoryImage(image, source) {
      if (source) image.setAttribute('src', source);
      else image.removeAttribute('src');
    }

    function showReferenceSource(element, source) {
      element.hidden = !source;
      element.textContent = source ? 'Reference source · ' + source : '';
    }

    function updateStoryEvidence(container, view) {
      const {current, reference, coverage, referenceSource} = view?.dataset || {};
      container.querySelector('[data-story-coverage]').textContent = coverage || 'Capture unavailable';
      showReferenceSource(container.querySelector('[data-story-reference]'), referenceSource);
      const slider = container.querySelector('[data-slider]');
      const reveal = slider.querySelector('input');
      const hasPair = Boolean(current && reference);
      slider.hidden = !hasPair;
      reveal.disabled = !hasPair;
      reveal.value = reveal.defaultValue;
      setStoryReveal(reveal);
      setStoryImage(container.querySelector('[data-img-current]'), hasPair && current);
      setStoryImage(container.querySelector('[data-img-reference]'), hasPair && reference);

      const evidence = container.querySelector('[data-story-evidence]');
      evidence.hidden = hasPair;
      const single = evidence.querySelector('[data-story-single-image]');
      const source = !hasPair && (current || reference);
      setStoryImage(single, source);
      single.alt = current ? 'Current capture' : 'Reference capture';
      single.hidden = !source;
      const tiles = !hasPair && view?.querySelector('[data-capture-tiles]');
      evidence.querySelector('[data-story-tiles]').replaceChildren(...(tiles ? [tiles.cloneNode(true)] : []));
      evidence.querySelector('[data-story-no-image]').hidden = Boolean(source || tiles);
    }

    function setStoryReveal(input) {
      const value = input.value + '%';
      input.closest('[data-slider]').style.setProperty('--current-reveal', value);
      input.setAttribute('aria-valuetext', value + ' current');
    }

    document.querySelectorAll('.compare-slider-input').forEach(input => {
      input.addEventListener('input', () => setStoryReveal(input));
    });

    // Track the requested mode separately so unavailable assets can use a temporary fallback.
    const viewerModes = {
      'side-by-side': ['current', 'reference'],
      current: ['current'],
      reference: ['reference'],
      diff: ['diff']
    };
    const modeButtons = lightbox.querySelectorAll('[data-lb-mode]');
    const viewerPanels = Array.from(lightbox.querySelectorAll('[data-panel]'));
    const imageRegions = Array.from(lightbox.querySelectorAll('[data-image-region]'));
    const viewerContent = lightbox.querySelector('.lightbox-content');
    const scaleButtons = lightbox.querySelectorAll('[data-lb-scale]');
    const panNote = document.getElementById('lightbox-pan-note');
    const stackedViewer = matchMedia('(max-width: 720px) and (orientation: portrait)');
    const closeButton = document.getElementById('lightbox-close');
    const detailsButton = document.getElementById('lightbox-details');
    const jumpButton = document.getElementById('lightbox-jump');
    const jumpPanel = document.getElementById('lightbox-jump-panel');
    const jumpList = jumpPanel.querySelector('ul');
    const guidance = document.getElementById('lightbox-guidance');
    const guidanceButton = document.getElementById('lightbox-guidance-toggle');
    const guidanceBody = guidance.querySelector('.lightbox-guidance-body');
    const jumpDisclosure = {button: jumpButton, panel: jumpPanel};
    const guidanceDisclosure = {button: guidanceButton, panel: guidance};
    let activeDisclosure;
    let requestedMode = 'side-by-side';
    let linkedRegions = [];
    const mirroredScroll = new WeakMap();

    function resetViewerScroll() {
      viewerContent.scrollTo(0, 0);
      for (const region of imageRegions) {
        mirroredScroll.delete(region);
        region.scrollTo(0, 0);
      }
    }

    function layoutViewerImages() {
      if (!lightbox.open) return;
      const regions = imageRegions.filter(region => !region.parentElement.hidden);
      const images = regions.map(region => region.querySelector('img'));
      const ready = images.length > 0 && images.every(image => image?.complete && image.naturalWidth > 0);
      linkedRegions = [];
      const previousFocus = document.activeElement;
      const scale = lightbox.dataset.scale;
      scaleButtons.forEach(button => {
        const selected = button.dataset.lbScale === scale;
        button.disabled = !ready;
        button.classList.toggle('active', selected);
        button.setAttribute('aria-pressed', String(selected));
      });
      if (!ready) {
        panNote.hidden = true;
        if (Array.from(scaleButtons).includes(previousFocus)) closeButton.focus();
        return;
      }

      if (images.length === 2) {
        const [current, reference] = images;
        const [first, second] = regions.map(region => region.getBoundingClientRect());
        if (!stackedViewer.matches &&
            current.naturalWidth === reference.naturalWidth && current.naturalHeight === reference.naturalHeight &&
            Math.abs(first.width - second.width) < 1 && Math.abs(first.height - second.height) < 1) {
          linkedRegions = regions;
        }
      }
      panNote.hidden = images.length !== 2 || linkedRegions.length > 0;

      const ratios = images.map((image, i) => Math.min(1,
        regions[i].clientWidth / image.naturalWidth, regions[i].clientHeight / image.naturalHeight));
      images.forEach((image, i) => {
        const ratio = scale === 'actual' ? 1 : linkedRegions.length ? Math.min(...ratios) : ratios[i];
        image.style.width = image.naturalWidth * ratio + 'px';
        image.style.height = image.naturalHeight * ratio + 'px';
      });
      if (scale === 'actual' && linkedRegions.length) {
        const activeRegion = linkedRegions.find(region => region.contains(previousFocus)) || linkedRegions[0];
        mirrorViewerScroll(activeRegion);
      }
    }

    function mirrorViewerScroll(region) {
      if (lightbox.dataset.scale !== 'actual' || !linkedRegions.includes(region)) return;
      const partner = linkedRegions.find(other => other !== region);
      const left = Math.min(region.scrollLeft, partner.scrollWidth - partner.clientWidth);
      const top = Math.min(region.scrollTop, partner.scrollHeight - partner.clientHeight);
      if (partner.scrollLeft === left && partner.scrollTop === top) return;
      partner.scrollTo(left, top);
      mirroredScroll.set(partner, {left: partner.scrollLeft, top: partner.scrollTop});
    }

    const viewerResize = new ResizeObserver(layoutViewerImages);
    imageRegions.forEach(region => {
      viewerResize.observe(region);
      region.addEventListener('scroll', () => {
        const mirrored = mirroredScroll.get(region);
        mirroredScroll.delete(region);
        if (mirrored?.left === region.scrollLeft && mirrored.top === region.scrollTop) return;
        if (lightbox.open) mirrorViewerScroll(region);
      });
    });
    stackedViewer.addEventListener('change', layoutViewerImages);

    scaleButtons.forEach(button => {
      button.addEventListener('click', () => {
        if (lightbox.dataset.scale === button.dataset.lbScale) return;
        lightbox.dataset.scale = button.dataset.lbScale;
        resetViewerScroll();
        layoutViewerImages();
      });
    });

    function jumpItem(screenID, position) {
      const view = screenByID.get(screenID);
      const item = document.createElement('li');
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'lightbox-jump-item';
      button.dataset.jumpScreenId = screenID;

      const preview = document.createElement('span');
      preview.className = 'lightbox-jump-preview';
      const unavailable = document.createElement('span');
      unavailable.textContent = 'No current image';
      if (view.dataset.current) {
        const image = new Image();
        image.alt = '';
        image.loading = 'lazy';
        image.addEventListener('error', () => preview.replaceChildren(unavailable), {once: true});
        preview.append(image);
        image.src = view.dataset.current;
      } else {
        preview.append(unavailable);
      }

      const title = document.createElement('span');
      title.className = 'lightbox-jump-title';
      title.textContent = view.querySelector('.compare-title').textContent;
      const meta = document.createElement('span');
      meta.className = 'lightbox-jump-meta';
      meta.textContent = (position + 1) + ' of ' + reviewSequence.length +
        (view.dataset.viewport ? ' · ' + view.dataset.viewport : '');
      const marker = document.createElement('span');
      marker.className = 'lightbox-jump-current';
      marker.setAttribute('aria-hidden', 'true');
      marker.textContent = 'Active capture';
      button.append(preview, title, meta, marker);
      button.addEventListener('click', () => {
        closeViewerDisclosure();
        moveReviewTo(screenID);
      });
      item.append(button);
      return item;
    }

    function updateJumpSelection() {
      jumpList.querySelectorAll('[data-jump-screen-id]').forEach(button => {
        if (button.dataset.jumpScreenId === activeScreenID) button.setAttribute('aria-current', 'true');
        else button.removeAttribute('aria-current');
      });
    }

    function closeViewerDisclosure(restoreFocus = true) {
      if (!activeDisclosure) return;
      const {button, panel} = activeDisclosure;
      activeDisclosure = undefined;
      panel.hidden = true;
      button.setAttribute('aria-expanded', 'false');
      if (panel === jumpPanel) jumpList.replaceChildren();
      if (restoreFocus) button.focus();
    }

    function openViewerDisclosure(disclosure, focusTarget) {
      closeViewerDisclosure(false);
      activeDisclosure = disclosure;
      disclosure.panel.hidden = false;
      disclosure.panel.scrollTop = 0;
      disclosure.button.setAttribute('aria-expanded', 'true');
      focusTarget.focus();
    }

    jumpButton.addEventListener('click', () => {
      if (activeDisclosure === jumpDisclosure) {
        closeViewerDisclosure();
        return;
      }
      jumpList.replaceChildren(...reviewSequence.map(jumpItem));
      updateJumpSelection();
      openViewerDisclosure(jumpDisclosure, jumpList.querySelector('[aria-current="true"]'));
    });

    guidanceButton.addEventListener('click', () => {
      if (activeDisclosure === guidanceDisclosure) closeViewerDisclosure();
      else openViewerDisclosure(guidanceDisclosure, guidance);
    });

    function openLightbox(mode) {
      const view = screenByID.get(activeScreenID);
      if (!view || lightbox.open) return;
      requestedMode = mode || (view.dataset.compareMode === 'diff-only' ? 'diff' : 'side-by-side');
      renderLightbox(view);
      lightbox.showModal();
      layoutViewerImages();
    }

    function renderLightbox(view) {
      const previousFocus = document.activeElement;
      const title = view.querySelector('.compare-title').textContent;
      const viewerTitle = document.getElementById('lightbox-title');
      viewerTitle.textContent = title;
      viewerTitle.title = title;
      document.getElementById('lightbox-viewport').textContent = view.dataset.viewport;
      document.getElementById('lightbox-coverage').textContent = view.dataset.coverage;
      showReferenceSource(document.getElementById('lightbox-reference-source'), view.dataset.referenceSource);
      const hadGuidanceFocus = guidance.contains(previousFocus);
      renderViewerGuidance(view);
      if (lightbox.open && hadGuidanceFocus) (guidanceButton.hidden ? closeButton : guidanceButton).focus();
      updateReviewPosition(lightbox);
      updateJumpSelection();
      lightbox.dataset.scale = 'fit';
      resetViewerScroll();
      viewerPanels.forEach(panel => {
        const region = panel.querySelector('[data-image-region]');
        region.replaceChildren();
        const kind = panel.dataset.panel;
        if (!view.dataset[kind]) return;
        const image = new Image();
        image.alt = panel.querySelector('.lightbox-panel-label').textContent + ' · ' + title;
        image.addEventListener('load', () => {
          if (image.isConnected) layoutViewerImages();
        }, {once: true});
        image.addEventListener('error', () => {
          if (!image.isConnected) return;
          image.remove();
          updateViewerMode();
        }, {once: true});
        region.append(image);
        image.src = view.dataset[kind];
      });
      updateViewerMode(previousFocus);
    }

    function renderViewerGuidance(view) {
      const panels = Array.from(view.querySelectorAll('[data-inspection-guidance], [data-capture-tiles]'));
      if (activeDisclosure === guidanceDisclosure) closeViewerDisclosure(false);
      guidanceButton.hidden = panels.length === 0;
      guidanceButton.textContent = panels.some(panel => panel.hasAttribute('data-inspection-guidance'))
        ? 'Inspection guidance' : 'Capture tiles';
      guidanceBody.replaceChildren(...panels.map(panel => {
        const copy = panel.cloneNode(true);
        copy.querySelectorAll('.evidence-checkbox').forEach(checkbox => checkbox.remove());
        copy.querySelectorAll('a').forEach(link => { link.target = '_blank'; });
        return copy;
      }));
    }

    function updateViewerMode(previousFocus = document.activeElement) {
      const available = new Set(viewerPanels.filter(panel => panel.querySelector('img')).map(panel => panel.dataset.panel));
      const canShow = mode => viewerModes[mode].every(kind => available.has(kind));
      const mode = canShow(requestedMode) ? requestedMode : ['current', 'reference', 'diff'].find(canShow);
      const modeChanged = lightbox.dataset.mode !== (mode || 'unavailable');
      lightbox.dataset.mode = mode || 'unavailable';
      modeButtons.forEach(button => {
        const selected = button.dataset.lbMode === mode;
        button.disabled = !canShow(button.dataset.lbMode);
        button.classList.toggle('active', selected);
        button.setAttribute('aria-pressed', String(selected));
      });
      viewerPanels.forEach(panel => {
        panel.hidden = !mode || !viewerModes[mode].includes(panel.dataset.panel);
      });
      const message = document.getElementById('lightbox-message');
      const modeLabel = key => lightbox.querySelector('[data-lb-mode="' + key + '"]').textContent;
      const view = screenByID.get(activeScreenID);
      const referenceReason = view.dataset.coverage === 'Current only' ? ' No reference image was configured.'
        : !available.has('reference') && view.dataset.referenceSource ? ' The configured reference is unavailable.' : '';
      message.textContent = !mode ? 'No comparison images are available for this capture.' + referenceReason
        : mode === requestedMode ? '' : modeLabel(requestedMode) + ' is unavailable. Showing ' + modeLabel(mode) + '.' + referenceReason;
      message.hidden = !message.textContent;
      detailsButton.hidden = Boolean(mode);
      if (modeChanged) resetViewerScroll();
      if (lightbox.open && lightbox.contains(previousFocus) && (previousFocus.disabled || previousFocus.closest('[hidden]'))) {
        const step = previousFocus.dataset.reviewStep;
        const alternate = step && lightbox.querySelector('[data-review-step="' + -Number(step) + '"]:enabled');
        (alternate || closeButton).focus();
      }
      layoutViewerImages();
    }

    modeButtons.forEach(button => {
      button.addEventListener('click', () => {
        requestedMode = button.dataset.lbMode;
        updateViewerMode();
      });
    });
    function closeLightbox(toScreen = false) {
      closeViewerDisclosure(false);
      lightbox.close();
      if (reviewFromOverview && !toScreen) {
        switchView('overview');
        cardByID.get(activeScreenID)?.focus();
      } else {
        switchView('screens');
        const view = screenByID.get(activeScreenID);
        const target = !toScreen && view.querySelector('[data-expand]');
        (target || view.querySelector('.compare-title')).focus();
      }
    }

    closeButton.addEventListener('click', () => closeLightbox());
    detailsButton.addEventListener('click', () => closeLightbox(true));
    lightbox.addEventListener('cancel', event => {
      event.preventDefault();
      if (activeDisclosure) closeViewerDisclosure();
      else closeLightbox();
    });

    // Keyboard hints
    function toggleKbdHints(button) {
      const collapsed = document.getElementById('kbd-hints').classList.toggle('collapsed');
      button.setAttribute('aria-expanded', String(!collapsed));
    }

    // Keyboard navigation
    document.addEventListener('keydown', (e) => {
      if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey ||
          e.target.closest?.('input, textarea, select, [contenteditable], [role="slider"]')) return;

      const step = e.key === 'ArrowLeft' ? -1 : e.key === 'ArrowRight' ? 1 : 0;
      if (lightbox.open) {
        const inDisclosure = activeDisclosure?.panel.contains(e.target);
        if (step && !inDisclosure && !e.target.closest?.('[data-image-region]')) {
          e.preventDefault();
          stepReview(step);
        } else if (e.key === 'Tab') {
          const stops = Array.from(lightbox.querySelectorAll('button:enabled, a[href], [tabindex="0"]'))
            .filter(element => !element.closest('[hidden]'));
          const first = stops[0], last = stops[stops.length - 1];
          if (e.shiftKey && document.activeElement === first) {
            e.preventDefault();
            last.focus();
          } else if (!e.shiftKey && document.activeElement === last) {
            e.preventDefault();
            first.focus();
          }
        } else if (!inDisclosure) {
          const mode = {c:'current', r:'reference', s:'side-by-side', d:'diff'}[e.key.toLowerCase()];
          if (mode) lightbox.querySelector('[data-lb-mode="' + mode + '"]:enabled')?.click();
        }
        return;
      }

      if (e.key === '1') openView('overview');
      if (e.key === '2') openView('screens');
      if (e.key === '3') openView('stories');
      if (step && document.getElementById('view-screens').classList.contains('active')) {
        e.preventDefault();
        stepReview(step);
      }
    });

    initStoryCompare(storyPanels.keys().next().value);
  </script>
</body>
</html>`))

func (s *Service) GenerateWorkflowReport(ctx context.Context, req WorkflowReportRequest) (WorkflowReportResult, error) {
	if s == nil {
		return WorkflowReportResult{}, newCaptureError(CodeCapture, "generate_workflow_report", "webcap service is not configured", nil)
	}
	scenario := req.Scenario
	if err := normalizeWorkflowScenario(&scenario, s.workflow); err != nil {
		return WorkflowReportResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return WorkflowReportResult{}, wrapCaptureError("generate_workflow_report", err)
	}
	if info, statErr := os.Stat(scenario.Artifacts.CurrentDir); statErr == nil && info.IsDir() {
		release, err := lockCaptureDirectory(ctx, scenario.Artifacts.CurrentDir)
		if err != nil {
			return WorkflowReportResult{}, wrapCaptureError("read_capture_artifacts", err)
		}
		defer release()
	}

	reportPath := filepath.Join(scenario.Artifacts.ReportDir, "index.html")
	metadataPath := filepath.Join(scenario.Artifacts.ReportDir, "report.json")
	stylesheetPath := filepath.Join(scenario.Artifacts.ReportDir, "styles.css")

	entries := make([]WorkflowReportEntry, 0, len(scenario.Screens))
	for _, screen := range scenario.Screens {
		entry, err := s.buildWorkflowReportEntry(ctx, scenario, screen)
		if err != nil {
			return WorkflowReportResult{}, err
		}
		entries = append(entries, entry)
	}
	result := WorkflowReportResult{
		ScenarioID:   scenario.ID,
		ScenarioPath: scenario.SourcePath,
		ReportFormat: scenario.Environment.ReportFormat,
		ReportPath:   reportPath,
		MetadataPath: metadataPath,
		CurrentDir:   scenario.Artifacts.CurrentDir,
		DiffDir:      scenario.Artifacts.DiffDir,
		Entries:      entries,
		CreatedAt:    s.now(),
	}

	reportView, err := stageWorkflowReportAssets(scenario, &result)
	if err != nil {
		return WorkflowReportResult{}, err
	}
	var rendered bytes.Buffer
	if renderErr := workflowReportTemplate.Execute(&rendered, reportView); renderErr != nil {
		return WorkflowReportResult{}, wrapCaptureError("generate_workflow_report_html", renderErr)
	}
	if writeErr := writeFile(reportPath, rendered.Bytes()); writeErr != nil {
		return WorkflowReportResult{}, writeErr
	}
	if writeErr := writeFile(stylesheetPath, []byte(workflowReportStylesheet)); writeErr != nil {
		return WorkflowReportResult{}, writeErr
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return WorkflowReportResult{}, wrapCaptureError("generate_workflow_report_json", err)
	}
	if err := writeFile(metadataPath, append(encoded, '\n')); err != nil {
		return WorkflowReportResult{}, err
	}
	return result, nil
}

func (s *Service) buildWorkflowReportEntry(ctx context.Context, scenario WorkflowScenario, screen WorkflowScreen) (WorkflowReportEntry, error) {
	targetURL, err := workflowScreenURL(scenario, screen, s.workflow)
	if err != nil {
		return WorkflowReportEntry{}, err
	}
	currentPath := filepath.Join(scenario.Artifacts.CurrentDir, screen.OutputName+"."+defaultImageFormat)
	currentMetadata := currentPath + ".json"
	entry := WorkflowReportEntry{
		ScreenID:          screen.ID,
		Label:             screen.Label,
		Route:             screen.Route,
		TargetURL:         targetURL,
		CurrentImagePath:  currentPath,
		CurrentMetadata:   currentMetadata,
		ReferenceImage:    screen.ReferenceImage,
		ReferenceSource:   screen.ReferenceSource,
		CurrentOnly:       screen.ReferenceImage == "",
		ExpectedElements:  append([]string(nil), screen.ExpectedElements...),
		Evidence:          append([]WorkflowEvidenceItem(nil), screen.Evidence...),
		Notes:             append([]string(nil), screen.Notes...),
		Annotations:       append([]string(nil), screen.Annotations...),
		PrimaryStories:    workflowStoriesForIDs(scenario.Stories, screen.PrimaryStories),
		SupportingStories: workflowStoriesForIDs(scenario.Stories, screen.SupportingStories),
	}
	if payload, readErr := os.ReadFile(currentMetadata); readErr == nil { // #nosec G304 -- report metadata paths come from generated or configured capture artifacts.
		var capture CaptureResult
		if unmarshalErr := json.Unmarshal(payload, &capture); unmarshalErr == nil {
			entry.CurrentCapture = &capture
			entry.Warnings = append(entry.Warnings, capture.Warnings...)
		}
	}
	if !entry.CurrentOnly {
		file, err := openWorkflowRegularFile(screen.ReferenceImage)
		if err != nil {
			recordMissingWorkflowReference(&entry, screen.ReferenceImage, err)
		} else {
			_ = file.Close()
		}
	}
	if hasUnstitchedWorkflowCapture(entry) {
		entry.Warnings = append(entry.Warnings, CaptureWarning{
			Code:    "tiled_capture_unstitched",
			Message: "unstitched tiled capture is an artifact set; single-image comparison was skipped",
		})
		return entry, nil
	}
	if entry.CurrentOnly || entry.MissingReference {
		return entry, nil
	}
	currentFile, err := openWorkflowRegularFile(currentPath)
	if err != nil {
		recordUnavailableWorkflowCurrent(&entry, fmt.Sprintf("current capture image %q is unavailable: %v", filepath.Base(currentPath), err))
		return entry, nil
	}
	_ = currentFile.Close()

	comparison := screen.Comparison
	entry.ComparisonMode = comparison.Mode
	comparedCurrentPath, comparedReferencePath, err := prepareWorkflowComparisonImages(entry, comparison, scenario.Artifacts.DiffDir)
	if err != nil {
		entry.Warnings = append(entry.Warnings, errorWarning(err))
		comparedCurrentPath = entry.CurrentImagePath
		comparedReferencePath = entry.ReferenceImage
	}
	entry.ComparedCurrentImagePath = comparedCurrentPath
	entry.ComparedReferenceImagePath = comparedReferencePath

	diffPath := filepath.Join(scenario.Artifacts.DiffDir, screen.OutputName+"."+defaultImageFormat)
	diffMetadata := diffPath + ".json"
	diffResult, err := s.Diff(ctx, DiffRequest{
		BasePath:     entry.ComparedCurrentImagePath,
		ComparePath:  entry.ComparedReferenceImagePath,
		OutputPath:   diffPath,
		MetadataPath: diffMetadata,
	})
	if err != nil {
		entry.Warnings = append(entry.Warnings, errorWarning(err))
		return entry, nil
	}
	entry.DiffImagePath = diffResult.OutputPath
	entry.DiffMetadataPath = diffResult.MetadataPath
	entry.DiffEntry = diffResult.Entry
	entry.DiffSummary = &diffResult.Summary
	if shouldRunWorkflowSemanticDiff(screen.SemanticDiff, entry.DiffEntry) {
		semanticResult, semanticErr := s.runWorkflowSemanticDiff(ctx, scenario, screen, entry)
		if semanticErr != nil {
			entry.Warnings = append(entry.Warnings, errorWarning(semanticErr))
		} else {
			entry.SemanticDiff = &semanticResult
			entry.SemanticMetadataPath = semanticResult.MetadataPath
			entry.SemanticFailure = workflowSemanticDiffFailsPolicy(screen.SemanticDiff, semanticResult)
		}
	}
	return entry, nil
}

func (s *Service) runWorkflowSemanticDiff(ctx context.Context, scenario WorkflowScenario, screen WorkflowScreen, entry WorkflowReportEntry) (SemanticDiffResult, error) {
	metadataPath := filepath.Join(scenario.Artifacts.DiffDir, screen.OutputName+".semantic.json")
	persistRaw := s.semanticDiff.PersistRawResponses && screen.SemanticDiff.PersistRawResponse
	rawResponsePath := ""
	if persistRaw {
		rawResponsePath = screen.SemanticDiff.RawResponsePath
	}
	req := SemanticDiffRequest{
		CurrentPath:        entry.ComparedCurrentImagePath,
		ReferencePath:      entry.ComparedReferenceImagePath,
		Provider:           screen.SemanticDiff.Provider,
		Model:              screen.SemanticDiff.Model,
		Mode:               screen.SemanticDiff.Mode,
		Prompt:             screen.SemanticDiff.Prompt,
		PromptPath:         screen.SemanticDiff.PromptPath,
		Focus:              append([]string(nil), screen.SemanticDiff.Focus...),
		MetadataPath:       metadataPath,
		RawResponsePath:    rawResponsePath,
		Timeout:            screen.SemanticDiff.Timeout,
		MaxOutputTokens:    screen.SemanticDiff.MaxOutputTokens,
		PersistRawResponse: persistRaw,
	}
	if entry.DiffEntry != nil {
		req.PixelContext = semanticPixelContextFromDiffEntry(*entry.DiffEntry)
	}
	return s.SemanticDiff(ctx, req)
}

func shouldRunWorkflowSemanticDiff(config WorkflowSemanticDiff, diffEntry *DiffEntry) bool {
	if !completedWorkflowComparison(diffEntry) || !config.enabled() || config.Run == SemanticDiffRunNever {
		return false
	}
	if config.Run == SemanticDiffRunAlways {
		return true
	}
	return diffEntry.Changed
}

func workflowSemanticDiffFailsPolicy(config WorkflowSemanticDiff, result SemanticDiffResult) bool {
	if config.AdvisoryPolicy != SemanticDiffAdvisoryEnforce {
		return false
	}
	if slices.Contains(config.FailureVerdicts, result.Verdict) {
		return true
	}
	if config.FailureSeverity == "" {
		return false
	}
	return semanticSeverityRank(result.Severity) >= semanticSeverityRank(config.FailureSeverity)
}

func semanticSeverityRank(value SemanticDiffSeverity) int {
	switch value {
	case SemanticDiffSeverityBlocking:
		return 4
	case SemanticDiffSeverityMajor:
		return 3
	case SemanticDiffSeverityMinor:
		return 2
	case SemanticDiffSeverityInfo:
		return 1
	default:
		return 0
	}
}

func workflowStoriesForIDs(index map[string]WorkflowStory, ids []string) []WorkflowStory {
	if len(ids) == 0 {
		return nil
	}
	out := make([]WorkflowStory, 0, len(ids))
	for _, id := range ids {
		story, ok := index[id]
		if !ok {
			continue
		}
		out = append(out, story)
	}
	return out
}

func buildWorkflowStoryReports(entries []WorkflowReportEntry, stories map[string]WorkflowStory) []WorkflowStoryReport {
	keys := make([]string, 0, len(stories))
	for key := range stories {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	entryIndex := make(map[string]WorkflowReportEntry, len(entries))
	for _, entry := range entries {
		entryIndex[entry.ScreenID] = entry
	}
	out := make([]WorkflowStoryReport, 0, len(keys))
	for _, key := range keys {
		report := WorkflowStoryReport{
			StoryID: key,
			Story:   stories[key],
		}
		screenSeen := map[string]struct{}{}
		evidenceSeen := map[string]struct{}{}
		for _, entry := range entries {
			for _, story := range append(append([]WorkflowStory(nil), entry.PrimaryStories...), entry.SupportingStories...) {
				if story.ID != key {
					continue
				}
				if _, exists := screenSeen[entry.ScreenID]; exists {
					continue
				}
				report.ScreenIDs = append(report.ScreenIDs, entry.ScreenID)
				screenSeen[entry.ScreenID] = struct{}{}
				report.Coverage.add(entry.ComparisonOutcome())
				if entry.MissingCurrent {
					report.MissingPaths = append(report.MissingPaths, entry.ScreenID+":current")
				}
				if entry.MissingReference {
					report.MissingPaths = append(report.MissingPaths, entry.ScreenID+":reference")
				}
			}
			for _, item := range entry.Evidence {
				if !slices.Contains(item.Stories, key) {
					continue
				}
				if _, exists := evidenceSeen[item.ID]; exists {
					continue
				}
				report.Evidence = append(report.Evidence, item)
				evidenceSeen[item.ID] = struct{}{}
			}
		}
		report.Status = workflowReviewStatusForStory(report, entryIndex)
		out = append(out, report)
	}
	return out
}

type workflowReportTemplateView struct {
	ScenarioLabel       string
	ScenarioDescription string
	BaseURL             string
	GeneratedAt         string
	ScreenCount         int
	StoryCount          int
	ReviewCount         int
	AttentionCount      int
	MissingCurrent      int
	MissingReference    int
	ReportStatus        WorkflowReviewStatus
	Coverage            WorkflowComparisonCoverage
	Entries             []workflowReportTemplateEntry
	ScreenGroups        []workflowReportScreenGroup
	Stories             []WorkflowStoryReport
}

type workflowReportScreenGroup struct {
	Label   string
	Entries []workflowReportTemplateEntry
}

type workflowReportTemplateEntry struct {
	WorkflowReportEntry
	ViewportLabel          string
	CurrentImageRelative   string
	ReferenceImageRelative string
	DiffImageRelative      string
	TileMetadataRelative   string
	TileArtifactLinks      []workflowReportArtifactLink
}

func (entry workflowReportTemplateEntry) ReferenceLabel() string {
	if entry.ReferenceImage == "" {
		return ""
	}
	if entry.ReferenceSource != "" {
		return entry.ReferenceSource
	}
	return filepath.Base(entry.ReferenceImage) + " · Source unspecified"
}

type workflowReportArtifactLink struct {
	Label        string
	RelativePath string
}

func stageWorkflowReportAssets(scenario WorkflowScenario, result *WorkflowReportResult) (workflowReportTemplateView, error) {
	view := workflowReportTemplateView{
		ScenarioLabel:       scenario.Label,
		ScenarioDescription: scenario.Description,
		BaseURL:             scenario.Environment.BaseURL,
		GeneratedAt:         result.CreatedAt.Format("Jan 2, 2006 at 3:04 PM"),
		ScreenCount:         len(result.Entries),
	}
	reportDir := filepath.Dir(result.ReportPath)
	view.Entries = make([]workflowReportTemplateEntry, 0, len(result.Entries))
	screens := make(map[string]WorkflowScreen, len(scenario.Screens))
	for _, screen := range scenario.Screens {
		screens[screen.ID] = screen
	}
	groupPositions := make(map[string]int)
	for index := range result.Entries {
		entry := &result.Entries[index]
		screen := screens[entry.ScreenID]
		assetDir := filepath.Join("screens", fmt.Sprint(index+1))
		currentRelative, err := stageWorkflowReportCurrent(reportDir, filepath.Join(assetDir, "current"), entry)
		if err != nil {
			return workflowReportTemplateView{}, err
		}
		referenceRelative, err := stageWorkflowReportReference(reportDir, filepath.Join(assetDir, "reference"), entry)
		if err != nil {
			return workflowReportTemplateView{}, err
		}
		var diffRelative string
		if completedWorkflowComparison(entry.DiffEntry) {
			diffRelative, err = stageWorkflowReportAsset(reportDir, filepath.Join(assetDir, "diff"), entry.DiffImagePath)
			if err != nil {
				return workflowReportTemplateView{}, err
			}
		}
		tileMetadataRelative, tileArtifactLinks, err := stageWorkflowTileArtifacts(reportDir, entry)
		if err != nil {
			return workflowReportTemplateView{}, err
		}
		entry.Status = workflowReviewStatusForEntry(*entry)
		if entry.MissingCurrent {
			view.MissingCurrent++
		}
		if entry.MissingReference {
			view.MissingReference++
		}
		switch entry.Status.Level {
		case workflowStatusInfo:
			view.ReviewCount++
		case workflowStatusWarning, workflowStatusError:
			view.AttentionCount++
		}
		templateEntry := workflowReportTemplateEntry{
			WorkflowReportEntry:    *entry,
			ViewportLabel:          workflowReportViewport(scenario.Defaults, screen, entry.CurrentCapture),
			CurrentImageRelative:   currentRelative,
			ReferenceImageRelative: referenceRelative,
			DiffImageRelative:      diffRelative,
			TileMetadataRelative:   tileMetadataRelative,
			TileArtifactLinks:      tileArtifactLinks,
		}
		view.Entries = append(view.Entries, templateEntry)
		lastGroup := len(view.ScreenGroups) - 1
		if screen.StateGroup == "" {
			if lastGroup < 0 || view.ScreenGroups[lastGroup].Label != "" {
				view.ScreenGroups = append(view.ScreenGroups, workflowReportScreenGroup{})
				lastGroup++
			}
		} else if position, ok := groupPositions[screen.StateGroup]; ok {
			lastGroup = position
		} else {
			lastGroup++
			groupPositions[screen.StateGroup] = lastGroup
			view.ScreenGroups = append(view.ScreenGroups, workflowReportScreenGroup{Label: screen.StateGroup})
		}
		group := &view.ScreenGroups[lastGroup]
		group.Entries = append(group.Entries, templateEntry)
	}
	result.Stories = buildWorkflowStoryReports(result.Entries, scenario.Stories)
	result.Status = workflowReviewStatusForReport(result.Entries)
	view.Stories = result.Stories
	view.StoryCount = len(view.Stories)
	view.ReportStatus = result.Status
	view.Coverage = result.ComparisonCoverage()
	return view, nil
}

func recordUnavailableWorkflowCurrent(entry *WorkflowReportEntry, message string) {
	entry.MissingCurrent = true
	entry.Warnings = append(entry.Warnings, CaptureWarning{Code: string(CodeValidation), Message: message})
}

func stageWorkflowReportCurrent(reportDir, assetDir string, entry *WorkflowReportEntry) (string, error) {
	if entry.MissingCurrent || hasUnstitchedWorkflowCapture(*entry) {
		return "", nil
	}
	path := firstNonEmpty(entry.ComparedCurrentImagePath, entry.CurrentImagePath)
	payload, err := readWorkflowReportImage(path)
	if err != nil {
		recordUnavailableWorkflowCurrent(entry, fmt.Sprintf("current capture image %q is unavailable: %v", filepath.Base(path), err))
		return "", nil
	}
	return writeWorkflowReportAsset(reportDir, assetDir, path, payload)
}

func recordMissingWorkflowReference(entry *WorkflowReportEntry, path string, err error) {
	entry.MissingReference = true
	entry.Warnings = append(entry.Warnings, CaptureWarning{
		Code: string(CodeValidation), Message: fmt.Sprintf("reference image %q is unavailable: %v", filepath.Base(path), err),
	})
}

func stageWorkflowReportReference(reportDir, assetDir string, entry *WorkflowReportEntry) (string, error) {
	path := firstNonEmpty(entry.ComparedReferenceImagePath, entry.ReferenceImage)
	if path == "" || entry.MissingReference {
		return "", nil
	}
	if path != entry.ReferenceImage {
		source, err := openWorkflowRegularFile(entry.ReferenceImage)
		if err != nil {
			recordMissingWorkflowReference(entry, entry.ReferenceImage, err)
			return "", nil
		}
		_ = source.Close()
	}
	payload, err := readWorkflowReportFile(path)
	if err != nil {
		recordMissingWorkflowReference(entry, path, err)
		return "", nil
	}
	if !completedWorkflowComparison(entry.DiffEntry) {
		if _, _, err := image.Decode(bytes.NewReader(payload)); err != nil {
			entry.Warnings = append(entry.Warnings, CaptureWarning{
				Code: string(CodeValidation), Message: fmt.Sprintf("reference image %q could not be decoded: %v", filepath.Base(path), err),
			})
			return "", nil
		}
	}
	return writeWorkflowReportAsset(reportDir, assetDir, path, payload)
}

func workflowReportViewport(defaults WorkflowDefaults, screen WorkflowScreen, capture *CaptureResult) string {
	if capture != nil {
		req := capture.ResolvedConfig
		if label := workflowReportViewportLabel(req); label != "" {
			return label
		}
	}

	req := screen.Capture
	applyWorkflowCaptureDefaults(&req, defaults)
	req.DevicePreset = normalizePresetName(req.DevicePreset)
	req.ViewportPreset = normalizePresetName(req.ViewportPreset)
	if validatePresetSelection(req) == nil && applyPresets(&req) == nil {
		return workflowReportViewportLabel(req)
	}
	return ""
}

func workflowReportViewportLabel(req CaptureRequest) string {
	if req.Viewport.Width > 0 && req.Viewport.Height > 0 {
		dimensions := fmt.Sprintf("%d × %d", req.Viewport.Width, req.Viewport.Height)
		if req.DevicePreset != "" {
			return req.DevicePreset + " · " + dimensions
		}
		return dimensions
	}
	return req.DevicePreset
}

func hasUnstitchedWorkflowCapture(entry WorkflowReportEntry) bool {
	return entry.CurrentCapture != nil && entry.CurrentCapture.Tiling != nil && entry.CurrentCapture.Tiling.StitchedPath == ""
}

func stageWorkflowTileArtifacts(reportDir string, entry *WorkflowReportEntry) (string, []workflowReportArtifactLink, error) {
	if !hasUnstitchedWorkflowCapture(*entry) {
		return "", nil, nil
	}
	kind := sanitizeName("tiles-" + firstNonEmpty(entry.ScreenID, "screen"))
	metadataPath := firstNonEmpty(entry.CurrentCapture.Tiling.MetadataPath, entry.CurrentCapture.MetadataPath, entry.CurrentMetadata)
	metadata, readErr := readWorkflowReportFile(metadataPath)
	if readErr != nil && metadataPath != entry.CurrentMetadata {
		metadataPath = entry.CurrentMetadata
		metadata, readErr = readWorkflowReportFile(metadataPath)
	}
	var metadataRelative string
	if readErr == nil {
		var err error
		metadataRelative, err = writeWorkflowReportAsset(reportDir, kind, metadataPath, metadata)
		if err != nil {
			return "", nil, err
		}
	}
	links := make([]workflowReportArtifactLink, 0, len(entry.CurrentCapture.Tiling.Tiles))
	for _, tile := range entry.CurrentCapture.Tiling.Tiles {
		if tile.OutputPath == "" {
			continue
		}
		payload, err := readWorkflowReportImage(tile.OutputPath)
		if err != nil {
			entry.Warnings = append(entry.Warnings, CaptureWarning{
				Code:    "tiled_capture_tile_unavailable",
				Message: fmt.Sprintf("tile %04d %q is unavailable: %v", tile.Index, filepath.Base(tile.OutputPath), err),
			})
			continue
		}
		relative, err := writeWorkflowReportAsset(reportDir, kind, tile.OutputPath, payload)
		if err != nil {
			return "", nil, err
		}
		links = append(links, workflowReportArtifactLink{
			Label:        fmt.Sprintf("Tile %04d", tile.Index),
			RelativePath: relative,
		})
	}
	if len(links) == 0 {
		recordUnavailableWorkflowCurrent(entry, "current capture has no usable tile images")
	}
	return metadataRelative, links, nil
}

func readWorkflowReportFile(path string) ([]byte, error) {
	file, err := openWorkflowRegularFile(path)
	if err != nil {
		return nil, err
	}
	payload, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil {
		return nil, readErr
	}
	return payload, closeErr
}

func readWorkflowReportImage(path string) ([]byte, error) {
	payload, err := readWorkflowReportFile(path)
	if err != nil {
		return nil, err
	}
	if _, _, err := image.Decode(bytes.NewReader(payload)); err != nil {
		return nil, fmt.Errorf("could not be decoded: %w", err)
	}
	return payload, nil
}

func workflowReviewStatusForEntry(entry WorkflowReportEntry) WorkflowReviewStatus {
	switch {
	case entry.MissingCurrent || entry.MissingReference:
		return WorkflowReviewStatus{
			Level:   workflowStatusError,
			Label:   "Missing Assets",
			Summary: "This screen is missing one or more required images.",
		}
	case entry.SemanticFailure:
		return WorkflowReviewStatus{
			Level:   workflowStatusError,
			Label:   "Semantic Failure",
			Summary: "Semantic diff policy flagged this screen.",
		}
	case len(entry.Warnings) > 0:
		return WorkflowReviewStatus{
			Level:   workflowStatusWarning,
			Label:   "Capture Issues",
			Summary: fmt.Sprintf("%d warning(s) require attention.", len(entry.Warnings)),
		}
	case entry.ComparisonOutcome() == WorkflowComparisonChanged:
		return WorkflowReviewStatus{
			Level:   workflowStatusInfo,
			Label:   "Needs Review",
			Summary: fmt.Sprintf("%.2f%% of compared pixels changed.", entry.DiffEntry.ChangedPercent),
		}
	case entry.ComparisonOutcome() == WorkflowComparisonCurrentOnly:
		return WorkflowReviewStatus{Level: workflowStatusSuccess, Label: "Current only", Summary: "Captured for review without a reference image."}
	case entry.ComparisonOutcome() == WorkflowComparisonUnavailable:
		return WorkflowReviewStatus{Level: workflowStatusWarning, Label: "Capture Issues", Summary: "Pixel comparison is unavailable."}
	default:
		return WorkflowReviewStatus{
			Level:   workflowStatusSuccess,
			Label:   "Ready",
			Summary: "No capture warnings or visual diffs detected.",
		}
	}
}

func workflowReviewStatusForStory(report WorkflowStoryReport, entryIndex map[string]WorkflowReportEntry) WorkflowReviewStatus {
	if len(report.MissingPaths) > 0 {
		return WorkflowReviewStatus{
			Level:   workflowStatusError,
			Label:   "Missing Assets",
			Summary: fmt.Sprintf("%d linked asset gap(s) require attention.", len(report.MissingPaths)),
		}
	}

	infoCount := 0
	warningCount := 0
	errorCount := 0
	for _, screenID := range report.ScreenIDs {
		entry, ok := entryIndex[screenID]
		if !ok {
			continue
		}
		switch entry.Status.Level {
		case workflowStatusError:
			errorCount++
		case workflowStatusWarning:
			warningCount++
		case workflowStatusInfo:
			infoCount++
		}
	}

	switch {
	case errorCount > 0:
		return WorkflowReviewStatus{
			Level:   workflowStatusError,
			Label:   "Missing Assets",
			Summary: fmt.Sprintf("%d linked screen(s) have blocking asset issues.", errorCount),
		}
	case warningCount > 0:
		return WorkflowReviewStatus{
			Level:   workflowStatusWarning,
			Label:   "Capture Issues",
			Summary: fmt.Sprintf("%d linked screen(s) have capture warnings.", warningCount),
		}
	case infoCount > 0:
		return WorkflowReviewStatus{
			Level:   workflowStatusInfo,
			Label:   "Needs Review",
			Summary: fmt.Sprintf("%d linked screen(s) show visual changes.", infoCount),
		}
	default:
		summary := "All linked screens are present and diff clean."
		if report.Coverage.CurrentOnly > 0 {
			summary = "Linked capture evidence is available for review."
		}
		return WorkflowReviewStatus{
			Level:   workflowStatusSuccess,
			Label:   "Ready",
			Summary: summary,
		}
	}
}

func workflowReviewStatusForReport(entries []WorkflowReportEntry) WorkflowReviewStatus {
	reviewCount := 0
	attentionCount := 0
	missingCount := 0
	errorCount := 0
	currentOnly := false
	for _, entry := range entries {
		currentOnly = currentOnly || entry.ComparisonOutcome() == WorkflowComparisonCurrentOnly
		switch entry.Status.Level {
		case workflowStatusInfo:
			reviewCount++
		case workflowStatusWarning:
			attentionCount++
		case workflowStatusError:
			attentionCount++
			errorCount++
			if entry.MissingCurrent || entry.MissingReference {
				missingCount++
			}
		}
	}

	switch {
	case errorCount > 0:
		summary := fmt.Sprintf("%d screen(s) need attention.", attentionCount)
		if missingCount > 0 {
			summary = fmt.Sprintf("%d screen(s) need attention, including %d with missing assets.", attentionCount, missingCount)
		}
		return WorkflowReviewStatus{
			Level:   workflowStatusError,
			Label:   "Attention Required",
			Summary: summary,
		}
	case attentionCount > 0:
		return WorkflowReviewStatus{
			Level:   workflowStatusWarning,
			Label:   "Attention Required",
			Summary: fmt.Sprintf("%d screen(s) have capture warnings.", attentionCount),
		}
	case reviewCount > 0:
		return WorkflowReviewStatus{
			Level:   workflowStatusInfo,
			Label:   "Needs Review",
			Summary: fmt.Sprintf("%d screen(s) show visual changes.", reviewCount),
		}
	default:
		summary := "No capture warnings, missing assets, or visual diffs detected."
		if currentOnly {
			summary = "Capture evidence is available for review."
		}
		return WorkflowReviewStatus{
			Level:   workflowStatusSuccess,
			Label:   "Ready",
			Summary: summary,
		}
	}
}

func stageWorkflowReportAsset(reportDir, assetDir, sourcePath string) (string, error) {
	sourcePath = strings.TrimSpace(sourcePath)
	if sourcePath == "" {
		return "", nil
	}
	payload, err := os.ReadFile(sourcePath) // #nosec G304 -- report assets are explicit scenario/generated artifact paths staged into the report.
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", wrapCaptureError("stage_workflow_report_asset", err)
	}
	return writeWorkflowReportAsset(reportDir, assetDir, sourcePath, payload)
}

func writeWorkflowReportAsset(reportDir, assetDir, sourcePath string, payload []byte) (string, error) {
	relativePath := filepath.Join("assets", assetDir, filepath.Base(sourcePath))
	if err := writeFile(filepath.Join(reportDir, relativePath), payload); err != nil {
		return "", err
	}
	assetURL := url.URL{Path: filepath.ToSlash(relativePath)}
	return assetURL.EscapedPath(), nil
}
