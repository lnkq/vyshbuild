package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"vyshbuild/internal/api"
)

type Gateway struct {
	storeURL   string
	analyzeURL string
	client     *http.Client
}

func New(storeURL, analyzeURL string) http.Handler {
	gateway := Gateway{
		storeURL:   strings.TrimRight(storeURL, "/"),
		analyzeURL: strings.TrimRight(analyzeURL, "/"),
		client:     &http.Client{Timeout: 8 * time.Second},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /submissions", gateway.submit)
	mux.HandleFunc("GET /reports/{id}", gateway.report)
	mux.HandleFunc("GET /assignments/{assignment_id}/reports", gateway.assignment)
	mux.HandleFunc("GET /{$}", gateway.page)
	return mux
}

func (g Gateway) submit(w http.ResponseWriter, r *http.Request) {
	var submission api.Submission
	err := api.Call(r.Context(), g.client, http.MethodPost, g.storeURL+"/submissions",
		r.Header.Get("Content-Type"), r.Body, &submission)
	if err != nil {
		status, problem := upstreamProblem("Store", err)
		api.JSON(w, status, problem)
		return
	}

	data, err := json.Marshal(submission)
	if err != nil {
		log.Printf("gateway: encode submission: %v", err)
		api.JSON(w, http.StatusInternalServerError, api.Problem{
			Code:         "submission_encoding_error",
			Message:      "Сдача сохранена. Не удалось подготовить данные для проверки.",
			SubmissionID: submission.ID,
		})
		return
	}

	var report api.Report
	err = api.Call(r.Context(), g.client, http.MethodPost, g.analyzeURL+"/reports", "application/json",
		bytes.NewReader(data), &report)
	if err != nil {
		status, problem := upstreamProblem("Analyze", err)
		problem.Message = "Сдача сохранена. " + problem.Message
		problem.SubmissionID = submission.ID
		api.JSON(w, status, problem)
		return
	}

	w.Header().Set("Location", "/reports/"+report.ID)
	api.JSON(w, http.StatusCreated, report)
}

func (g Gateway) report(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !api.ValidID(id) {
		api.Error(w, http.StatusBadRequest, "invalid_id", "Неверный идентификатор сдачи.")
		return
	}

	var report api.Report
	if err := api.Call(r.Context(), g.client, http.MethodGet, g.analyzeURL+"/reports/"+id, "", nil, &report); err != nil {
		status, problem := upstreamProblem("Analyze", err)
		api.JSON(w, status, problem)
		return
	}
	api.JSON(w, http.StatusOK, report)
}

func (g Gateway) assignment(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("assignment_id"))
	if !api.ValidLabel(id) {
		api.Error(w, http.StatusBadRequest, "invalid_assignment", "Укажите assignment_id длиной до 200 байт.")
		return
	}

	summary, status, problem := g.summary(r.Context(), id)
	if status != http.StatusOK {
		api.JSON(w, status, problem)
		return
	}
	api.JSON(w, status, summary)
}

func (g Gateway) summary(ctx context.Context, id string) (api.Summary, int, api.Problem) {
	query := "?assignment_id=" + url.QueryEscape(id)

	var submissions []api.Submission
	err := api.Call(ctx, g.client, http.MethodGet, g.storeURL+"/submissions"+query, "", nil, &submissions)
	if err != nil {
		status, problem := upstreamProblem("Store", err)
		return api.Summary{}, status, problem
	}

	var reports []api.Report
	err = api.Call(ctx, g.client, http.MethodGet, g.analyzeURL+"/reports"+query, "", nil, &reports)
	if err != nil {
		status, problem := upstreamProblem("Analyze", err)
		return api.Summary{}, status, problem
	}
	return summarize(id, submissions, reports), http.StatusOK, api.Problem{}
}

func summarize(id string, submissions []api.Submission, reports []api.Report) api.Summary {
	sort.Slice(submissions, func(i, j int) bool {
		left, right := submissions[i], submissions[j]
		if left.SubmittedAt.Equal(right.SubmittedAt) {
			return left.ID < right.ID
		}
		return left.SubmittedAt.After(right.SubmittedAt)
	})

	byID := make(map[string]api.Report, len(reports))
	for _, report := range reports {
		byID[report.ID] = report
	}
	summary := api.Summary{
		AssignmentID: id,
		Total:        len(submissions),
		Reports:      make([]api.Report, 0, len(submissions)),
	}
	for _, submission := range submissions {
		report, found := byID[submission.ID]
		switch {
		case !found:
			report = api.Report{
				Submission: submission,
				Status:     api.Pending,
				Details:    "Файл сохранен. Результата проверки пока нет.",
			}
			summary.Pending++
		case report.Status == api.Passed:
			summary.Passed++
		default:
			summary.Failed++
		}
		summary.Reports = append(summary.Reports, report)
	}
	return summary
}

func upstreamProblem(service string, err error) (int, api.Problem) {
	var remote *api.RemoteError
	if errors.As(err, &remote) && remote.Problem.Message != "" &&
		(remote.Status < 500 || remote.Problem.Code == "store_unavailable") {
		return remote.Status, remote.Problem
	}

	log.Printf("gateway: %s: %v", service, err)
	return http.StatusServiceUnavailable, api.Problem{
		Code:    strings.ToLower(service) + "_unavailable",
		Message: "Сервис " + service + " недоступен или не смог обработать запрос. Попробуйте позже.",
	}
}
