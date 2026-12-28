package server

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// TestSelectRootHandlerSetupRequired проверяет, что при SetupRequired=true
// выбирается изолированный режим первичной настройки без проверки активного
// администратора.
func TestSelectRootHandlerSetupRequired(t *testing.T) {
	t.Setenv("PASS_MIN", "14")
	t.Setenv("PUBLIC_URL", "")
	useStubDB(t, &stubDBConfig{})

	svc := stubSetupService{
		setupRequiredFn: func(context.Context) (bool, error) { return true, nil },
	}
	h, err := selectRootHandler(context.Background(), testAssets(), svc, func(context.Context) (bool, error) {
		t.Fatal("active admin checker must not be called when setup is required")
		return false, nil
	})
	if err != nil {
		t.Fatalf("selectRootHandler error: %v", err)
	}
	if h == nil {
		t.Fatal("selectRootHandler returned nil handler")
	}

	st := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/api/setup", "", nil))
	if st.Code != http.StatusOK || st.Body.String() != "{\"required\":true,\"password_min\":14}\n" {
		t.Fatalf("GET /api/setup: status=%d body=%q", st.Code, st.Body.String())
	}
	if rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/", "", nil)); rec.Code != http.StatusOK {
		t.Fatalf("GET / in setup mode: status=%d, want 200", rec.Code)
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/me"},
		{http.MethodPost, "/api/login"},
		{http.MethodGet, "/api/values"},
		{http.MethodGet, "/metrics"},
		{http.MethodGet, "/openapi.yaml"},
		{http.MethodGet, "/healthz"},
	} {
		rec := doSetupRequest(h, setupHTTPRequest(tc.method, tc.path, "", map[string]string{"X-Registry": "sim"}))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s in setup mode: status=%d, want 404", tc.method, tc.path, rec.Code)
		}
	}
}

// TestSelectRootHandlerNormalWithActiveAdmin проверяет выбор обычного Handler,
// когда настройка не требуется и есть включённый администратор.
func TestSelectRootHandlerNormalWithActiveAdmin(t *testing.T) {
	useStubDB(t, &stubDBConfig{})
	svc := stubSetupService{
		setupRequiredFn: func(context.Context) (bool, error) { return false, nil },
	}
	var adminChecks int
	h, err := selectRootHandler(context.Background(), testAssets(), svc, func(context.Context) (bool, error) {
		adminChecks++
		return true, nil
	})
	if err != nil {
		t.Fatalf("selectRootHandler error: %v", err)
	}
	if adminChecks != 1 {
		t.Fatalf("active admin checks = %d, want 1", adminChecks)
	}

	st := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/api/setup", "", nil))
	if st.Code != http.StatusOK || st.Body.String() != "{\"required\":false}\n" {
		t.Fatalf("normal GET /api/setup: status=%d body=%q", st.Code, st.Body.String())
	}
	if rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/healthz", "", nil)); rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("GET /healthz: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/openapi.yaml", "", nil)); rec.Code != http.StatusOK {
		t.Fatalf("GET /openapi.yaml: status=%d, want 200", rec.Code)
	}
	if rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/api/me", "", nil)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/me without session: status=%d, want 401", rec.Code)
	}
	assertPlainError(t,
		doSetupRequest(h, setupHTTPRequest(http.MethodPost, "/api/setup", `{}`, map[string]string{"X-Registry": "sim"})),
		http.StatusMethodNotAllowed, "Method Not Allowed\n")
}

// TestSelectRootHandlerNoActiveAdmin проверяет ошибку при отсутствии активного
// администратора и проброс ошибки проверки (включая проверку через БД по умолчанию).
func TestSelectRootHandlerNoActiveAdmin(t *testing.T) {
	t.Run("explicit checker returns false", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{})
		svc := stubSetupService{
			setupRequiredFn: func(context.Context) (bool, error) { return false, nil },
		}
		h, err := selectRootHandler(context.Background(), testAssets(), svc, func(context.Context) (bool, error) {
			return false, nil
		})
		if h != nil {
			t.Fatal("expected nil handler when no active admin")
		}
		if err == nil || err.Error() != "Нет активного администратора" {
			t.Fatalf("error = %v, want «Нет активного администратора»", err)
		}
		if strings.Contains(err.Error(), "init") {
			t.Fatalf("error %q must not reference init", err)
		}
	})

	t.Run("default DB checker returns false", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{queryRows: [][]driver.Value{{false}}})
		svc := stubSetupService{
			setupRequiredFn: func(context.Context) (bool, error) { return false, nil },
		}
		h, err := selectRootHandler(context.Background(), testAssets(), svc, nil)
		if h != nil || err == nil || err.Error() != "Нет активного администратора" {
			t.Fatalf("handler=%v error=%v, want nil and «Нет активного администратора»", h, err)
		}
	})

	t.Run("default DB checker returns true", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{queryRows: [][]driver.Value{{true}}})
		svc := stubSetupService{
			setupRequiredFn: func(context.Context) (bool, error) { return false, nil },
		}
		h, err := selectRootHandler(context.Background(), testAssets(), svc, nil)
		if err != nil || h == nil {
			t.Fatalf("handler=%v error=%v, want normal handler", h, err)
		}
	})

	t.Run("checker error propagated", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{})
		sentinel := errors.New("staff query failed")
		svc := stubSetupService{
			setupRequiredFn: func(context.Context) (bool, error) { return false, nil },
		}
		h, err := selectRootHandler(context.Background(), testAssets(), svc, func(context.Context) (bool, error) {
			return false, sentinel
		})
		if h != nil || !errors.Is(err, sentinel) {
			t.Fatalf("handler=%v error=%v, want nil and %v", h, err, sentinel)
		}
	})
}

