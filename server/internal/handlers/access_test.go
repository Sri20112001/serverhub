package handlers

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/gin-gonic/gin"

	"serverhub/internal/dockerx"
	"serverhub/internal/middleware"
)

// Uses the same RegisterRoutes calls as main.go, so a role change there fails here.
func TestSensitiveReadsAreAdminOnly(t *testing.T) {
	db, cfg, r := testSetupSecure(t)
	authd := middleware.AuthRequired(cfg.JWTSecret)
	group := func(role string) *gin.RouterGroup {
		return r.Group("/v2", authd, middleware.RequireRole(role))
	}
	viewer, operator, admin := group("viewer"), group("operator"), group("admin")
	(&ContainerHandler{DB: db, Docker: &dockerx.Client{}}).RegisterRoutes(viewer, operator, admin)
	(&BackupsHandler{DB: db}).RegisterRoutes(viewer, operator, admin)

	for _, path := range []string{
		"/v2/containers/x",
		"/v2/containers/x/files?path=/",
		"/v2/containers/x/files/read?path=/a",
		"/v2/backups/1/download",
	} {
		for _, user := range []string{"view", "op"} {
			c := &http.Cookie{Name: "serverhub_session", Value: mintToken(t, cfg.JWTSecret, user, map[string]string{"view": "viewer", "op": "operator"}[user])}
			if w := doReq(t, r, "GET", path, nil, []*http.Cookie{c}); w.Code != http.StatusForbidden {
				t.Errorf("%s as %s: want 403, got %d", path, user, w.Code)
			}
		}
		c := &http.Cookie{Name: "serverhub_session", Value: mintToken(t, cfg.JWTSecret, "admin", "admin")}
		if w := doReq(t, r, "GET", path, nil, []*http.Cookie{c}); w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized {
			t.Errorf("%s as admin: got %d", path, w.Code)
		}
	}
	c := &http.Cookie{Name: "serverhub_session", Value: mintToken(t, cfg.JWTSecret, "view", "viewer")}
	if w := doReq(t, r, "GET", "/v2/containers", nil, []*http.Cookie{c}); w.Code == http.StatusForbidden {
		t.Error("viewer lost access to the container list")
	}
}

func TestRedactEnv(t *testing.T) {
	in := container.InspectResponse{Config: &container.Config{Image: "app", Env: []string{"TOKEN=x"}}}
	out := redactEnv(in)
	if len(out.Config.Env) != 0 || out.Config.Image != "app" {
		t.Fatalf("unexpected config: %+v", out.Config)
	}
	redactEnv(container.InspectResponse{}) // nil Config must not panic
}

func TestListDirCmdKeepsPathLiteral(t *testing.T) {
	path := "/a \"b\" $c"
	if got := listDirCmd(path); !reflect.DeepEqual(got, []string{"ls", "-la", "--", path}) {
		t.Fatalf("got %q", got)
	}
}

func TestBackupDownload(t *testing.T) {
	db, _, _ := testSetupSecure(t)
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "run.sh"), []byte("hello"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub/run.sh", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "s.tar.gz")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeTarGz(f, src); err != nil {
		t.Fatal(err)
	}
	f.Close()

	pid, err := db.InsertID(`INSERT INTO projects (name) VALUES ('p')`)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.GET("/backups/:id/download", (&BackupsHandler{DB: db}).Download)
	get := func(path string) (int, []byte) {
		id, err := db.InsertID(`INSERT INTO backups (project_id,kind,path,size_bytes,status,logs) VALUES (?,'snapshot',?,1,'SUCCESS','')`, pid, path)
		if err != nil {
			t.Fatal(err)
		}
		w := doReq(t, r, "GET", "/backups/"+strconv.FormatInt(id, 10)+"/download", nil, nil)
		return w.Code, w.Body.Bytes()
	}

	code, body := get(archive)
	if code != http.StatusOK {
		t.Fatalf("download: %d %s", code, body)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range zr.File {
		rc, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		rc.Close()
		got[e.Name] = string(b)
		if e.Name == "sub/run.sh" && e.Mode().Perm() != 0o755 {
			t.Errorf("mode lost: %v", e.Mode())
		}
		if e.Name == "link" && e.Mode()&os.ModeSymlink == 0 {
			t.Errorf("symlink lost: %v", e.Mode())
		}
	}
	want := map[string]string{"sub/": "", "sub/run.sh": "hello", "link": "sub/run.sh"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("zip contents: got %v, want %v", got, want)
	}

	if code, _ := get(archive + ".gone"); code != http.StatusNotFound {
		t.Errorf("missing archive: want 404, got %d", code)
	}
}
