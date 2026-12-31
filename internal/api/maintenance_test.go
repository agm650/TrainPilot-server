package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/backup"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/contracttest"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/store"
)

func TestMaintenanceHTTPRequiresAdministratorAndPreservesRuntime(t *testing.T) {
	contracts, err := contracttest.Load("../../api")
	if err != nil {
		t.Fatal(err)
	}
	f := newWebsocketFixture(t)
	ctx := context.Background()
	db := f.api.store.(*store.Store)
	cfg := config.Default()
	cfg.Database.Path = db.DB.FilePath()
	cfg.Maintenance.BackupDirectory = filepath.Join(t.TempDir(), "backups")
	now := time.Now().UTC()
	c := clock.NewFake(now)
	runtime, err := maintenance.New(cfg.Maintenance, db, f.api.auth.SessionReferences(), backup.NewManaged(cfg, ""), c, time.Local, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.api.SetMaintenance(runtime)
	users := service.NewUserServiceWithPasswordParams(db, clock.Real{}, auth.PasswordParams{Iterations: 100_000, SaltLength: 16, KeyLength: 32})
	_, err = users.Create(ctx, "maintenance-admin", "Admin", "correct-horse-2", model.RoleAdministrator, false, false)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := f.api.auth.Login(ctx, "maintenance-admin", "correct-horse-2", "maintenance-admin", "", "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AddAudit(ctx, store.AuditEvent{ID: "expired-audit", OccurredAt: now.Add(-15 * 24 * time.Hour), ActorType: "system", Action: "test"}); err != nil {
		t.Fatal(err)
	}
	request := func(token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/v1/maintenance/purge", bytes.NewBufferString(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		f.api.Handler().ServeHTTP(w, r)
		var value any
		if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		if err := contracts.ValidateResponse("POST", "/api/v1/maintenance/purge", w.Code, w.Header().Get("Content-Type"), value); err != nil {
			t.Fatal("maintenance schema", w.Code, err)
		}
		return w
	}
	if w := request("", `{"types":["all"]}`); w.Code != 401 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request(f.accessToken, `{"types":["all"],"apply":true}`); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request(pair.AccessToken, `{"types":["all"],"olderThan":"0d"}`); w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	w := request(pair.AccessToken, `{"types":["audit"]}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var preview maintenance.Report
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil || !preview.DryRun || preview.Results["audit"].Candidates != 1 {
		t.Fatal(preview, err)
	}
	w = request(pair.AccessToken, `{"types":["audit"],"apply":true}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var result maintenance.Report
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || !result.Complete || result.Results["audit"].Deleted != 1 || result.Backup == "" {
		t.Fatal(result, err)
	}
	if _, err := db.GetLease(ctx, f.lease.ID); err != nil {
		t.Fatal("live lease deleted", err)
	}
	r := httptest.NewRequest("POST", "/api/v1/emergency-stop", nil)
	r.Header.Set("Authorization", "Bearer "+f.accessToken)
	stop := httptest.NewRecorder()
	f.api.Handler().ServeHTTP(stop, r)
	if stop.Code != http.StatusOK && stop.Code != http.StatusNoContent {
		t.Fatal("safety command affected", stop.Code, stop.Body.String())
	}
}