// TestSelectRootHandlerSetupRequiredError проверяет проброс ошибки SetupRequired
// без запуска режима настройки и без проверки администратора.
func TestSelectRootHandlerSetupRequiredError(t *testing.T) {
	sentinel := errors.New("setup_required failed")
	svc := stubSetupService{
		setupRequiredFn: func(context.Context) (bool, error) { return false, sentinel },
	}
	h, err := selectRootHandler(context.Background(), testAssets(), svc, func(context.Context) (bool, error) {
		t.Fatal("active admin checker must not be called when SetupRequired fails")
		return false, nil
	})
	if h != nil || !errors.Is(err, sentinel) {
		t.Fatalf("handler=%v error=%v, want nil and %v", h, err, sentinel)
	}
}

// TestSelectRootHandlerSwitchAfterSetup проверяет переключение корневого
// обработчика, возвращённого selectRootHandler, на обычный режим после
// успешного POST /api/setup без перезапуска сервера.
func TestSelectRootHandlerSwitchAfterSetup(t *testing.T) {
	t.Setenv("PASS_MIN", "12")
	t.Setenv("PUBLIC_URL", "")
	useStubDB(t, &stubDBConfig{})

	statusCalls := 0
	createCalls := 0
	svc := stubSetupService{
		setupRequiredFn: func(context.Context) (bool, error) {
			statusCalls++
			return true, nil
		},
		createInitialAdminFn: func(_ context.Context, _ auth.SetupInput) error {
			createCalls++
			return nil
		},
	}
	h, err := selectRootHandler(context.Background(), testAssets(), svc, func(context.Context) (bool, error) {
		t.Fatal("active admin checker must not be called in setup mode")
		return false, nil
	})
	if err != nil {
		t.Fatalf("selectRootHandler error: %v", err)
	}

	if rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/api/setup", "", nil)); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"required":true`) {
		t.Fatalf("before setup GET /api/setup: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/api/me", "", nil)); rec.Code != http.StatusNotFound {
		t.Fatalf("before setup GET /api/me: status=%d, want 404", rec.Code)
	}
	callsBeforePost := statusCalls

	post := doSetupRequest(h, setupHTTPRequest(http.MethodPost, "/api/setup", `{"login":"root","password":"password-12345"}`, map[string]string{"X-Registry": "sim"}))
	if post.Code != http.StatusOK || post.Body.String() != "{\"success\":true}\n" {
		t.Fatalf("POST /api/setup: status=%d body=%q", post.Code, post.Body.String())
	}
	if createCalls != 1 {
		t.Fatalf("CreateInitialAdmin calls = %d, want 1", createCalls)
	}

	// После переключения работает обычный Handler: GET /api/setup отдаёт
	// {"required":false} без обращения к SetupService.
	st := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/api/setup", "", nil))
	if st.Code != http.StatusOK || st.Body.String() != "{\"required\":false}\n" {
		t.Fatalf("after switch GET /api/setup: status=%d body=%q", st.Code, st.Body.String())
	}
	if statusCalls != callsBeforePost {
		t.Fatalf("SetupRequired called after switch: %d -> %d", callsBeforePost, statusCalls)
	}
	assertPlainError(t,
		doSetupRequest(h, setupHTTPRequest(http.MethodPost, "/api/setup", `{"login":"other","password":"password-12345"}`, map[string]string{"X-Registry": "sim"})),
		http.StatusMethodNotAllowed, "Method Not Allowed\n")
	if createCalls != 1 {
		t.Fatalf("CreateInitialAdmin called again after switch: %d", createCalls)
	}
	if rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/openapi.yaml", "", nil)); rec.Code != http.StatusOK {
		t.Fatalf("after switch GET /openapi.yaml: status=%d, want 200", rec.Code)
	}
	if rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/api/me", "", nil)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("after switch GET /api/me: status=%d, want 401", rec.Code)
	}
	if rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/healthz", "", nil)); rec.Code != http.StatusOK {
		t.Fatalf("after switch GET /healthz: status=%d, want 200", rec.Code)
	}
}

// TestServeStartupFailurePanic проверяет, что ошибка выбора режима при старте
// завершает запуск через core.Check (паника с исходной ошибкой).
func TestServeStartupFailurePanic(t *testing.T) {
	useStubDB(t, &stubDBConfig{})
	_, selErr := selectRootHandler(context.Background(), testAssets(), stubSetupService{
		setupRequiredFn: func(context.Context) (bool, error) { return false, nil },
	}, func(context.Context) (bool, error) { return false, nil })
	if selErr == nil {
		t.Fatal("expected selection error")
	}
	defer func() {
		if r := recover(); r != selErr {
			t.Fatalf("recovered = %v, want %v", r, selErr)
		}
	}()
	core.Check(selErr)
}
