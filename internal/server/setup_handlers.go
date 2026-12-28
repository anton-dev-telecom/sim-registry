package server

import (
	"context"
	"net/http"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/config"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// SetupService — интерфейс доменных операций первичной настройки, используемый
// HTTP-обработчиками. Реализацией является auth.Service; в юнит-тестах
// подменяется заглушкой без обращения к БД.
type SetupService interface {
	// SetupRequired сообщает, требуется ли первичная настройка.
	SetupRequired(ctx context.Context) (bool, error)
	// CreateInitialAdmin создаёт первого администратора и завершает настройку.
	CreateInitialAdmin(ctx context.Context, in auth.SetupInput) error
}

var _ SetupService = auth.Service{}

// SetupHandlers содержит HTTP-обработчики маршрутов /api/setup. Колбэки
// onCreated вызываются по порядку только после успешного создания первого
// администратора, до отправки тела ответа.
type SetupHandlers struct {
	service   SetupService
	onCreated []func()
}

// NewSetupHandlers создаёт обработчики первичной настройки с сервисом svc.
// Если svc равен nil, используется auth.Service{}. Необязательный onCreated
// (обычно один) вызывается после успешного CreateInitialAdmin.
func NewSetupHandlers(svc SetupService, onCreated ...func()) *SetupHandlers {
	if svc == nil {
		svc = auth.Service{}
	}
	return &SetupHandlers{service: svc, onCreated: onCreated}
}

// setupRequest — тело запроса POST /api/setup.
type setupRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// setupStatusResponse — ответ GET /api/setup. Поле PasswordMin опускается,
// когда настройка не требуется, поэтому обычный режим возвращает ровно
// {"required":false}.
type setupStatusResponse struct {
	Required    bool `json:"required"`
	PasswordMin int  `json:"password_min,omitempty"`
}

// setupCreateResponse — ответ POST /api/setup: {"success":true}.
type setupCreateResponse struct {
	Success bool `json:"success"`
}

// normalSetupStatus обрабатывает GET /api/setup в обычном режиме и всегда
// возвращает {"required":false} без запроса к БД.
func normalSetupStatus(w http.ResponseWriter, _ *http.Request) error {
	return httpapi.WriteJSON(w, http.StatusOK, setupStatusResponse{Required: false})
}

// Status обрабатывает GET /api/setup через SetupRequired: при true добавляет
// password_min из PASS_MIN (по умолчанию 12), при false возвращает только
// {"required":false}.
func (h *SetupHandlers) Status(w http.ResponseWriter, r *http.Request) error {
	required, err := h.service.SetupRequired(r.Context())
	if err != nil {
		return err
	}
	res := setupStatusResponse{Required: required}
	if required {
		res.PasswordMin = config.Num("PASS_MIN", 12)
	}
	return httpapi.WriteJSON(w, http.StatusOK, res)
}

// Create обрабатывает POST /api/setup: разбирает JSON {"login","password"},
// вызывает CreateInitialAdmin с IP клиента и возвращает {"success":true}.
// После успешного создания вызывает настроенные колбэки onCreated. При ошибке
// сервиса (в том числе 400/409) колбэки не вызываются, а ошибка возвращается
// для маппинга httpapi.Adapter и core.MapError.
func (h *SetupHandlers) Create(w http.ResponseWriter, r *http.Request) error {
	var req setupRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := h.service.CreateInitialAdmin(r.Context(), auth.SetupInput{
		Login:    req.Login,
		Password: req.Password,
		IP:       clientIP(r),
	}); err != nil {
		return err
	}
	for _, fn := range h.onCreated {
		if fn != nil {
			fn()
		}
	}
	return httpapi.WriteJSON(w, http.StatusOK, setupCreateResponse{Success: true})
}
