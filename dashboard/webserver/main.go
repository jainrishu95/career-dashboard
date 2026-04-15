package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/santifer/career-ops/dashboard/internal/data"
	"github.com/santifer/career-ops/dashboard/internal/model"
)

var careerOpsPath string

// enrichedApp extends CareerApplication with display helpers.
type enrichedApp struct {
	model.CareerApplication
	NormStatus  string
	StatusClass string
	ScoreClass  string
	ScoreDisplay string
}

func enrich(apps []model.CareerApplication) []enrichedApp {
	result := make([]enrichedApp, 0, len(apps))
	for _, a := range apps {
		norm := data.NormalizeStatus(a.Status)
		ea := enrichedApp{
			CareerApplication: a,
			NormStatus:        norm,
			StatusClass:       statusClass(norm),
			ScoreClass:        scoreClass(a.Score),
			ScoreDisplay:      scoreDisplay(a.Score, a.ScoreRaw),
		}
		// Lazy-load report enrichment
		if a.ReportPath != "" {
			ea.Archetype, ea.TlDr, ea.Remote, ea.CompEstimate =
				data.LoadReportSummary(careerOpsPath, a.ReportPath)
		}
		result = append(result, ea)
	}
	// Sort by status priority, then by date desc
	sort.SliceStable(result, func(i, j int) bool {
		pi := data.StatusPriority(result[i].Status)
		pj := data.StatusPriority(result[j].Status)
		if pi != pj {
			return pi < pj
		}
		return result[i].Date > result[j].Date
	})
	return result
}

func statusClass(norm string) string {
	switch norm {
	case "offer":
		return "badge-offer"
	case "interview":
		return "badge-interview"
	case "responded":
		return "badge-responded"
	case "applied":
		return "badge-applied"
	case "evaluated":
		return "badge-evaluated"
	case "rejected":
		return "badge-rejected"
	case "discarded":
		return "badge-discarded"
	case "skip":
		return "badge-skip"
	default:
		return "badge-default"
	}
}

func scoreClass(s float64) string {
	switch {
	case s >= 4.5:
		return "score-top"
	case s >= 4.0:
		return "score-good"
	case s >= 3.5:
		return "score-ok"
	case s > 0:
		return "score-low"
	default:
		return "score-none"
	}
}

func scoreDisplay(s float64, raw string) string {
	if s > 0 {
		return fmt.Sprintf("%.1f", s)
	}
	if raw != "" && raw != "—" && raw != "-" {
		return raw
	}
	return "—"
}

type pageData struct {
	Apps    []enrichedApp
	Metrics model.PipelineMetrics
	Progress model.ProgressMetrics
	Path    string
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	apps := data.ParseApplications(careerOpsPath)
	metrics := data.ComputeMetrics(apps)
	progress := data.ComputeProgressMetrics(apps)
	enriched := enrich(apps)

	pd := pageData{
		Apps:    enriched,
		Metrics: metrics,
		Progress: progress,
		Path:    careerOpsPath,
	}

	tmpl, err := template.New("dashboard").Funcs(template.FuncMap{
		"statusLabel": func(norm string) string {
			labels := map[string]string{
				"offer": "Offer", "interview": "Interview", "responded": "Responded",
				"applied": "Applied", "evaluated": "Evaluated", "rejected": "Rejected",
				"discarded": "Discarded", "skip": "Skip",
			}
			if l, ok := labels[norm]; ok {
				return l
			}
			return strings.Title(norm)
		},
		"pct": func(f float64) string { return fmt.Sprintf("%.0f%%", f) },
		"f1":  func(f float64) string { return fmt.Sprintf("%.1f", f) },
		"add": func(a, b int) int { return a + b },
	}).Parse(dashboardHTML)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(w, pd); err != nil {
		log.Printf("template error: %v", err)
	}
}

func handleAPI(w http.ResponseWriter, r *http.Request) {
	apps := data.ParseApplications(careerOpsPath)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(apps)
}

