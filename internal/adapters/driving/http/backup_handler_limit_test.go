package httpapi

import (
	"crypto/rand"
	"crypto/rsa"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appbackup "github.com/eveyproject/evey/internal/app/backup"
	backupfakes "github.com/eveyproject/evey/internal/domain/backup/fakes"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/auth"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

// newLimitedBackupMux serves the backup routes of a service that backs up and
// restores dumps of at most maxDump bytes.
func newLimitedBackupMux(t *testing.T, maxDump int64) (*http.ServeMux, string, *backupfakes.FakeBackupStore) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	gen := auth.NewJWTGenerator(key, time.Minute)
	token, err := gen.GenerateAccessToken(domainuser.Claims{UserID: "u1", IsAdmin: true})
	require.NoError(t, err)
	store := backupfakes.NewFakeBackupStore()
	svc := appbackup.NewService(store, backupfakes.NewFakeDatabaseDumper(), "1.0.0", appbackup.WithMaxDumpBytes(maxDump))
	mux := http.NewServeMux()
	registerBackupRoutes(mux, svc, gen, nil, ratelimit.New(100), ratelimit.New(100))
	return mux, token, store
}

// A database whose dump is above what this server restores gets no backup,
// and the answer says so with the limit and the setting that raises it: an
// archive stored here is one that restores here.
func TestCreateBackup_DumpAboveTheRestoreLimit_413NamesTheLimit(t *testing.T) {
	mux, token, store := newLimitedBackupMux(t, 8) // the fake dump is 13 bytes
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/backups", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "8 bytes")
	assert.Contains(t, w.Body.String(), "EVEY_BACKUP_MAX_DUMP_GB")
	list, err := store.List(req.Context())
	require.NoError(t, err)
	assert.Empty(t, list)
}

// An archive whose dump is above the limit is refused for its size, not as a
// tampered archive.
func TestRestoreBackup_DumpAboveTheRestoreLimit_413NamesTheLimit(t *testing.T) {
	mux, token, _ := newLimitedBackupMux(t, 8)
	req := buildRestoreFormRequest(t, buildValidArchive(t))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "8 bytes")
	assert.NotContains(t, w.Body.String(), "tampered")
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// An upload above what the server accepts is refused as too large, not as a
// missing file.
func TestRestoreBackup_UploadAboveTheLimit_413(t *testing.T) {
	mux, token, _ := newLimitedBackupMux(t, 8)
	const boundary = "evey-test-boundary"
	head := "--" + boundary + "\r\nContent-Disposition: form-data; name=\"backup\"; filename=\"b.tar.gz\"\r\nContent-Type: application/gzip\r\n\r\n"
	body := io.MultiReader(strings.NewReader(head), io.LimitReader(zeros{}, backupUploadOverhead+1024), strings.NewReader("\r\n--"+boundary+"--\r\n"))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/backups/restore", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "backup file required")
}
