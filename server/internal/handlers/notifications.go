package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"serverhub/internal/audit"
	"serverhub/internal/database"
	"serverhub/internal/middleware"
	"serverhub/internal/notify"
)

// Notification settings live in app_settings (server-side, all operators
// share them). Secrets are stored encrypted; reads only report hasToken/hasPassword.
type NotificationsHandler struct {
	DB *database.DB
}

func notifyBool(m map[string]string, key string, def bool) bool {
	v, ok := m[key]
	if !ok {
		return def
	}
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

type notifyView struct {
	Enabled bool `json:"enabled"`
	Events  struct {
		DeployFailed  bool `json:"deployFailed"`
		Threshold     bool `json:"threshold"`
		BackupFailed  bool `json:"backupFailed"`
		ProjectFailed bool `json:"projectFailed"`
	} `json:"events"`
	Telegram struct {
		Enabled  bool   `json:"enabled"`
		ChatID   string `json:"chatId"`
		HasToken bool   `json:"hasToken"`
	} `json:"telegram"`
	Push struct {
		Enabled bool `json:"enabled"`
		Devices int  `json:"devices"`
	} `json:"push"`
	Email struct {
		Enabled     bool   `json:"enabled"`
		Host        string `json:"host"`
		Port        string `json:"port"`
		Username    string `json:"username"`
		From        string `json:"from"`
		To          string `json:"to"`
		TLS         bool   `json:"tls"`
		HasPassword bool   `json:"hasPassword"`
	} `json:"email"`
}

// GET /server-hub/api/settings/notifications
func (h *NotificationsHandler) Get(c *gin.Context) {
	m, err := h.DB.Settings()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var v notifyView
	v.Enabled = notifyBool(m, notify.KeyEnabled, false)
	v.Events.DeployFailed = notifyBool(m, notify.KeyOnDeploy, true)
	v.Events.Threshold = notifyBool(m, notify.KeyOnThreshold, true)
	v.Events.BackupFailed = notifyBool(m, notify.KeyOnBackup, true)
	v.Events.ProjectFailed = notifyBool(m, notify.KeyOnProject, true)
	v.Telegram.Enabled = notifyBool(m, notify.KeyTgEnabled, false)
	v.Telegram.ChatID = m[notify.KeyTgChat]
	v.Telegram.HasToken = strings.HasPrefix(m[notify.KeyTgToken], "enc:")
	v.Push.Enabled = notifyBool(m, notify.KeyPushEnabled, true)
	if err := h.DB.QueryRow(`SELECT COUNT(*) FROM push_tokens`).Scan(&v.Push.Devices); err != nil {
		v.Push.Devices = 0
	}
	v.Email.Enabled = notifyBool(m, notify.KeySmtpEnabled, false)
	v.Email.Host = m[notify.KeySmtpHost]
	v.Email.Port = m[notify.KeySmtpPort]
	if v.Email.Port == "" {
		v.Email.Port = "587"
	}
	v.Email.Username = m[notify.KeySmtpUser]
	v.Email.From = m[notify.KeySmtpFrom]
	v.Email.To = m[notify.KeySmtpTo]
	v.Email.TLS = notifyBool(m, notify.KeySmtpTLS, true)
	v.Email.HasPassword = strings.HasPrefix(m[notify.KeySmtpPass], "enc:")
	c.JSON(http.StatusOK, v)
}

// PUT /server-hub/api/settings/notifications — empty token/password keeps
// the stored one.
func (h *NotificationsHandler) Update(c *gin.Context) {
	var body struct {
		Enabled *bool `json:"enabled"`
		Events  struct {
			DeployFailed  *bool `json:"deployFailed"`
			Threshold     *bool `json:"threshold"`
			BackupFailed  *bool `json:"backupFailed"`
			ProjectFailed *bool `json:"projectFailed"`
		} `json:"events"`
		Telegram struct {
			Enabled *bool  `json:"enabled"`
			ChatID  string `json:"chatId"`
			Token   string `json:"token"`
		} `json:"telegram"`
		Push struct {
			Enabled *bool `json:"enabled"`
		} `json:"push"`
		Email struct {
			Enabled  *bool  `json:"enabled"`
			Host     string `json:"host"`
			Port     string `json:"port"`
			Username string `json:"username"`
			Password string `json:"password"`
			From     string `json:"from"`
			To       string `json:"to"`
			TLS      *bool  `json:"tls"`
		} `json:"email"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	port := strings.TrimSpace(body.Email.Port)
	if port != "" {
		if _, err := strconv.Atoi(port); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "smtp port must be numeric"})
			return
		}
	}
	values := map[string]string{
		notify.KeyTgChat:   strings.TrimSpace(body.Telegram.ChatID),
		notify.KeySmtpHost: strings.TrimSpace(body.Email.Host),
		notify.KeySmtpUser: strings.TrimSpace(body.Email.Username),
		notify.KeySmtpFrom: strings.TrimSpace(body.Email.From),
		notify.KeySmtpTo:   strings.TrimSpace(body.Email.To),
	}
	for key, v := range map[string]*bool{
		notify.KeyEnabled:     body.Enabled,
		notify.KeyOnDeploy:    body.Events.DeployFailed,
		notify.KeyOnThreshold: body.Events.Threshold,
		notify.KeyOnBackup:    body.Events.BackupFailed,
		notify.KeyOnProject:   body.Events.ProjectFailed,
		notify.KeyTgEnabled:   body.Telegram.Enabled,
		notify.KeyPushEnabled: body.Push.Enabled,
		notify.KeySmtpEnabled: body.Email.Enabled,
		notify.KeySmtpTLS:     body.Email.TLS,
	} {
		if v != nil {
			values[key] = strconv.FormatBool(*v)
		}
	}
	if port != "" {
		values[notify.KeySmtpPort] = port
	}
	if body.Telegram.Token != "" {
		values[notify.KeyTgToken] = notify.EncryptSecret(body.Telegram.Token)
	}
	if body.Email.Password != "" {
		values[notify.KeySmtpPass] = notify.EncryptSecret(body.Email.Password)
	}
	if err := h.DB.SaveSettings(values); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	u, _ := middleware.CurrentUser(c)
	audit.Write(h.DB, u, "update", "notification-settings", "", "ok", "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// POST /server-hub/api/settings/notifications/test — probe enabled channels.
func (h *NotificationsHandler) Test(c *gin.Context) {
	tg, mail, push := notify.Test(h.DB)
	c.JSON(http.StatusOK, gin.H{"telegram": tg, "email": mail, "push": push})
}