func openBrowser(url string) {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
		args = []string{url}
	case "linux":
		cmd = "xdg-open"
		args = []string{url}
	default:
		return
	}
	exec.Command(cmd, args...).Start()
}

func main() {
	flag.StringVar(&careerOpsPath, "path", "", "Path to career-ops directory (default: current dir or auto-detect)")
	port := flag.Int("port", 7337, "Port to serve on")
	flag.Parse()

	if careerOpsPath == "" {
		// Auto-detect: walk up from CWD looking for CLAUDE.md
		cwd, _ := os.Getwd()
		for dir := cwd; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err == nil {
				careerOpsPath = dir
				break
			}
		}
		if careerOpsPath == "" {
			careerOpsPath = cwd
		}
	}

	addr := fmt.Sprintf(":%d", *port)
	url := fmt.Sprintf("http://localhost%s", addr)

	http.HandleFunc("/", handleIndex)
	http.HandleFunc("/api/apps", handleAPI)

	fmt.Printf("career-ops dashboard → %s\n", url)
	fmt.Printf("reading from: %s\n", careerOpsPath)
	fmt.Println("ctrl+c to stop")

	go openBrowser(url)

	log.Fatal(http.ListenAndServe(addr, nil))
}

const dashboardHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>career-ops dashboard</title>
<meta http-equiv="refresh" content="30">
<style>
  :root {
    --teal:   hsl(187,74%,32%);
    --teal-lt: hsl(187,40%,95%);
    --purple: hsl(270,70%,45%);
    --bg:     #f8f9fb;
    --card:   #ffffff;
    --border: #e4e6ea;
    --text:   #1a1a2e;
    --muted:  #6b7280;
    --radius: 10px;
  }

  *, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }

  body {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
    font-size: 13px;
    background: var(--bg);
    color: var(--text);
    line-height: 1.5;
  }

  /* ── HEADER ── */
  .header {
    background: var(--card);
    border-bottom: 1px solid var(--border);
    padding: 16px 24px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    position: sticky;
    top: 0;
    z-index: 10;
  }
  .header-brand {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .header-logo {
    width: 28px; height: 28px;
    background: linear-gradient(135deg, var(--teal), var(--purple));
    border-radius: 7px;
    flex-shrink: 0;
  }
  .header h1 {
    font-size: 15px;
    font-weight: 700;
    letter-spacing: -0.01em;
    color: var(--text);
  }
  .header-path {
    font-size: 11px;
    color: var(--muted);
    font-family: 'SF Mono', 'Fira Code', monospace;
  }
  .refresh-hint {
    font-size: 11px;
    color: var(--muted);
  }

  /* ── LAYOUT ── */
  .main { max-width: 1200px; margin: 0 auto; padding: 24px; }

  /* ── METRIC CARDS ── */
  .metrics {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
    gap: 12px;
    margin-bottom: 24px;
  }
  .metric-card {
    background: var(--card);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    padding: 16px;
    text-align: center;
  }
  .metric-card .value {
    font-size: 28px;
    font-weight: 700;
    letter-spacing: -0.02em;
    line-height: 1.1;
  }
  .metric-card .label {
    font-size: 11px;
    color: var(--muted);
    margin-top: 4px;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }
  .metric-total .value   { color: var(--text); }
  .metric-applied .value { color: hsl(215,80%,50%); }
  .metric-interview .value { color: hsl(142,70%,35%); }
  .metric-offer .value   { color: hsl(38,90%,45%); }
  .metric-avg .value     { color: var(--teal); }

  /* ── SECTION TITLE ── */
  .section-title {
    font-size: 11px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--teal);
    margin-bottom: 10px;
  }

  /* ── TABLE ── */
  .table-wrap {
    background: var(--card);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    overflow: hidden;
    margin-bottom: 24px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  thead th {
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--muted);
    padding: 10px 14px;
    text-align: left;
    border-bottom: 1px solid var(--border);
    background: #fafafa;
    white-space: nowrap;
  }
  tbody tr {
    border-bottom: 1px solid #f0f0f0;
    transition: background 0.1s;
  }
  tbody tr:last-child { border-bottom: none; }
  tbody tr:hover { background: #f7f9ff; }
  td {
    padding: 10px 14px;
    vertical-align: middle;
  }
  .td-num { color: var(--muted); font-size: 11px; width: 36px; }
  .td-date { color: var(--muted); font-size: 11px; white-space: nowrap; }
  .td-company { font-weight: 600; color: var(--purple); }
  .td-role { color: var(--text); max-width: 240px; }
  .td-score { text-align: center; }
  .td-pdf { text-align: center; }
  .td-notes { color: var(--muted); font-size: 11px; max-width: 200px;
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

  /* ── BADGES ── */
  .badge {
    display: inline-block;
    padding: 2px 9px;
    border-radius: 20px;
    font-size: 10.5px;
    font-weight: 600;
    white-space: nowrap;
  }
  .badge-offer      { background: hsl(38,90%,92%);  color: hsl(38,90%,30%); }
  .badge-interview  { background: hsl(142,60%,90%); color: hsl(142,70%,28%); }
  .badge-responded  { background: hsl(200,80%,90%); color: hsl(200,80%,28%); }
  .badge-applied    { background: hsl(215,80%,92%); color: hsl(215,80%,35%); }
  .badge-evaluated  { background: hsl(187,40%,92%); color: hsl(187,60%,28%); }
  .badge-rejected   { background: hsl(0,60%,92%);   color: hsl(0,60%,35%); }
  .badge-discarded  { background: #f0f0f0;           color: #777; }
  .badge-skip       { background: #f5f5f5;           color: #aaa; }
  .badge-default    { background: #eee;              color: #666; }

  /* ── SCORE CHIP ── */
  .score-chip {
    display: inline-block;
    padding: 2px 8px;
    border-radius: 6px;
    font-size: 11px;
    font-weight: 700;
    letter-spacing: -0.01em;
  }
  .score-top  { background: hsl(142,60%,90%); color: hsl(142,70%,28%); }
  .score-good { background: hsl(187,40%,92%); color: hsl(187,74%,25%); }
  .score-ok   { background: hsl(45,90%,90%);  color: hsl(38,80%,30%); }
  .score-low  { background: #f0f0f0;           color: #777; }
  .score-none { color: #ccc; font-weight: 400; }

  /* ── LINKS ── */
  a { color: var(--teal); text-decoration: none; }
  a:hover { text-decoration: underline; }
  .link-company { color: var(--purple) !important; }

  /* ── FUNNEL ── */
  .funnel-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(100px, 1fr));
    gap: 8px;
    margin-bottom: 24px;
  }
  .funnel-card {
    background: var(--card);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    padding: 12px 14px;
    text-align: center;
  }
  .funnel-count {
    font-size: 22px;
    font-weight: 700;
    letter-spacing: -0.02em;
    color: var(--text);
  }
  .funnel-label {
    font-size: 10px;
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.05em;
    margin-top: 2px;
  }
  .funnel-pct {
    font-size: 10px;
    color: var(--teal);
    font-weight: 600;
    margin-top: 2px;
  }

  /* ── EMPTY STATE ── */
  .empty {
    text-align: center;
    padding: 48px 24px;
    color: var(--muted);
  }
  .empty-icon { font-size: 32px; margin-bottom: 12px; }
  .empty p { font-size: 13px; }

  /* ── FOOTER ── */
  .footer {
    text-align: center;
    padding: 16px;
    color: var(--muted);
    font-size: 11px;
    border-top: 1px solid var(--border);
    margin-top: 8px;
  }
</style>
</head>
<body>

<div class="header">
  <div class="header-brand">
    <div class="header-logo"></div>
    <div>
      <h1>career-ops</h1>
      <div class="header-path">{{.Path}}</div>
    </div>
  </div>
  <div class="refresh-hint">auto-refresh every 30s</div>
</div>

<div class="main">

  <!-- METRICS -->
  <div class="metrics">
    <div class="metric-card metric-total">
      <div class="value">{{.Metrics.Total}}</div>
      <div class="label">Total</div>
    </div>
    <div class="metric-card metric-applied">
      <div class="value">{{index .Metrics.ByStatus "applied"}}</div>
      <div class="label">Applied</div>
    </div>
    <div class="metric-card metric-interview">
      <div class="value">{{index .Metrics.ByStatus "interview"}}</div>
      <div class="label">Interviews</div>
    </div>
    <div class="metric-card metric-offer">
      <div class="value">{{index .Metrics.ByStatus "offer"}}</div>
      <div class="label">Offers</div>
    </div>
    <div class="metric-card metric-avg">
      <div class="value">{{f1 .Metrics.AvgScore}}</div>
      <div class="label">Avg Score</div>
    </div>
    <div class="metric-card">
      <div class="value" style="color:var(--purple)">{{.Metrics.Actionable}}</div>
      <div class="label">Active</div>
    </div>
  </div>

  <!-- FUNNEL -->
  {{if .Progress.FunnelStages}}
  <div class="section-title">Pipeline Funnel</div>
  <div class="funnel-grid">
    {{range .Progress.FunnelStages}}
    <div class="funnel-card">
      <div class="funnel-count">{{.Count}}</div>
      <div class="funnel-label">{{.Label}}</div>
      <div class="funnel-pct">{{pct .Pct}}</div>
    </div>
    {{end}}
  </div>
  {{end}}

  <!-- APPLICATIONS TABLE -->
  <div class="section-title">Applications ({{len .Apps}})</div>
  <div class="table-wrap">
    {{if .Apps}}
    <table>
      <thead>
        <tr>
          <th>#</th>
          <th>Date</th>
          <th>Company</th>
          <th>Role</th>
          <th>Status</th>
          <th>Score</th>
          <th>PDF</th>
          <th>Notes</th>
        </tr>
      </thead>
      <tbody>
        {{range .Apps}}
        <tr>
          <td class="td-num">{{.Number}}</td>
          <td class="td-date">{{.Date}}</td>
          <td class="td-company">
            {{if .JobURL}}
              <a class="link-company" href="{{.JobURL}}" target="_blank" rel="noopener">{{.Company}}</a>
            {{else}}
              {{.Company}}
            {{end}}
          </td>
          <td class="td-role">
            {{.Role}}
            {{if .Archetype}}<br><span style="font-size:10px;color:#999">{{.Archetype}}</span>{{end}}
          </td>
          <td>
            <span class="badge {{.StatusClass}}">{{statusLabel .NormStatus}}</span>
          </td>
          <td class="td-score">
            <span class="score-chip {{.ScoreClass}}">{{.ScoreDisplay}}</span>
          </td>
          <td class="td-pdf">
            {{if .HasPDF}}✅{{else}}<span style="color:#ddd">—</span>{{end}}
          </td>
          <td class="td-notes" title="{{.Notes}}">
            {{if .ReportPath}}
              <a href="/report?path={{.ReportPath}}">report</a>{{if .Notes}} · {{end}}
            {{end}}
            {{.Notes}}
          </td>
        </tr>
        {{end}}
      </tbody>
    </table>
    {{else}}
    <div class="empty">
      <div class="empty-icon">📭</div>
      <p>No applications yet.<br>Evaluate a JD with <code>/career-ops oferta</code> to get started.</p>
    </div>
    {{end}}
  </div>

</div>

<div class="footer">career-ops web dashboard · reads live from data/applications.md</div>

</body>
</html>`
