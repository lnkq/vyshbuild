package gateway

import (
	"html/template"
	"log"
	"net/http"
	"strings"

	"vyshbuild/internal/api"
)

type pageData struct {
	Assignment string
	Summary    *api.Summary
	Error      string
}

func (g Gateway) page(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("assignment_id"))
	data := pageData{Assignment: id}
	status := http.StatusOK
	switch {
	case id == "":
	case !api.ValidLabel(id):
		status = http.StatusBadRequest
		data.Error = "Укажите идентификатор задания длиной до 200 байт."
	default:
		summary, code, problem := g.summary(r.Context(), id)
		status = code
		if code == http.StatusOK {
			data.Summary = &summary
		} else {
			data.Error = problem.Message
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := reportPage.Execute(w, data); err != nil {
		log.Printf("gateway: render page: %v", err)
	}
}

var reportPage = template.Must(template.New("reports").Parse(`<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>ВышBuild — отчеты по сдачам</title>
  <style>
    * { box-sizing: border-box; }
    body { margin: 0; background: #f4f6f9; color: #152239; font: 16px/1.5 system-ui, sans-serif; }
    header { background: #14243b; color: white; padding: 24px 0; }
    header div, main { width: min(1050px, calc(100% - 32px)); margin: auto; }
    header strong { font-size: 1.25rem; }
    main { padding: 32px 0; }
    h1 { margin: 0 0 20px; }
    h2 { margin: 28px 0 12px; }
    label { display: block; font-weight: 600; margin-bottom: 6px; }
    input, button { min-height: 42px; font: inherit; border-radius: 6px; padding: 7px 12px; }
    input { max-width: 100%; border: 1px solid #8899af; }
    button { background: #1556b0; color: white; border: 1px solid #1556b0; cursor: pointer; }
    .fields { display: flex; gap: 8px; flex-wrap: wrap; }
    .counts { display: flex; gap: 8px; flex-wrap: wrap; padding: 0; list-style: none; }
    .counts li { background: white; border: 1px solid #d4dce7; padding: 8px 12px; border-radius: 6px; }
    .results { background: white; border: 1px solid #d4dce7; border-radius: 8px; overflow: auto; }
    table { border-collapse: collapse; width: 100%; min-width: 680px; }
    th, td { text-align: left; vertical-align: top; padding: 12px; border-bottom: 1px solid #e3e8ef; overflow-wrap: anywhere; }
    th { background: #edf1f6; }
    tbody tr:last-child td { border-bottom: 0; }
    .status { display: inline-block; border-radius: 6px; padding: 3px 8px; font-weight: 650; }
    .passed { color: #095c39; background: #dff5e7; }
    .failed, .error { color: #9a2424; background: #fee9e7; }
    .pending { color: #6c4704; background: #fff0cc; }
    .error { padding: 12px; border-radius: 6px; }
    time { white-space: nowrap; }
    a { color: #1556b0; white-space: nowrap; }
  </style>
</head>
<body>
  <header><div><strong>ВышBuild</strong></div></header>
  <main>
    <h1>Отчеты по сдачам</h1>
    <form action="/" method="get">
      <label for="assignment">Идентификатор задания</label>
      <div class="fields">
        <input id="assignment" name="assignment_id" value="{{.Assignment}}" placeholder="hw-3" required>
        <button type="submit">Показать сводку</button>
      </div>
    </form>
    {{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
    {{with .Summary}}
      <h2>Задание {{.AssignmentID}}</h2>
      <ul class="counts">
        <li>Всего <strong>{{.Total}}</strong></li>
        <li>Собралось <strong>{{.Passed}}</strong></li>
        <li>Не собралось <strong>{{.Failed}}</strong></li>
        <li>Без отчета <strong>{{.Pending}}</strong></li>
      </ul>
      {{if .Reports}}
      <div class="results">
        <table aria-label="Сдачи по заданию">
          <thead><tr><th>Студент</th><th>Файл</th><th>Сдано, UTC</th><th>Результат проверки</th></tr></thead>
          <tbody>
            {{range .Reports}}
            <tr>
              <td>{{.Student}}</td>
              <td>{{.Filename}}</td>
              <td><time datetime="{{.SubmittedAt.Format "2006-01-02T15:04:05Z07:00"}}">{{.SubmittedAt.Format "02.01.2006 15:04:05"}}</time></td>
              <td>
                {{if eq .Status "passed"}}<span class="status passed">Собралось</span>
                {{else if eq .Status "failed"}}<span class="status failed">Не собралось</span>
                {{else}}<span class="status pending">Без отчета</span>{{end}}
                <div>{{.Details}}</div>
                {{if ne .Status "pending"}}<a href="/reports/{{.ID}}">Отчет JSON</a>{{end}}
              </td>
            </tr>
            {{end}}
          </tbody>
        </table>
      </div>
      {{else}}<p>По этому заданию пока нет сдач.</p>{{end}}
    {{end}}
  </main>
</body>
</html>`))
