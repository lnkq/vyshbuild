package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	dir string
}

func New(dir string) http.Handler {
	service := Service{dir: dir}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /submissions", service.submit)
	mux.HandleFunc("GET /submissions", service.list)
	mux.HandleFunc("GET /artifacts/{id}", service.artifact)
	return mux
}

func (s Service) submit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, api.MaxBodySize)
	if err := r.ParseMultipartForm(api.MaxBodySize); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			api.Error(w, http.StatusRequestEntityTooLarge, "file_too_large", "Максимальный размер файла — 5 МиБ.")
			return
		}
		api.Error(w, http.StatusBadRequest, "invalid_form", "Ожидается форма multipart/form-data.")
		return
	}
	defer r.MultipartForm.RemoveAll()

	student := strings.TrimSpace(r.PostForm.Get("student"))
	assignment := strings.TrimSpace(r.PostForm.Get("assignment_id"))
	files := r.MultipartForm.File["file"]
	if !api.ValidLabel(student) || !api.ValidLabel(assignment) || len(files) != 1 {
		api.Error(w, http.StatusBadRequest, "invalid_submission",
			"Укажите student и assignment_id (до 200 байт каждый) и приложите один файл в поле file.")
		return
	}

	file := files[0]
	if len(file.Filename) > 255 {
		api.Error(w, http.StatusBadRequest, "invalid_filename", "Имя файла должно занимать не более 255 байт.")
		return
	}
	if file.Size > api.MaxFileSize {
		api.Error(w, http.StatusRequestEntityTooLarge, "file_too_large", "Максимальный размер файла — 5 МиБ.")
		return
	}

	source, err := file.Open()
	if err != nil {
		storageError(w, err)
		return
	}
	defer source.Close()

	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		storageError(w, err)
		return
	}
	submission := api.Submission{
		ID:           hex.EncodeToString(id[:]),
		Student:      student,
		AssignmentID: assignment,
		Filename:     file.Filename,
		SubmittedAt:  time.Now().UTC(),
	}
	if err := s.save(submission, source); err != nil {
		storageError(w, err)
		return
	}
	api.JSON(w, http.StatusCreated, submission)
}

func (s Service) save(submission api.Submission, source io.Reader) error {
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return err
	}

	stage, err := os.MkdirTemp(s.dir, ".upload-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	file, err := os.Create(filepath.Join(stage, "artifact"))
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, source)
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return err
	}

	data, err := json.Marshal(submission)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "submission.json"), data, 0o640); err != nil {
		return err
	}
	return os.Rename(stage, filepath.Join(s.dir, submission.ID))
}

func (s Service) list(w http.ResponseWriter, r *http.Request) {
	assignment := r.URL.Query().Get("assignment_id")
	submissions := make([]api.Submission, 0)

	entries, err := os.ReadDir(s.dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		storageError(w, err)
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !api.ValidID(entry.Name()) {
			continue
		}

		data, err := os.ReadFile(filepath.Join(s.dir, entry.Name(), "submission.json"))
		if err != nil {
			storageError(w, err)
			return
		}
		var submission api.Submission
		if err := json.Unmarshal(data, &submission); err != nil {
			storageError(w, err)
			return
		}
		if submission.AssignmentID == assignment {
			submissions = append(submissions, submission)
		}
	}
	api.JSON(w, http.StatusOK, submissions)
}

func (s Service) artifact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !api.ValidID(id) {
		api.Error(w, http.StatusBadRequest, "invalid_id", "Неверный идентификатор сдачи.")
		return
	}

	data, err := os.ReadFile(filepath.Join(s.dir, id, "artifact"))
	if errors.Is(err, os.ErrNotExist) {
		api.Error(w, http.StatusNotFound, "artifact_not_found", "Файл сдачи не найден.")
		return
	}
	if err != nil {
		storageError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	if _, err := w.Write(data); err != nil {
		log.Printf("store: write artifact: %v", err)
	}
}

func storageError(w http.ResponseWriter, err error) {
	log.Printf("store: %v", err)
	api.Error(w, http.StatusInternalServerError, "storage_error", "Store не смог обработать файл или метаданные.")
}
