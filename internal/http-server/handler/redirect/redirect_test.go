package redirect_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi"
	"github.com/stretchr/testify/require"

	"urlShortener/internal/http-server/handler/redirect"
	"urlShortener/internal/http-server/handler/redirect/mocks"
	"urlShortener/internal/lib/logger/handler/slogdiscard"
	"urlShortener/internal/storage"
)

func TestRedirectHandlerSuccess(t *testing.T) {
	const targetURL = "https://example.com/"

	cases := []struct {
		name         string
		path         string
		alias        string
		targetURL    string
		wantLocation string
	}{
		{
			name:      "Plain alias",
			path:      "/test_alias",
			alias:     "test_alias",
			targetURL: targetURL,
		},
		{
			name:      "Request query is ignored",
			path:      "/test_alias?source=bruno",
			alias:     "test_alias",
			targetURL: targetURL,
		},
		{
			name:      "Alias with a hyphen and digits",
			path:      "/go-123",
			alias:     "go-123",
			targetURL: targetURL,
		},
		{
			name:      "Alias case is preserved",
			path:      "/ReadMe",
			alias:     "ReadMe",
			targetURL: targetURL,
		},
		{
			name:      "Target query is preserved",
			path:      "/query",
			alias:     "query",
			targetURL: "https://example.com/search?q=go&lang=en",
		},
		{
			name:      "Target fragment is preserved",
			path:      "/section",
			alias:     "section",
			targetURL: "https://example.com/docs#example",
		},
		{
			name:      "Escaped target is not double encoded",
			path:      "/escaped",
			alias:     "escaped",
			targetURL: "https://example.com/go%20guide",
		},
		{
			name:         "Unicode target is encoded",
			path:         "/unicode",
			alias:        "unicode",
			targetURL:    "https://example.com/café",
			wantLocation: "https://example.com/caf%c3%a9",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			urlGetterMock := mocks.NewURLGetter(t)
			urlGetterMock.On("GetURL", tc.alias).Return(tc.targetURL, nil).Once()

			r := chi.NewRouter()
			r.Get("/{alias}", redirect.New(slogdiscard.NewDiscardLogger(), urlGetterMock))

			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			wantLocation := tc.wantLocation
			if wantLocation == "" {
				wantLocation = tc.targetURL
			}
			require.Equal(t, http.StatusFound, rec.Code)
			require.Equal(t, wantLocation, rec.Header().Get("Location"))
		})
	}
}

func TestRedirectHandlerStorageErrors(t *testing.T) {
	const alias = "test_alias"

	cases := []struct {
		name      string
		mockError error
		wantBody  string
	}{
		{
			name:      "Alias not found",
			mockError: storage.ErrURLNotFound,
			wantBody:  `{"status":"Error","error":"not found"}`,
		},
		{
			name:      "Wrapped alias not found",
			mockError: fmt.Errorf("lookup failed: %w", storage.ErrURLNotFound),
			wantBody:  `{"status":"Error","error":"not found"}`,
		},
		{
			name:      "Storage error",
			mockError: errors.New("storage unavailable"),
			wantBody:  `{"status":"Error","error":"iternal error"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			urlGetterMock := mocks.NewURLGetter(t)
			urlGetterMock.On("GetURL", alias).Return("", tc.mockError).Once()

			r := chi.NewRouter()
			r.Get("/{alias}", redirect.New(slogdiscard.NewDiscardLogger(), urlGetterMock))

			req := httptest.NewRequest(http.MethodGet, "/"+alias, nil)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			require.Equal(t, http.StatusOK, rec.Code)
			require.Empty(t, rec.Header().Get("Location"))
			require.JSONEq(t, tc.wantBody, rec.Body.String())
		})
	}
}

func TestRedirectHandlerEmptyAlias(t *testing.T) {
	urlGetterMock := mocks.NewURLGetter(t)
	handler := redirect.New(slogdiscard.NewDiscardLogger(), urlGetterMock)

	// The production route does not match an empty alias, so call the handler directly.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Header().Get("Location"))
	require.JSONEq(t, `{"status":"Error","error":"invalid request"}`, rec.Body.String())
	urlGetterMock.AssertNumberOfCalls(t, "GetURL", 0)
}

func TestRedirectRouteRejectsRequests(t *testing.T) {
	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{
			name:       "Root does not match",
			method:     http.MethodGet,
			path:       "/",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "Nested path does not match",
			method:     http.MethodGet,
			path:       "/test_alias/extra",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "POST is not allowed",
			method:     http.MethodPost,
			path:       "/test_alias",
			wantStatus: http.StatusMethodNotAllowed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			urlGetterMock := mocks.NewURLGetter(t)
			r := chi.NewRouter()
			r.Get("/{alias}", redirect.New(slogdiscard.NewDiscardLogger(), urlGetterMock))

			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			require.Equal(t, tc.wantStatus, rec.Code)
			require.Empty(t, rec.Header().Get("Location"))
			urlGetterMock.AssertNumberOfCalls(t, "GetURL", 0)
		})
	}
}
