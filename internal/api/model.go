package api

import (
	"encoding/hex"
	"strings"
	"time"
)

const (
	MaxFileSize = 5 << 20
	MaxBodySize = MaxFileSize + (1 << 20)

	Passed  = "passed"
	Failed  = "failed"
	Pending = "pending"
)

type Submission struct {
	ID           string    `json:"submission_id"`
	Student      string    `json:"student"`
	AssignmentID string    `json:"assignment_id"`
	Filename     string    `json:"filename"`
	SubmittedAt  time.Time `json:"submitted_at"`
}

type Report struct {
	Submission
	Status    string     `json:"status"`
	Success   *bool      `json:"success"`
	Details   string     `json:"details"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
}

type Summary struct {
	AssignmentID string   `json:"assignment_id"`
	Total        int      `json:"total"`
	Passed       int      `json:"passed"`
	Failed       int      `json:"failed"`
	Pending      int      `json:"pending"`
	Reports      []Report `json:"reports"`
}

type Problem struct {
	Code         string `json:"code"`
	Message      string `json:"message"`
	SubmissionID string `json:"submission_id,omitempty"`
}

func ValidID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && id == strings.ToLower(id)
}

func ValidLabel(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= 200
}
