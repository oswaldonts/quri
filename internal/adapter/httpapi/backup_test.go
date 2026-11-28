package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func putFile(h http.Handler, path string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.AddCookie(testSessionCookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestBackupExportRestoreBetweenInstallations(t *testing.T) {
	source := newTestRouter(t)
	if rec := send(source, http.MethodPost, "/currencies", `{"code":"CHF"}`); rec.Code >= 300 {
		t.Fatalf("create currency: %d %s", rec.Code, rec.Body)
	}
	exported := send(source, http.MethodGet, "/backup", "")
	if exported.Code != http.StatusOK || !strings.Contains(exported.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("export: %d, %v", exported.Code, exported.Header())
	}

	target := newTestRouter(t)
	if rec := putFile(target, "/backup", exported.Body.Bytes()); rec.Code != http.StatusNoContent {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}
	rec := send(target, http.MethodGet, "/currencies", "")
	if !strings.Contains(rec.Body.String(), "CHF") {
		t.Fatalf("the restored data is missing: %s", rec.Body)
	}
}

func TestBackupRestoreRejectsOtherFiles(t *testing.T) {
	h := newTestRouter(t)
	assertProblem(t, putFile(h, "/backup", []byte("not a database")), http.StatusUnprocessableEntity)
}

func TestBackupRoutesRequireASession(t *testing.T) {
	h := newTestRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/backup", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestBackupRoutesAreOptional(t *testing.T) {
	if rec := send(NewRouter(Services{Auth: testAuth}, quiet), http.MethodGet, "/backup", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 when the router has no backups", rec.Code)
	}
}
