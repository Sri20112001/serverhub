package handlers

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"serverhub/internal/audit"
	"serverhub/internal/config"
	"serverhub/internal/database"
	"serverhub/internal/dockerx"
	"serverhub/internal/events"
	"serverhub/internal/middleware"
	"serverhub/internal/scanfs"
)

// DiscoveryHandler scans the Docker shipyard and configured server roots
// and proposes project/service rows, so fleets can be imported instead of
// typed by hand.
type DiscoveryHandler struct {
	DB     *database.DB
	Docker *dockerx.Client
	Cfg    *config.Config
	Broker *events.Broker
}

type discoveredService struct {
	Name      string `json:"name"`
	Container string `json:"container"`
	Image     string `json:"image"`
	State     string `json:"state"`
	Type      string `json:"type"`
}

type discoveredProject struct {
	Name           string              `json:"name"`
	DeploymentPath string              `json:"deploymentPath"`
	ComposeFile    string              `json:"composeFile"`
	Registered     bool                `json:"registered"`
	Services       []discoveredService `json:"services"`
}

// guessType maps a compose service / image name to a service type.
func guessType(name, image string) string {
	hay := strings.ToLower(name + " " + image)
	switch {
	case strings.Contains(hay, "postgres"), strings.Contains(hay, "mysql"),
		strings.Contains(hay, "mariadb"), strings.Contains(hay, "mongo"),
		strings.Contains(hay, "sqlite"), strings.Contains(hay, "/db"),
		strings.HasSuffix(hay, "db"), strings.Contains(hay, "db:"):
		return "database"
	case strings.Contains(hay, "redis"), strings.Contains(hay, "memcached"),
		strings.Contains(hay, "cache"):
		return "cache"
	case strings.Contains(hay, "worker"), strings.Contains(hay, "queue"),
		strings.Contains(hay, "celery"):
		return "worker"
	case strings.Contains(hay, "api"), strings.Contains(hay, "backend"),
		strings.Contains(hay, "server"):
		return "backend"
	case strings.Contains(hay, "front"), strings.Contains(hay, "web"),
		strings.Contains(hay, "ui"), strings.Contains(hay, "client"),
		strings.Contains(hay, "nginx"), strings.Contains(hay, "caddy"),
		strings.Contains(hay, "apache"), strings.Contains(hay, "httpd"),
		strings.Contains(hay, "html"), strings.Contains(hay, "php"),
		strings.Contains(hay, "site"), strings.Contains(hay, "static"):
		return "frontend"
	default:
		return "other"
	}
}

// GET /server-hub/api/discovery — Docker compose groups plus filesystem
// signature scan results.
func (h *DiscoveryHandler) Scan(c *gin.Context) {
	dockerProjects := h.scanDocker()
	fsProjects := h.scanFS()
	c.JSON(http.StatusOK, gin.H{
		"dockerAvailable": h.Docker.Available(),
		"projects":        dockerProjects,
		"filesystem":      fsProjects,
	})
}

func (h *DiscoveryHandler) scanFS() []scanfs.FoundProject {
	var roots []string
	if h.Cfg != nil {
		roots = h.Cfg.ScanRoots
	}
	found := scanfs.Scan(roots)
	names, paths := h.registeredProjects()
	for i := range found {
		found[i].Registered = names[found[i].Name] || paths[found[i].Path]
	}
	if found == nil {
		found = []scanfs.FoundProject{}
	}
	return found
}

// registeredProjects returns the names and deployment paths already in the
// fleet, so a scan can be compared against them without a query per find.
func (h *DiscoveryHandler) registeredProjects() (names, paths map[string]bool) {
	names, paths = map[string]bool{}, map[string]bool{}
	rows, err := h.DB.Query(`SELECT name, deployment_path FROM projects`)
	if err != nil {
		return names, paths
	}
	defer rows.Close()
	for rows.Next() {
		var name, path string
		if err := rows.Scan(&name, &path); err == nil {
			names[name], paths[path] = true, true
		}
	}
	return names, paths
}

