package analyze

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vyshbuild/internal/api"
)

type Service struct {
	dir      string
	storeURL string
	client   *http.Client
}

func New(dir, storeURL string) http.Handler {
	service := Service{
		dir:      dir,
		storeURL: strings.TrimRight(storeURL, "/"),
		client:   &http.Client{Timeout: 3 * time.Second},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /reports", service.analyze)
	mux.HandleFunc("GET /reports/{id}", service.report)
	mux.HandleFunc("GET /reports", service.list)
	return mux
}

func (s Service) analyze(w http.ResponseWriter, r *http.Request) {
	var submission api.Submission
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := json.NewDecoder(r.Body).Decode(&submission); err != nil ||
		!api.ValidID(submission.ID) || !api.ValidLabel(submission.Student) ||
		!api.ValidLabel(submission.AssignmentID) || submission.Filename == "" || submission.SubmittedAt.IsZero() {
		api.Error(w, http.StatusBadRequest, "invalid_submission", "Не переданы данные сохраненной сдачи.")
		return
	}

	content, err := s.artifact(r.Context(), submission.ID)
	if err != nil {
		log.Printf("analyze: fetch artifact: %v", err)
		api.Error(w, http.StatusServiceUnavailable, "store_unavailable", "Analyze не смог получить файл из Store.")
		return
	}

	success, details := check(submission.Filename, content)
	status := api.Failed
	if success {
		status = api.Passed
	}
	now := time.Now().UTC()
	report := api.Report{
		Submission: submission,
		Status:     status,
		Success:    &success,
		Details:    details,
		CheckedAt:  &now,
	}
	if err := s.save(report); err != nil {
		reportError(w, err)
		return
	}
	api.JSON(w, http.StatusCreated, report)
}

func (s Service) artifact(ctx context.Context, id string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.storeURL+"/artifacts/"+id, nil)
	if err != nil {
		return nil, err
	}

	response, err := s.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("store returned HTTP %d", response.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, api.MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > api.MaxFileSize {
		return nil, errors.New("artifact exceeds size limit")
	}
	return data, nil
}

func (s Service) save(report api.Report) error {
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return err
	}

	file, err := os.CreateTemp(s.dir, ".report-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(report)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(s.dir, report.ID+".json"))
}

func (s Service) read(id string) (api.Report, error) {
	var report api.Report
	data, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if err != nil {
		return report, err
	}
	err = json.Unmarshal(data, &report)
	return report, err
}

func (s Service) report(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !api.ValidID(id) {
		api.Error(w, http.StatusBadRequest, "invalid_id", "Неверный идентификатор сдачи.")
		return
	}

	report, err := s.read(id)
	if errors.Is(err, os.ErrNotExist) {
		api.Error(w, http.StatusNotFound, "report_not_found", "Отчет по этой сдаче не найден.")
		return
	}
	if err != nil {
		reportError(w, err)
		return
	}
	api.JSON(w, http.StatusOK, report)
}

func (s Service) list(w http.ResponseWriter, r *http.Request) {
	assignment := r.URL.Query().Get("assignment_id")
	reports := make([]api.Report, 0)

	entries, err := os.ReadDir(s.dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		reportError(w, err)
		return
	}
	for _, entry := range entries {
		id, valid := strings.CutSuffix(entry.Name(), ".json")
		if entry.IsDir() || !valid || !api.ValidID(id) {
			continue
		}
		report, err := s.read(id)
		if err != nil {
			reportError(w, err)
			return
		}
		if report.AssignmentID == assignment {
			reports = append(reports, report)
		}
	}
	api.JSON(w, http.StatusOK, reports)
}

func reportError(w http.ResponseWriter, err error) {
	log.Printf("analyze: %v", err)
	api.Error(w, http.StatusInternalServerError, "report_storage_error", "Analyze не смог сохранить или прочитать отчет.")
}
