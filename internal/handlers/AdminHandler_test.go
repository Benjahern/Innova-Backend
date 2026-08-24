package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"

	"turno-papa/internal/models"
)

func TestValidateCompanyTimes(t *testing.T) {
	e := echo.New()
	tests := []struct {
		name       string
		request    models.CreateCompanyRequest
		wantError  bool
		wantStart  string
		wantEndNil bool
	}{
		{
			name: "accepts a valid schedule",
			request: models.CreateCompanyRequest{
				DefaultStartTime: "08:15",
				DefaultEndTime:   stringPointer("18:45"),
			},
			wantStart: "08:15",
		},
		{
			name: "rejects an end time before start time",
			request: models.CreateCompanyRequest{
				DefaultStartTime: "18:45",
				DefaultEndTime:   stringPointer("08:15"),
			},
			wantError: true,
			wantStart: "18:45",
		},
		{
			name: "accepts an empty optional end time",
			request: models.CreateCompanyRequest{
				DefaultStartTime: "08:00",
				DefaultEndTime:   stringPointer(""),
			},
			wantStart:  "08:00",
			wantEndNil: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			context := e.NewContext(httptest.NewRequest(http.MethodPost, "/", nil), recorder)
			err := validateCompanyTimes(context, &test.request)
			if test.wantError {
				if recorder.Code != http.StatusBadRequest {
					t.Fatalf("expected status %d, got %d", http.StatusBadRequest, recorder.Code)
				}
			} else if err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
			if test.request.DefaultStartTime != test.wantStart {
				t.Fatalf("expected start time %q, got %q", test.wantStart, test.request.DefaultStartTime)
			}
			if test.wantEndNil && test.request.DefaultEndTime != nil {
				t.Fatal("expected an empty end time to be normalized to nil")
			}
		})
	}
}

func stringPointer(value string) *string {
	return &value
}