// scanDocker groups live containers by compose project.
func (h *DiscoveryHandler) scanDocker() []discoveredProject {
	if !h.Docker.Available() {
		return []discoveredProject{}
	}
	ctx, cancel := dockerCtx()
	defer cancel()
	list, err := h.Docker.ListContainers(ctx)
	if err != nil {
		return []discoveredProject{}
	}
	groups := map[string]*discoveredProject{}
	order := []string{}
	add := func(key string) *discoveredProject {
		if g, ok := groups[key]; ok {
			return g
		}
		g := &discoveredProject{Name: key, Services: []discoveredService{}}
		groups[key] = g
		order = append(order, key)
		return g
	}
	for _, ctr := range list {
		name := ""
		for _, n := range ctr.Names {
			name = strings.TrimPrefix(n, "/")
			break
		}
		project := ""
		service := ""
		workdir := ""
		configs := ""
		if ctr.Labels != nil {
			project = ctr.Labels["com.docker.compose.project"]
			service = ctr.Labels["com.docker.compose.service"]
			workdir = ctr.Labels["com.docker.compose.project.working_dir"]
			configs = ctr.Labels["com.docker.compose.project.config_files"]
		}
		var g *discoveredProject
		if project != "" {
			g = add(project)
			if g.DeploymentPath == "" {
				if workdir != "" {
					g.DeploymentPath = workdir
				} else if configs != "" {
					first := strings.Split(configs, ",")[0]
					g.DeploymentPath = filepath.Dir(first)
					g.ComposeFile = filepath.Base(first)
				}
			}
			if g.ComposeFile == "" {
				g.ComposeFile = "docker-compose.yml"
			}
		} else {
			// Standalone container: its own one-ship group.
			g = add(name)
			if g.ComposeFile == "" {
				g.ComposeFile = "docker-compose.yml"
			}
		}
		if service == "" {
			service = name
		}
		g.Services = append(g.Services, discoveredService{
			Name:      service,
			Container: name,
			Image:     ctr.Image,
			State:     ctr.State,
			Type:      guessType(service, ctr.Image),
		})
	}
	out := make([]discoveredProject, 0, len(order))
	names, _ := h.registeredProjects()
	for _, key := range order {
		g := groups[key]
		g.Registered = names[g.Name]
		out = append(out, *g)
	}
	return out
}

// POST /server-hub/api/discovery/import — create project + service rows
// from a scan result. Idempotent: re-importing only adds missing services.
func (h *DiscoveryHandler) Import(c *gin.Context) {
	var body struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name is required"})
		return
	}
	name := strings.TrimSpace(body.Name)
	u, _ := middleware.CurrentUser(c)
	// Re-run the scan server-side so the client can't inject arbitrary rows.
	// Filesystem finds are tried first (exact path match wins on servers
	// where compose labels and directory names agree).
	var found *discoveredProject
	if fp := h.detectFS(name); fp != nil {
		found = projectFromFS(*fp)
	} else {
		var err error
		if found, err = h.detect(name); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
			return
		}
		if found == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "no such project in the shipyard scan"})
			return
		}
	}
	pid, added, err := h.importProject(u, found)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if h.Broker != nil {
		h.Broker.Publish("discovery.completed", map[string]interface{}{
			"projectId": pid, "project": name, "servicesAdded": added,
		})
	}
	var branch, env, deployPath, composeFile, status string
	_ = h.DB.QueryRow(`SELECT branch,environment,deployment_path,compose_file,status FROM projects WHERE id=?`, pid).
		Scan(&branch, &env, &deployPath, &composeFile, &status)
	c.JSON(http.StatusOK, gin.H{
		"id": pid, "name": name, "branch": branch, "environment": env,
		"deploymentPath": deployPath, "composeFile": composeFile,
		"status": status, "servicesAdded": added,
	})
}

// POST /server-hub/api/discovery/import-all — import every unregistered
// Docker + filesystem find in one call (backs the dashboard auto-scan
// "Import all" action, so fleets register without one-by-one clicking).
// Idempotent: already-registered projects are skipped.
func (h *DiscoveryHandler) ImportAll(c *gin.Context) {
	u, _ := middleware.CurrentUser(c)
	// One scan serves every import below. Filesystem finds win over Docker
	// groups of the same name, as in Import.
	fromFS := map[string]*discoveredProject{}
	fsProjects := h.scanFS()
	for _, f := range fsProjects {
		if fromFS[f.Name] == nil {
			fromFS[f.Name] = projectFromFS(f)
		}
	}
	seen := map[string]bool{}
	var pending []*discoveredProject
	for _, g := range h.scanDocker() {
		if !g.Registered && !seen[g.Name] {
			seen[g.Name] = true
			if f := fromFS[g.Name]; f != nil {
				pending = append(pending, f)
			} else {
				pending = append(pending, &g)
			}
		}
	}
	for _, f := range fsProjects {
		if !f.Registered && !seen[f.Name] {
			seen[f.Name] = true
			pending = append(pending, fromFS[f.Name])
		}
	}
	imported := []gin.H{}
	failed := []gin.H{}
	total := 0
	for _, p := range pending {
		pid, added, err := h.importProject(u, p)
		if err != nil {
			failed = append(failed, gin.H{"name": p.Name, "error": err.Error(), "code": http.StatusInternalServerError})
			continue
		}
		imported = append(imported, gin.H{"id": pid, "name": p.Name, "servicesAdded": added})
		total += added
	}
	// No broker event here: the caller (dashboard auto-sync) toasts from the
	// response and reloads directly, so a broadcast would double-notify.
	c.JSON(http.StatusOK, gin.H{
		"ok": true, "imported": len(imported), "servicesAdded": total,
		"projects": imported, "failed": failed,
	})
}

