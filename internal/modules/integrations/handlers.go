package integrations

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/budstudio/nas-ecosystem/internal/modulekit"
)

const (
	permRead  = "integrations:read"
	permWrite = "integrations:write"
	permAdmin = "integrations:admin"
)

func (m *Module) registerProtectedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /providers", m.handleProviders)
	mux.HandleFunc("GET /config", m.handleConfigGet)
	mux.HandleFunc("PUT /config", m.handleConfigPut)

	mux.HandleFunc("POST /gdrive/auth-url", m.handleAuthURL(googleDriveID))
	mux.HandleFunc("POST /providers/{provider}/auth-url", m.handleAuthURLPath)

	mux.HandleFunc("GET /accounts", m.handleListAccounts)
	mux.HandleFunc("GET /accounts/{id}", m.handleGetAccount)
	mux.HandleFunc("DELETE /accounts/{id}", m.handleDeleteAccount)
	mux.HandleFunc("GET /accounts/{id}/about", m.handleAccountAbout)
	mux.HandleFunc("GET /accounts/{id}/folders", m.handleListFolders)

	mux.HandleFunc("GET /tasks", m.handleListTasks)
	mux.HandleFunc("POST /tasks", m.handleCreateTask)
	mux.HandleFunc("GET /tasks/{id}", m.handleGetTask)
	mux.HandleFunc("PATCH /tasks/{id}", m.handleUpdateTask)
	mux.HandleFunc("DELETE /tasks/{id}", m.handleDeleteTask)
	mux.HandleFunc("POST /tasks/{id}/action", m.handleTaskAction)
	mux.HandleFunc("GET /tasks/{id}/items", m.handleTaskItems)

	mux.HandleFunc("GET /logs", m.handleListLogs)
}

func checkPerm(w http.ResponseWriter, r *http.Request, perm string) bool {
	id := modulekit.IdentityFrom(r)
	if !id.Can(perm) {
		modulekit.Fail(w, http.StatusForbidden, "permission denied: "+perm)
		return false
	}
	return true
}

func (m *Module) authURLFor(w http.ResponseWriter, r *http.Request, providerID string) {
	if !checkPerm(w, r, permAdmin) {
		return
	}
	var req struct {
		RedirectURI string `json:"redirect_uri"`
	}
	if err := modulekit.DecodeBody(w, r, 4<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	id := modulekit.IdentityFrom(r)
	authURL, state, err := m.startOAuth(providerID, req.RedirectURI, id.User)
	if err != nil {
		switch {
		case errors.Is(err, ErrProviderNotFound):
			modulekit.Fail(w, http.StatusNotFound, "provider not available")
		case errors.Is(err, errProviderNotConfigured):
			modulekit.Fail(w, http.StatusPreconditionFailed, "provider OAuth client is not configured")
		default:
			modulekit.Fail(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]string{"auth_url": authURL, "state": state})
}

func (m *Module) handleAuthURL(providerID string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m.authURLFor(w, r, providerID)
	}
}

func (m *Module) handleAuthURLPath(w http.ResponseWriter, r *http.Request) {
	m.authURLFor(w, r, r.PathValue("provider"))
}

func (m *Module) handleOAuthCallback(providerID string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errParam := q.Get("error"); errParam != "" {
			msg := "O acesso foi negado ou cancelado no provedor."
			renderOAuthPage(w, false, oauthErrorMessage(providerID, msg), msg)
			return
		}
		account, err := m.completeOAuth(r.Context(), providerID, q.Get("code"), q.Get("state"))
		if err != nil {
			msg := "Falha ao conectar a conta."
			if errors.Is(err, ErrInvalidOAuthState) {
				msg = "A sessão de autorização expirou. Tente conectar novamente."
			} else if errors.Is(err, errProviderNotConfigured) {
				msg = "O cliente OAuth do provedor não está configurado."
			}
			m.log.Warn("integrations: oauth callback failed", "provider", providerID, "err", err)
			renderOAuthPage(w, false, oauthErrorMessage(providerID, msg), msg)
			return
		}
		payload := fmt.Sprintf(`{"type":"nas:integration-oauth-success","provider":%q,"accountId":%q}`, providerID, account.ID)
		renderOAuthPage(w, true, payload, "")
	}
}

