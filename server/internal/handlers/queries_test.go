package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"

	"serverhub/internal/config"
	"serverhub/internal/dockerx"
	"serverhub/internal/testdb"
)

func TestScanQueryCountIsConstant(t *testing.T) {
	db := testdb.Open(t)
	root := t.TempDir()
	add := func(from, to int) {
		t.Helper()
		for i := from; i < to; i++ {
			dir := filepath.Join(root, fmt.Sprintf("app%02d", i))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services:\n  web:\n    image: x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	h := &DiscoveryHandler{DB: db, Docker: dockerx.New(), Cfg: &config.Config{ScanRoots: []string{root}}}
	add(0, 1)
	if _, err := db.Exec(`INSERT INTO projects (name) VALUES ('app00')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO projects (name, deployment_path) VALUES ('renamed', ?)`, filepath.Join(root, "app01")); err != nil {
		t.Fatal(err)
	}
	few := testdb.CountQueries(t, db, func() { h.scanFS() })
	add(1, 12)
	var registered []string
	many := testdb.CountQueries(t, db, func() {
		for _, f := range h.scanFS() {
			if f.Registered {
				registered = append(registered, f.Name)
			}
		}
	})
	if many != few {
		t.Errorf("1 project: %d queries, 12 projects: %d", few, many)
	}
	slices.Sort(registered)
	if !slices.Equal(registered, []string{"app00", "app01"}) {
		t.Errorf("registered by name or path: got %v", registered)
	}
}

func TestImportKeepsExistingServices(t *testing.T) {
	db := testdb.Open(t)
	h := &DiscoveryHandler{DB: db}
	p := &discoveredProject{Name: "shop", Services: []discoveredService{
		{Name: "web", Type: "frontend"}, {Name: "web", Type: "frontend"}, {Name: "db", Type: "database"},
	}}
	pid, added, err := h.importProject("t", p)
	if err != nil || added != 2 {
		t.Fatalf("first import: added=%d err=%v", added, err)
	}
	if _, err := db.Exec(`UPDATE services SET type='worker' WHERE name='web'`); err != nil {
		t.Fatal(err)
	}
	p.Services = append(p.Services, discoveredService{Name: "cache", Type: "cache"})
	again, added, err := h.importProject("t", p)
	if err != nil || added != 1 || again != pid {
		t.Fatalf("second import: id=%d added=%d err=%v", again, added, err)
	}
	var typ string
	if err := db.QueryRow(`SELECT type FROM services WHERE name='web'`).Scan(&typ); err != nil || typ != "worker" {
		t.Errorf("an existing service must not be overwritten: %q %v", typ, err)
	}
}

func TestRegisterDatabases(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testdb.Open(t)
	pid, err := db.InsertID(`INSERT INTO projects (name) VALUES ('p')`)
	if err != nil {
		t.Fatal(err)
	}
	existing, err := db.InsertID(`INSERT INTO services (project_id, name) VALUES (?, 'orders')`, pid)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.POST("/register", (&DatabasesHandler{DB: db}).Register)
	post := func(names ...string) (registered map[string]int64, skipped []string) {
		t.Helper()
		w := doReq(t, r, "POST", "/register", gin.H{
			"projectId": pid, "databases": names,
			"server": gin.H{"engine": "postgres", "source": "host", "host": "h", "port": 5432},
		}, nil)
		var out struct {
			Registered []struct {
				Database  string `json:"database"`
				ServiceID int64  `json:"serviceId"`
			} `json:"registered"`
			Skipped []string `json:"skipped"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		registered = map[string]int64{}
		for _, e := range out.Registered {
			registered[e.Database] = e.ServiceID
		}
		return registered, out.Skipped
	}

	reg, skipped := post("orders", "users", " users ", "")
	if len(reg) != 2 || reg["orders"] != existing || reg["users"] == 0 || len(skipped) != 0 {
		t.Fatalf("first call: %v skipped %v", reg, skipped)
	}
	reg, skipped = post("orders", "logs")
	if len(reg) != 1 || reg["logs"] == 0 || !slices.Equal(skipped, []string{"orders"}) {
		t.Fatalf("second call: %v skipped %v", reg, skipped)
	}
	var services int
	if err := db.QueryRow(`SELECT COUNT(*) FROM services`).Scan(&services); err != nil || services != 3 {
		t.Errorf("want 3 services, got %d (%v)", services, err)
	}
}

func TestSeedDefaultRulesOnlyAddsMissing(t *testing.T) {
	db := testdb.Open(t)
	n, err := SeedDefaultRules(db, "")
	if err != nil || n != len(DefaultRuleSpecs) {
		t.Fatalf("first seed: %d %v", n, err)
	}
	if _, err := db.Exec(`DELETE FROM alert_rules WHERE name=?`, DefaultRuleSpecs[0].Name); err != nil {
		t.Fatal(err)
	}
	if n, err = SeedDefaultRules(db, ""); err != nil || n != 1 {
		t.Fatalf("second seed: %d %v", n, err)
	}
	var forSec int
	var by string
	if err := db.QueryRow(`SELECT for_sec, created_by FROM alert_rules WHERE name=?`, DefaultRuleSpecs[0].Name).Scan(&forSec, &by); err != nil ||
		forSec != DefaultRuleSpecs[0].ForSec || by != "system" {
		t.Errorf("seeded rule: forSec=%d by=%q err=%v", forSec, by, err)
	}
}

func TestServerGroupsCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testdb.Open(t)
	h := &ServerGroupsHandler{DB: db}
	r := gin.New()
	r.GET("/g", h.List)
	r.POST("/g", h.Create)
	r.DELETE("/g/:id", h.Delete)
	list := func() (out []struct{ ID int64 }) {
		t.Helper()
		if err := json.Unmarshal(doReq(t, r, "GET", "/g", nil, nil).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if len(list()) != 0 {
		t.Fatal("want no groups")
	}
	doReq(t, r, "POST", "/g", gin.H{"name": "prod"}, nil)
	groups := list()
	if len(groups) != 1 {
		t.Fatalf("a new group must be listed at once, got %d", len(groups))
	}
	if n := testdb.CountQueries(t, db, func() { list() }); n != 0 {
		t.Errorf("repeat read: want 0 queries, got %d", n)
	}
	doReq(t, r, "DELETE", fmt.Sprintf("/g/%d", groups[0].ID), nil, nil)
	if len(list()) != 0 {
		t.Error("a deleted group must disappear at once")
	}
}

func TestListAllServices(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testdb.Open(t)
	if _, err := db.Exec(`INSERT INTO services (project_id, name) VALUES (2,'b'),(1,'z'),(1,'a')`); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.GET("/services", (&ServiceHandler{DB: db}).ListAll)
	var out []struct {
		ProjectID int64  `json:"projectId"`
		Name      string `json:"name"`
	}
	if err := json.Unmarshal(doReq(t, r, "GET", "/services", nil, nil).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(out); got != "[{1 a} {1 z} {2 b}]" {
		t.Errorf("got %s", got)
	}
}