// projectFromFS turns a filesystem find into an importable project, taking
// its services from the compose file or, without one, from the stack.
func projectFromFS(fp scanfs.FoundProject) *discoveredProject {
	p := &discoveredProject{Name: fp.Name, DeploymentPath: fp.Path, ComposeFile: fp.ComposeFile}
	if fp.ComposeFile == "" {
		p.ComposeFile = "docker-compose.yml"
	} else {
		for _, s := range scanfs.ParseComposeServices(filepath.Join(fp.Path, fp.ComposeFile)) {
			p.Services = append(p.Services, discoveredService{Name: s, Type: guessType(s, "")})
		}
	}
	if len(p.Services) == 0 {
		svcType := "other"
		for _, st := range fp.Stack {
			stLow := strings.ToLower(st)
			if strings.Contains(stLow, "web") || strings.Contains(stLow, "html") ||
				strings.Contains(stLow, "react") || strings.Contains(stLow, "vue") ||
				strings.Contains(stLow, "php") || strings.Contains(stLow, "vite") ||
				strings.Contains(stLow, "next") || strings.Contains(stLow, "wordpress") ||
				strings.Contains(stLow, "laravel") {
				svcType = "frontend"
				break
			}
		}
		p.Services = append(p.Services, discoveredService{Name: fp.Name, Type: svcType})
	}
	return p
}

// importProject creates the project unless its name is taken, then adds its
// missing services. It returns the project id and how many services it added.
func (h *DiscoveryHandler) importProject(actor string, p *discoveredProject) (pid int64, added int, err error) {
	err = h.DB.QueryRow(`SELECT id FROM projects WHERE name=?`, p.Name).Scan(&pid)
	if err != nil {
		pid, err = h.DB.InsertID(`INSERT INTO projects (name,branch,environment,deployment_path,compose_file,status)
			VALUES (?, 'main', 'production', ?, ?, 'unknown')`,
			p.Name, p.DeploymentPath, p.ComposeFile)
		if err != nil {
			return 0, 0, err
		}
		audit.Write(h.DB, actor, "import", "project", strconv.FormatInt(pid, 10), "ok", p.Name)
	}
	var names, types, containers []string
	for _, s := range p.Services {
		names = append(names, s.Name)
		types = append(types, s.Type)
		containers = append(containers, s.Container)
	}
	res, err := h.DB.Exec(`INSERT INTO services (project_id,name,type,container_name,status)
		SELECT ?::bigint, name, type, container, 'unknown'
		FROM unnest(?::text[], ?::text[], ?::text[]) AS s(name, type, container)
		ON CONFLICT DO NOTHING`, pid, names, types, containers)
	if err != nil {
		return 0, 0, err
	}
	n, _ := res.RowsAffected()
	added = int(n)
	audit.Write(h.DB, actor, "import", "services", strconv.FormatInt(pid, 10), "ok",
		strconv.Itoa(added)+" added")
	return pid, added, nil
}

func (h *DiscoveryHandler) detectFS(name string) *scanfs.FoundProject {
	var roots []string
	if h.Cfg != nil {
		roots = h.Cfg.ScanRoots
	}
	for _, fp := range scanfs.Scan(roots) {
		if fp.Name == name {
			cp := fp
			return &cp
		}
	}
	return nil
}

func (h *DiscoveryHandler) detect(name string) (*discoveredProject, error) {
	if !h.Docker.Available() {
		return nil, dockerx.ErrUnavailable
	}
	ctx, cancel := dockerCtx()
	defer cancel()
	list, err := h.Docker.ListContainers(ctx)
	if err != nil {
		return nil, err
	}
	var g *discoveredProject
	for _, ctr := range list {
		cname := ""
		for _, n := range ctr.Names {
			cname = strings.TrimPrefix(n, "/")
			break
		}
		project := ""
		service := ""
		workdir := ""
		configs := ""
		if ctr.Labels != nil {
			project = ctr.Labels["com.docker.compose.project"]
			service = ctr.Labels["com.docker.compose.service"]
			workdir = ctr.Labels["com.docker.compose.project.working_dir"]
			configs = ctr.Labels["com.docker.compose.project.config_files"]
		}
		key := project
		if key == "" {
			key = cname
		}
		if key != name {
			continue
		}
		if g == nil {
			g = &discoveredProject{Name: name, Services: []discoveredService{}}
		}
		if g.DeploymentPath == "" {
			if workdir != "" {
				g.DeploymentPath = workdir
			} else if configs != "" {
				first := strings.Split(configs, ",")[0]
				g.DeploymentPath = filepath.Dir(first)
				g.ComposeFile = filepath.Base(first)
			}
		}
		if g.ComposeFile == "" {
			g.ComposeFile = "docker-compose.yml"
		}
		if service == "" {
			service = cname
		}
		g.Services = append(g.Services, discoveredService{
			Name:      service,
			Container: cname,
			Image:     ctr.Image,
			State:     ctr.State,
			Type:      guessType(service, ctr.Image),
		})
	}
	return g, nil
}