func oauthErrorMessage(providerID, msg string) string {
	return fmt.Sprintf(`{"type":"nas:integration-oauth-error","provider":%q,"error":%q}`, providerID, msg)
}

func (m *Module) handleProviders(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permRead) {
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"providers": Providers()})
}

func (m *Module) handleConfigGet(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permAdmin) {
		return
	}
	providerID := r.URL.Query().Get("provider")
	if providerID == "" {
		providerID = googleDriveID
	}
	clientID, secretEnc, err := m.store.GetSetting(providerID)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "config lookup failed")
		return
	}
	hasSecret := secretEnc != ""
	configured := clientID != "" && hasSecret
	if !configured {
		if creds, credErr := m.providerCreds(providerID); credErr == nil && creds.ClientID != "" {
			clientID = creds.ClientID
			hasSecret = true
			configured = true
		}
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{
		"provider":          providerID,
		"client_id":         clientID,
		"has_client_secret": hasSecret,
		"configured":        configured,
		"redirect_uri":      "/api/integrations/providers/" + providerID + "/callback",
	})
}

func (m *Module) handleConfigPut(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permAdmin) {
		return
	}
	var req struct {
		Provider     string `json:"provider"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := modulekit.DecodeBody(w, r, 16<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	if req.Provider == "" {
		req.Provider = googleDriveID
	}
	if err := m.setProviderCreds(req.Provider, req.ClientID, req.ClientSecret); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true, "provider": req.Provider})
}

func (m *Module) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permRead) {
		return
	}
	accounts, err := m.store.ListAccounts()
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "listing accounts failed")
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"accounts": accounts})
}

func (m *Module) handleGetAccount(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permRead) {
		return
	}
	account, err := m.store.GetAccount(r.PathValue("id"))
	if err != nil {
		m.writeAccountErr(w, err)
		return
	}
	modulekit.JSON(w, http.StatusOK, account)
}

func (m *Module) writeAccountErr(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrAccountNotFound) {
		modulekit.Fail(w, http.StatusNotFound, "account not found")
		return
	}
	modulekit.Fail(w, http.StatusInternalServerError, err.Error())
}

func (m *Module) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permAdmin) {
		return
	}
	if err := m.deleteAccount(r.Context(), r.PathValue("id")); err != nil {
		m.writeAccountErr(w, err)
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (m *Module) handleAccountAbout(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permRead) {
		return
	}
	account, err := m.store.GetAccount(r.PathValue("id"))
	if err != nil {
		m.writeAccountErr(w, err)
		return
	}
	about, err := m.accountAbout(r.Context(), account)
	if err != nil {
		modulekit.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	modulekit.JSON(w, http.StatusOK, about)
}

func (m *Module) handleListFolders(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permRead) {
		return
	}
	account, err := m.store.GetAccount(r.PathValue("id"))
	if err != nil {
		m.writeAccountErr(w, err)
		return
	}
	folders, err := m.listFolders(r.Context(), account, r.URL.Query().Get("path"))
	if err != nil {
		modulekit.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"path": cleanRemoteSubpath(r.URL.Query().Get("path")), "folders": folders})
}

// ---------- sync tasks ----------

type taskPayload struct {
	Name          string   `json:"name"`
	AccountID     string   `json:"account_id"`
	LocalRoot     string   `json:"local_root"`
	RemoteRoot    string   `json:"remote_root"`
	Direction     string   `json:"direction"`
	Resolution    string   `json:"resolution"`
	DocHandling   string   `json:"doc_handling"`
	Filter        string   `json:"filter"`
	MaxFileSize   int64    `json:"max_file_size"`
	AllowPatterns []string `json:"allow_patterns"`
	DenyPatterns  []string `json:"deny_patterns"`
	Concurrency   int      `json:"concurrency"`
	Debounce      int      `json:"debounce"`
}

func (m *Module) applyTaskPayload(w http.ResponseWriter, p *taskPayload, task *SyncTask, isCreate bool) bool {
	fail := func(msg string) bool {
		modulekit.Fail(w, http.StatusBadRequest, msg)
		return false
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fail("name is required")
	}
	if len(p.Name) > 120 {
		return fail("name is too long")
	}
	account, err := m.store.GetAccount(p.AccountID)
	if err != nil {
		return fail("account not found")
	}
	root, err := m.sync.validateLocalRoot(p.LocalRoot)
	if err != nil {
		return fail(err.Error())
	}
	if p.Direction == "" {
		p.Direction = "bidirectional"
	}
	if !validDirections[p.Direction] {
		return fail("invalid direction")
	}
	if p.Resolution == "" {
		p.Resolution = "keep_both"
	}
	if !validResolutions[p.Resolution] {
		return fail("invalid resolution")
	}
	if p.DocHandling == "" {
		p.DocHandling = "ignore"
	}
	if !validDocHandling[p.DocHandling] {
		return fail("invalid doc_handling")
	}
	if p.Filter == "" {
		p.Filter = "deny"
	}
	if !validFilterPolicy[p.Filter] {
		return fail("invalid filter policy")
	}
	if p.MaxFileSize < 0 {
		return fail("max_file_size must be >= 0")
	}
	if p.Concurrency == 0 {
		p.Concurrency = 3
	}
	if p.Concurrency < 1 || p.Concurrency > 10 {
		return fail("concurrency must be between 1 and 10")
	}
	if p.Debounce == 0 {
		p.Debounce = 5
	}
	if p.Debounce < 2 || p.Debounce > 3600 {
		return fail("debounce must be between 2 and 3600 seconds")
	}
	if p.AllowPatterns == nil {
		p.AllowPatterns = []string{}
	}
	if p.DenyPatterns == nil {
		p.DenyPatterns = []string{}
	}
	task.Name = p.Name
	task.AccountID = account.ID
	task.Provider = account.Provider
	task.LocalRoot = root
	task.RemoteRoot = cleanRemoteRoot(p.RemoteRoot)
	task.Direction = p.Direction
	task.Resolution = p.Resolution
	task.DocHandling = p.DocHandling
	task.FilterPolicy = p.Filter
	task.MaxFileSize = p.MaxFileSize
	task.AllowPatterns = p.AllowPatterns
	task.DenyPatterns = p.DenyPatterns
	task.Concurrency = p.Concurrency
	task.Debounce = p.Debounce
	if isCreate {
		task.Status = "pending"
	}
	return true
}

func (m *Module) handleListTasks(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permRead) {
		return
	}
	tasks, err := m.store.ListTasks()
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "listing tasks failed")
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (m *Module) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permWrite) {
		return
	}
	var p taskPayload
	if err := modulekit.DecodeBody(w, r, 64<<10, &p); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	id, err := randomID()
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "could not create task id")
		return
	}
	task := &SyncTask{ID: id, CreatedAt: nowRFC3339(), UpdatedAt: nowRFC3339()}
	if !m.applyTaskPayload(w, &p, task, true) {
		return
	}
	if err := m.store.UpsertTask(task); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "saving task failed")
		return
	}
	m.store.InsertLog(task.ID, "info", "tarefa criada: "+task.Name)
	modulekit.JSON(w, http.StatusCreated, task)
}

func (m *Module) handleGetTask(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permRead) {
		return
	}
	task, err := m.store.GetTask(r.PathValue("id"))
	if err != nil {
		m.writeTaskErr(w, err)
		return
	}
	modulekit.JSON(w, http.StatusOK, task)
}

func (m *Module) writeTaskErr(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrTaskNotFound) {
		modulekit.Fail(w, http.StatusNotFound, "task not found")
		return
	}
	modulekit.Fail(w, http.StatusInternalServerError, err.Error())
}

func (m *Module) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permWrite) {
		return
	}
	task, err := m.store.GetTask(r.PathValue("id"))
	if err != nil {
		m.writeTaskErr(w, err)
		return
	}
	var p taskPayload
	if err := modulekit.DecodeBody(w, r, 64<<10, &p); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	if !m.applyTaskPayload(w, &p, task, false) {
		return
	}
	task.UpdatedAt = nowRFC3339()
	if err := m.store.UpsertTask(task); err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "saving task failed")
		return
	}
	if task.Status == "running" {
		m.sync.startTask(task)
	}
	modulekit.JSON(w, http.StatusOK, task)
}

func (m *Module) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permWrite) {
		return
	}
	id := r.PathValue("id")
	m.sync.stopTask(id)
	if err := m.store.DeleteTask(id); err != nil {
		m.writeTaskErr(w, err)
		return
	}
	m.store.InsertLog("", "info", "tarefa removida: "+id)
	modulekit.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (m *Module) handleTaskAction(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permWrite) {
		return
	}
	id := r.PathValue("id")
	task, err := m.store.GetTask(id)
	if err != nil {
		m.writeTaskErr(w, err)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := modulekit.DecodeBody(w, r, 4<<10, &req); err != nil {
		modulekit.Fail(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}
	switch req.Action {
	case "start", "resume":
		if _, err := m.sync.validateLocalRoot(task.LocalRoot); err != nil {
			modulekit.Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		task.Status = "running"
		task.UpdatedAt = nowRFC3339()
		if err := m.store.UpsertTask(task); err != nil {
			modulekit.Fail(w, http.StatusInternalServerError, "saving task failed")
			return
		}
		m.sync.startTask(task)
		m.store.InsertLog(task.ID, "info", "tarefa iniciada")
		m.publish(EventTaskStarted, map[string]any{"task_id": task.ID})
	case "pause":
		m.sync.stopTask(task.ID)
		_ = m.store.UpdateTaskStatus(task.ID, "paused", "", "")
		m.store.InsertLog(task.ID, "info", "tarefa pausada")
	case "sync_now", "rescan":
		if task.Status != "running" {
			task.Status = "running"
			task.UpdatedAt = nowRFC3339()
			if err := m.store.UpsertTask(task); err != nil {
				modulekit.Fail(w, http.StatusInternalServerError, "saving task failed")
				return
			}
			m.sync.startTask(task)
		} else {
			m.sync.triggerTask(task.ID)
		}
		m.store.InsertLog(task.ID, "info", "sincronização manual solicitada")
	default:
		modulekit.Fail(w, http.StatusBadRequest, "invalid action")
		return
	}
	updated, err := m.store.GetTask(id)
	if err != nil {
		m.writeTaskErr(w, err)
		return
	}
	modulekit.JSON(w, http.StatusOK, updated)
}

func (m *Module) handleTaskItems(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permRead) {
		return
	}
	id := r.PathValue("id")
	if _, err := m.store.GetTask(id); err != nil {
		m.writeTaskErr(w, err)
		return
	}
	items, err := m.store.ListItems(id)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "listing items failed")
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (m *Module) handleListLogs(w http.ResponseWriter, r *http.Request) {
	if !checkPerm(w, r, permRead) {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	logs, err := m.store.ListLogs(r.URL.Query().Get("task_id"), limit)
	if err != nil {
		modulekit.Fail(w, http.StatusInternalServerError, "listing logs failed")
		return
	}
	modulekit.JSON(w, http.StatusOK, map[string]any{"logs": logs})
}
