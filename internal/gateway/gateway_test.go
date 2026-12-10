package gateway_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vyshbuild/internal/analyze"
	"vyshbuild/internal/api"
	"vyshbuild/internal/gateway"
	"vyshbuild/internal/store"
)

func TestSubmissionAndReports(t *testing.T) {
	t.Parallel()

	storeDir, reportDir := t.TempDir(), t.TempDir()
	storage := httptest.NewServer(store.New(storeDir))
	t.Cleanup(storage.Close)
	analysis := httptest.NewServer(analyze.New(reportDir, storage.URL))
	t.Cleanup(analysis.Close)
	handler := gateway.New(storage.URL, analysis.URL)

	cases := []struct {
		name     string
		filename string
		content  []byte
		success  bool
	}{
		{
			name:     "go project in zip",
			filename: "work.zip",
			content:  projectZIP(t, "project/main.go", "package main\nfunc main() {}"),
			success:  true,
		},
		{
			name:     "archive with only readme",
			filename: "readme.zip",
			content:  projectZIP(t, "README.md", "My homework"),
		},
		{
			name:     "invalid source",
			filename: "main.go",
			content:  []byte("package main\nfunc main("),
		},
		{
			name:     "empty file",
			filename: "main.go",
		},
		{
			name:     "broken zip",
			filename: "broken.zip",
			content:  []byte("broken"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			response := submit(t, handler, "homework-3", tc.name, tc.filename, tc.content)
			var report api.Report
			readResponse(t, response, http.StatusCreated, &report)
			if report.Success == nil || *report.Success != tc.success || report.Details == "" ||
				report.ID == "" || report.Student != tc.name || report.AssignmentID != "homework-3" ||
				report.Filename != tc.filename || report.SubmittedAt.IsZero() {
				t.Fatalf("неверный отчет: %+v", report)
			}

			artifact, err := os.ReadFile(filepath.Join(storeDir, report.ID, "artifact"))
			if err != nil || !bytes.Equal(artifact, tc.content) {
				t.Fatalf("неверный сохраненный артефакт: %d байт, %v", len(artifact), err)
			}
			data, err := os.ReadFile(filepath.Join(reportDir, report.ID+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var saved api.Report
			if err := json.Unmarshal(data, &saved); err != nil || saved.ID != report.ID ||
				saved.Status != report.Status || saved.Success == nil || *saved.Success != tc.success {
				t.Fatalf("неверный сохраненный отчет: %s, %v", data, err)
			}
		})
	}

	t.Cleanup(func() {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/assignments/homework-3/reports", nil))
		var summary api.Summary
		readResponse(t, response, http.StatusOK, &summary)
		if summary.Total != len(cases) || summary.Passed != 1 || summary.Failed != 4 || summary.Pending != 0 ||
			len(summary.Reports) != len(cases) {
			t.Fatalf("неверная сводка: %+v", summary)
		}
	})
}

func TestServiceUnavailable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		code string
	}{
		{name: "store", code: "store_unavailable"},
		{name: "analyze", code: "analyze_unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			storage := httptest.NewServer(store.New(t.TempDir()))
			defer storage.Close()
			reportDir := t.TempDir()
			analysis := httptest.NewServer(analyze.New(reportDir, storage.URL))
			defer analysis.Close()
			if tc.name == "store" {
				storage.Close()
			} else {
				analysis.Close()
			}

			handler := gateway.New(storage.URL, analysis.URL)
			response := submit(t, handler, "homework-3", "student", "main.go", []byte("package main\nfunc main() {}"))
			var problem api.Problem
			readResponse(t, response, http.StatusServiceUnavailable, &problem)
			if problem.Code != tc.code || problem.Message == "" {
				t.Fatalf("неверная ошибка: %+v", problem)
			}
			if tc.name == "store" {
				if problem.SubmissionID != "" {
					t.Fatalf("несохраненная сдача получила ID %q", problem.SubmissionID)
				}
				return
			}
			if problem.SubmissionID == "" {
				t.Fatal("ответ не содержит ID сохраненной сдачи")
			}

			restarted := httptest.NewServer(analyze.New(reportDir, storage.URL))
			defer restarted.Close()
			response = httptest.NewRecorder()
			gateway.New(storage.URL, restarted.URL).ServeHTTP(response,
				httptest.NewRequest(http.MethodGet, "/assignments/homework-3/reports", nil))
			var summary api.Summary
			readResponse(t, response, http.StatusOK, &summary)
			if summary.Pending != 1 || len(summary.Reports) != 1 ||
				summary.Reports[0].ID != problem.SubmissionID || summary.Reports[0].Success != nil {
				t.Fatalf("сохраненная сдача отсутствует в сводке: %+v", summary)
			}
		})
	}
}

func projectZIP(t *testing.T, filename, content string) []byte {
	t.Helper()

	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	entry, err := archive.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(entry, content); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func submit(t *testing.T, handler http.Handler, assignment, student, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("assignment_id", assignment); err != nil {
		t.Fatal(err)
	}
	if err := form.WriteField("student", student); err != nil {
		t.Fatal(err)
	}
	file, err := form.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/submissions", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func readResponse(t *testing.T, response *httptest.ResponseRecorder, status int, result any) {
	t.Helper()

	if response.Code != status {
		t.Fatalf("HTTP %d вместо %d: %s", response.Code, status, response.Body.String())
	}
	if !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("неверный Content-Type: %v", response.Header())
	}
	if err := json.Unmarshal(response.Body.Bytes(), result); err != nil {
		t.Fatal(err)
	}
}
