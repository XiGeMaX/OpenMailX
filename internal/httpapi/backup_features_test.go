package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/openmailx/openmailx/internal/service"
	"github.com/openmailx/openmailx/internal/testsupport"
)

func authenticatedJSONRequest(
	t *testing.T,
	method, target, token string,
	body any,
) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(context.Background(), method, target, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	setUserSession(request, token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestBackupScheduleAndUploadedPortableRestoreContract(t *testing.T) {
	app, database, server := newHTTPTestServerWithStore(t)
	principal, userToken := registerHTTPAdmin(t, app)
	account := testsupport.CreateAccount(t, database, principal, "imap", "Portable", "portable@example.com", "")
	const passphrase = "portable-backup-key"

	response := authenticatedJSONRequest(t, http.MethodPost, server.URL+"/api/v1/backups", userToken, map[string]any{
		"accountIds":         []string{account.ID},
		"includeAttachments": true,
		"incremental":        true,
		"passphrase":         passphrase,
	})
	if response.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		t.Fatalf("create backup status = %d, body = %s", response.StatusCode, body)
	}
	var backup struct {
		Filename  string `json:"filename"`
		Protected bool   `json:"protected"`
	}
	if err := json.NewDecoder(response.Body).Decode(&backup); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if !backup.Protected {
		t.Fatalf("backup = %+v, want protected", backup)
	}

	response = authenticatedJSONRequest(
		t, http.MethodPost, server.URL+"/api/v1/backups/"+backup.Filename+"/export", userToken,
		map[string]any{"passphrase": passphrase},
	)
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		t.Fatalf("export status = %d, body = %s", response.StatusCode, body)
	}
	portable, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(portable, []byte("portable@example.com")) {
		t.Fatal("protected portable backup contains plaintext account data")
	}

	if _, err := database.DB().ExecContext(t.Context(),
		"UPDATE accounts SET accent = '#123456' WHERE id = ?", account.ID); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "portable.omxb")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(portable); err != nil {
		t.Fatal(err)
	}
	if err := form.WriteField("passphrase", passphrase); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(
		t.Context(), http.MethodPost, server.URL+"/api/v1/backups/restore-upload", &body,
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	setUserSession(request, userToken)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(response.Body)
		response.Body.Close()
		t.Fatalf("upload restore status = %d, body = %s", response.StatusCode, payload)
	}
	var restored service.BackupRestoreResult
	if err := json.NewDecoder(response.Body).Decode(&restored); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if restored.SafetyBackup.Filename == "" || restored.Restored != "portable.omxb" {
		t.Fatalf("restore response = %+v", restored)
	}

	response = authenticatedJSONRequest(t, http.MethodPut, server.URL+"/api/v1/backups/schedule", userToken, map[string]any{
		"enabled":     true,
		"frequency":   "weekly",
		"runTime":     "04:30",
		"weekday":     1,
		"dayOfMonth":  1,
		"timezone":    "UTC",
		"incremental": true,
		"scope": map[string]any{
			"accountIds":         []string{},
			"allAccounts":        true,
			"includeAttachments": true,
		},
		"passphrase": passphrase,
	})
	if response.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(response.Body)
		response.Body.Close()
		t.Fatalf("schedule status = %d, body = %s", response.StatusCode, payload)
	}
	var schedule struct {
		Enabled       bool   `json:"enabled"`
		PassphraseSet bool   `json:"passphraseSet"`
		NextRunAt     string `json:"nextRunAt"`
	}
	if err := json.NewDecoder(response.Body).Decode(&schedule); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if !schedule.Enabled || !schedule.PassphraseSet || !strings.HasSuffix(schedule.NextRunAt, "Z") {
		t.Fatalf("schedule response = %+v", schedule)
	}
}
