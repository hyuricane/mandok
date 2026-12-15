package dashboard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"inovasiriset.co.id/docker/manager/conf"
	"inovasiriset.co.id/docker/manager/web/middlewares"
)

func newTestServer() *echo.Echo {
	app := echo.New()
	app.Pre(middleware.RemoveTrailingSlash())
	RouteDashboard(app.Group(""))
	return app
}

func makeAuthCookie(t *testing.T) *http.Cookie {
	t.Helper()
	token, err := middlewares.JwtGenerateToken(conf.AppConfig.APIUsername, time.Hour)
	if err != nil {
		t.Fatalf("failed to generate jwt token: %v", err)
	}
	return &http.Cookie{
		Name:  "token",
		Value: token,
	}
}

func TestDashboardRoutes(t *testing.T) {
	app := newTestServer()

	t.Run("unauthenticated root redirects to /login", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)

		if rec.Code != http.StatusFound {
			t.Fatalf("expected status 302, got %d", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/login" {
			t.Fatalf("expected redirect to /login, got %q", loc)
		}
	})

	t.Run("login page renders alpine-ajax form at /login", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/login", nil)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `action="/login"`) {
			t.Fatalf("expected login form action '/login', got body: %s", body)
		}
		if !strings.Contains(body, "alpine-ajax") {
			t.Fatalf("expected alpine-ajax script in login page")
		}
		if strings.Contains(body, "/ax") || strings.Contains(body, "/hx") {
			t.Fatalf("found unexpected /ax or /hx reference in login page")
		}
	})

	t.Run("removed /ax and /hx routes return 404", func(t *testing.T) {
		for _, path := range []string{"/ax", "/ax/login", "/hx", "/hx/login"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Errorf("expected 404 for %s, got %d", path, rec.Code)
			}
		}
	})

	t.Run("authenticated root renders alpine-ajax dashboard", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(makeAuthCookie(t))
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `href="/project-new"`) {
			t.Fatalf("expected link to /project-new in dashboard")
		}
		if !strings.Contains(body, `href="/logout"`) {
			t.Fatalf("expected link to /logout in dashboard")
		}
		if !strings.Contains(body, "<!doctype html>") && !strings.Contains(body, "<!DOCTYPE html>") {
			t.Fatalf("expected full html layout when X-Alpine-Request is not set")
		}
		if strings.Contains(body, "/ax") || strings.Contains(body, "/hx") {
			t.Fatalf("found unexpected /ax or /hx reference in dashboard")
		}
	})

	t.Run("alpine ajax partial request omits full layout", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Alpine-Request", "true")
		req.AddCookie(makeAuthCookie(t))
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(strings.ToLower(body), "<!doctype html>") {
			t.Fatalf("expected partial response without doctype for X-Alpine-Request")
		}
		if !strings.Contains(body, `id="page"`) {
			t.Fatalf("expected #page element in partial response")
		}
	})

	t.Run("logout redirects to /", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/logout", nil)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)

		if rec.Code != http.StatusFound {
			t.Fatalf("expected status 302, got %d", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/" {
			t.Fatalf("expected redirect to /, got %q", loc)
		}
	})

	t.Run("project-new renders form posting to /project-new", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/project-new", nil)
		req.AddCookie(makeAuthCookie(t))
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `action="/project-new"`) {
			t.Fatalf("expected form action /project-new, got: %s", body)
		}
	})
}
