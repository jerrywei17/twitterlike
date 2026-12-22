// Package web 是 testboard 的網頁：伺服器端產生 HTML（html/template），時間軸以 inline SVG 繪製。
package web

import (
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	testboardv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/testboard/v1"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/service"
	"github.com/jerrywei17/twitterlike/backend/services/testboard/internal/store"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// 總覽頁顯示的執行次數。
const overviewRuns = 20

type Web struct {
	svc   *service.Service
	pages map[string]*template.Template
}

func New(svc *service.Service) *Web {
	w := &Web{svc: svc, pages: map[string]*template.Template{}}
	for _, p := range []string{"overview", "run", "trace"} {
		w.pages[p] = template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/layout.html", "templates/"+p+".html"))
	}
	return w
}

// Register 把網頁的路由加到 mux。
func (w *Web) Register(mux *http.ServeMux) {
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", w.overview)
	mux.HandleFunc("GET /runs/{id}", w.run)
	mux.HandleFunc("GET /results/{id}", w.trace)
}

func (w *Web) overview(rw http.ResponseWriter, r *http.Request) {
	env := testboardv1.Env_ENV_LOCAL
	if r.URL.Query().Get("env") == "staging" {
		env = testboardv1.Env_ENV_STAGING
	}
	ov, err := w.svc.Overview(r.Context(), int16(env), overviewRuns)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	w.render(rw, r, "overview", map[string]any{"Title": "總覽", "Ov": ov, "Env": env})
}

func (w *Web) run(rw http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	run, results, err := w.svc.GetRun(r.Context(), id)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	var domains []runDomain
	for _, fr := range results {
		if len(domains) == 0 || domains[len(domains)-1].Domain != fr.Domain {
			domains = append(domains, runDomain{Domain: fr.Domain})
		}
		domains[len(domains)-1].Results = append(domains[len(domains)-1].Results, fr)
	}
	var passed, failed int
	for _, fr := range results {
		switch fr.Status {
		case service.StatusPassed:
			passed++
		case service.StatusFailed:
			failed++
		}
	}
	w.render(rw, r, "run", map[string]any{
		"Title": fmt.Sprintf("執行 #%d", run.ID), "Run": run, "Domains": domains,
		"Passed": passed, "Failed": failed, "Total": len(results),
	})
}

type runDomain struct {
	Domain  string
	Results []store.ListFeatureResultsRow
}

func (w *Web) trace(rw http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	storage := r.URL.Query().Get("storage") == "1"
	v, err := w.svc.Trace(r.Context(), id, storage)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	w.render(rw, r, "trace", map[string]any{"Title": v.Result.Title, "V": v, "Storage": storage, "Ticks": ticks(v.EndUs - v.StartUs)})
}

func (w *Web) render(rw http.ResponseWriter, r *http.Request, page string, data map[string]any) {
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := w.pages[page].ExecuteTemplate(rw, "layout", data); err != nil {
		slog.ErrorContext(r.Context(), "render page", "page", page, "err", err)
	}
}

func (w *Web) fail(rw http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, service.ErrNotFound) {
		http.NotFound(rw, r)
		return
	}
	slog.ErrorContext(r.Context(), "page", "path", r.URL.Path, "err", err)
	http.Error(rw, "internal error", http.StatusInternalServerError)
}

// tick 是時間軸上的一個刻度：位置（0–100%）與標籤。
type tick struct {
	Pct   float64
	Label string
}

// ticks 回傳長度 span 微秒的時間軸刻度（約 4–8 個，間隔取 1、2、5 的倍數）。
func ticks(span int64) []tick {
	if span <= 0 {
		return nil
	}
	var step int64
	for mag := int64(1); ; mag *= 10 {
		found := false
		for _, m := range []int64{1, 2, 5} {
			if span/(m*mag) <= 6 {
				step, found = m*mag, true
				break
			}
		}
		if found {
			break
		}
	}
	var out []tick
	for t := int64(0); t <= span; t += step {
		out = append(out, tick{Pct: float64(t) * 100 / float64(span), Label: fmtDur(t)})
	}
	return out
}

func fmtDur(us int64) string {
	switch {
	case us < 1000:
		return fmt.Sprintf("%dµs", us)
	case us < 10_000:
		return fmt.Sprintf("%.1fms", float64(us)/1000)
	case us < 1_000_000:
		return fmt.Sprintf("%dms", us/1000)
	default:
		return fmt.Sprintf("%.2fs", float64(us)/1e6)
	}
}

var protoPkg = regexp.MustCompile(`\btwitterlike\.[a-z]+\.v[0-9]+\.`)

// shortName 縮短顯示用的 span 名稱：去掉 gateway span 的前綴與 proto 套件名稱，
// 例如 "gateway twitterlike.auth.v1.AuthService/Register" → "AuthService/Register"。
func shortName(name string) string {
	return protoPkg.ReplaceAllString(strings.TrimPrefix(name, "gateway "), "")
}

var funcs = template.FuncMap{
	"dur": fmtDur,
	"status": func(s int16) string {
		switch s {
		case service.StatusRunning:
			return "running"
		case service.StatusPassed:
			return "passed"
		case service.StatusFailed:
			return "failed"
		case service.StatusSkipped:
			return "skipped"
		}
		return "none"
	},
	"statusText": func(s int16) string {
		switch s {
		case service.StatusRunning:
			return "執行中"
		case service.StatusPassed:
			return "通過"
		case service.StatusFailed:
			return "失敗"
		case service.StatusSkipped:
			return "略過"
		}
		return "未執行"
	},
	"envText": func(e any) string {
		var v int16
		switch x := e.(type) {
		case int16:
			v = x
		case testboardv1.Env:
			v = int16(x)
		}
		if v == int16(testboardv1.Env_ENV_STAGING) {
			return "staging"
		}
		return "本機"
	},
	"when": func(t time.Time) string { return t.Local().Format("01/02 15:04:05") },
	// bar 回傳 [start, end] 在時間軸 [s, e] 中的位置（0–1000）；太短時至少 2 個單位寬以便看見。
	"bar": func(start, end, s, e int64) map[string]float64 {
		span := float64(e - s)
		x := float64(start-s) / span * 1000
		w := max(float64(end-start)/span*1000, 2)
		x = min(max(x, 0), 1000-w)
		return map[string]float64{"X": x, "W": w}
	},
	"indent": func(d int) int { return d * 16 },
	"add":    func(a, b int) int { return a + b },
	"sub64":  func(a, b int64) int64 { return a - b },
	"short":  shortName,
}
