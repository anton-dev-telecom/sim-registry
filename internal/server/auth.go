package server

import (
	"context"
	"net/http"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// AuthService — интерфейс доменных операций аутентификации и администрирования,
// используемый HTTP-обработчиками. Реализацией по умолчанию является auth.Service;
// в юнит-тестах подменяется заглушкой без обращения к БД.
type AuthService interface {
	// Login проверяет учётные данные и создаёт сеанс либо запрашивает TOTP-код.
	Login(ctx context.Context, in auth.LoginInput) (auth.LoginResult, error)
	// Logout завершает сеанс с указанным хешем токена.
	Logout(ctx context.Context, actor core.Actor, token string) error
	// ChangePassword изменяет локальный пароль текущего пользователя.
	ChangePassword(ctx context.Context, actor core.Actor, token string, in auth.PasswordInput) error
	// UpdateOTP включает или отключает двухфакторную аутентификацию.
	UpdateOTP(ctx context.Context, actor core.Actor, token string, in auth.OTPInput) error
	// AdminOverview возвращает пользователей, роли и активные сеансы.
	AdminOverview(ctx context.Context, actor core.Actor, token string) (auth.AdminOverview, error)
	// SaveRole создаёт или обновляет роль.
	SaveRole(ctx context.Context, actor core.Actor, in auth.RoleInput) error
	// SaveUser создаёт или обновляет учётную запись сотрудника.
	SaveUser(ctx context.Context, actor core.Actor, in auth.UserInput) error
	// RevokeSession завершает сеанс по идентификатору из административного списка.
	RevokeSession(ctx context.Context, actor core.Actor, sessionID string) error
}

// AuthHandlers содержит HTTP-обработчики маршрутов аутентификации и
// администрирования пользователей, ролей и сеансов.
type AuthHandlers struct {
	service AuthService
}

// NewAuthHandlers создаёт обработчики auth с сервисом svc.
// Если svc равен nil, используется auth.Service{}.
func NewAuthHandlers(svc AuthService) *AuthHandlers {
	if svc == nil {
		svc = auth.Service{}
	}
	return &AuthHandlers{service: svc}
}

// loginRequest — тело запроса POST /api/login.
type loginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

// loginResponse — ответ POST /api/login: {"success":true} либо {"challenge":true}.
type loginResponse struct {
	Success   bool `json:"success,omitempty"`
	Challenge bool `json:"challenge,omitempty"`
}

// passwordRequest — тело запроса POST /api/password.
type passwordRequest struct {
	Current  string `json:"current"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

// otpRequest — тело запроса POST /api/otp.
type otpRequest struct {
	Code     string `json:"code"`
	Secret   string `json:"secret"`
	Password string `json:"password"`
}

// roleRequest — тело запроса PUT /api/roles.
type roleRequest struct {
	Name     string   `json:"name"`
	Rights   []string `json:"rights"`
	Existing bool     `json:"existing"`
}

// userRequest — тело запроса PUT /api/users.
type userRequest struct {
	Login     string `json:"login"`
	Password  string `json:"password"`
	Role      string `json:"role"`
	Dept      string `json:"dept"`
	Enabled   bool   `json:"enabled"`
	Directory bool   `json:"directory"`
	Reset     bool   `json:"reset"`
	Existing  bool   `json:"existing"`
}

// sessionRequest — тело запроса DELETE /api/sessions.
type sessionRequest struct {
	ID string `json:"id"`
}

// Login обрабатывает POST /api/login: разбирает JSON, вызывает сервис входа,
// при challenge возвращает {"challenge": true} без cookie, иначе устанавливает
// HttpOnly SameSite=Strict cookie sim_session на Path=/ без MaxAge/Expires и возвращает
// {"success": true}.
func (h *AuthHandlers) Login(w http.ResponseWriter, r *http.Request) error {
	var req loginRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	res, err := h.service.Login(r.Context(), auth.LoginInput{
		Login:    req.Login,
		Password: req.Password,
		Code:     req.Code,
		IP:       clientIP(r),
	})
	if err != nil {
		return err
	}
	if res.Challenge {
		return httpapi.WriteJSON(w, http.StatusOK, loginResponse{Challenge: true})
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    res.Token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	return httpapi.WriteJSON(w, http.StatusOK, loginResponse{Success: true})
}

// Me обрабатывает GET /api/me и возвращает JSON актора из контекста запроса.
func (h *AuthHandlers) Me(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, actor)
}

// Logout обрабатывает POST /api/logout: удаляет текущий сеанс через сервис,
// очищает cookie sim_session (MaxAge=-1, Path=/, HttpOnly) и возвращает {}.
func (h *AuthHandlers) Logout(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := h.service.Logout(r.Context(), actor, sessionToken(r)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		MaxAge:   -1,
		Path:     "/",
		HttpOnly: true,
	})
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// ChangePassword обрабатывает POST /api/password: разбирает JSON и вызывает
// смену пароля текущего пользователя, возвращая {} при успехе.
func (h *AuthHandlers) ChangePassword(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	var req passwordRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := h.service.ChangePassword(r.Context(), actor, sessionToken(r), auth.PasswordInput{
		Current:  req.Current,
		Password: req.Password,
		Code:     req.Code,
	}); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// UpdateOTP обрабатывает POST /api/otp: разбирает JSON и включает или отключает
// двухфакторную аутентификацию текущего пользователя, возвращая {} при успехе.
func (h *AuthHandlers) UpdateOTP(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	var req otpRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := h.service.UpdateOTP(r.Context(), actor, sessionToken(r), auth.OTPInput{
		Code:     req.Code,
		Secret:   req.Secret,
		Password: req.Password,
	}); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// Admin обрабатывает GET /api/admin: проверяет глобальное право "users" и
// возвращает пользователей, роли, активные сеансы и статус LDAP.
func (h *AuthHandlers) Admin(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := auth.RequireGlobal(actor, "users"); err != nil {
		return err
	}
	out, err := h.service.AdminOverview(r.Context(), actor, sessionToken(r))
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, out)
}

// SaveUser обрабатывает PUT /api/users: проверяет глобальное право "users",
// разбирает JSON и создаёт или обновляет учётную запись, возвращая {} при успехе.
func (h *AuthHandlers) SaveUser(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := auth.RequireGlobal(actor, "users"); err != nil {
		return err
	}
	var req userRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := h.service.SaveUser(r.Context(), actor, auth.UserInput{
		Login:     req.Login,
		Password:  req.Password,
		Role:      req.Role,
		Dept:      req.Dept,
		Enabled:   req.Enabled,
		Directory: req.Directory,
		Reset:     req.Reset,
		Existing:  req.Existing,
	}); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// SaveRole обрабатывает PUT /api/roles: проверяет глобальное право "users",
// разбирает JSON и создаёт или обновляет роль, возвращая {} при успехе.
func (h *AuthHandlers) SaveRole(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := auth.RequireGlobal(actor, "users"); err != nil {
		return err
	}
	var req roleRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := h.service.SaveRole(r.Context(), actor, auth.RoleInput{
		Name:     req.Name,
		Rights:   req.Rights,
		Existing: req.Existing,
	}); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// RevokeSession обрабатывает DELETE /api/sessions: проверяет глобальное право
// "users", разбирает JSON с идентификатором сеанса и завершает его, возвращая {}.
func (h *AuthHandlers) RevokeSession(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := auth.RequireGlobal(actor, "users"); err != nil {
		return err
	}
	var req sessionRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := h.service.RevokeSession(r.Context(), actor, req.ID); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// requestActor извлекает актора, сохранённого middleware requireAuth в контексте,
// и проставляет клиентский IP из контекста запроса. При отсутствии актора
// возвращает ошибку 401 «Сеанс завершён».
func requestActor(r *http.Request) (core.Actor, error) {
	actor, ok := actorFromContext(r.Context())
	if !ok {
		return core.Actor{}, core.Problem{Code: http.StatusUnauthorized, Msg: "Сеанс завершён"}
	}
	actor.IP = clientIP(r)
	return actor, nil
}
