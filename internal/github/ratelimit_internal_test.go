package github

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	userURL = "https://api.github.com/user"
	gqlURL  = "https://api.github.com/graphql"
)

type stubTransport struct {
	respond func(int) *http.Response
	calls   int
}

func (s *stubTransport) RoundTrip(_ *http.Request) (*http.Response, error) {
	s.calls++

	return s.respond(s.calls), nil
}

// headerOf canonicalizes keys the way a parsed response does, which a literal
// http.Header map does not.
func headerOf(pairs map[string]string) http.Header {
	header := http.Header{}
	for key, value := range pairs {
		header.Set(key, value)
	}

	return header
}

func response(status int, header http.Header) *http.Response {
	if header == nil {
		header = http.Header{}
	}

	return &http.Response{
		StatusCode: status,
		Header:     header,
		Body:       http.NoBody,
	}
}

func TestRateLimitTransport(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.September, 2, 3, 6, 0, 0, time.UTC)
	reset := now.Add(11 * time.Minute)

	exhaustedHeader := headerOf(map[string]string{
		headerRemaining: "0",
		headerReset:     strconv.FormatInt(reset.Unix(), 10),
		headerLimit:     "5000",
		headerResource:  "core",
	})

	tests := []struct {
		header    http.Header
		name      string
		status    int
		wantLimit bool
	}{
		{
			name:      "exhausted core quota",
			status:    http.StatusForbidden,
			header:    exhaustedHeader,
			wantLimit: true,
		},
		{
			name:      "secondary limit via Retry-After",
			status:    http.StatusTooManyRequests,
			header:    headerOf(map[string]string{headerRetryAfter: "60"}),
			wantLimit: true,
		},
		{
			name:   "forbidden for permissions, not quota",
			status: http.StatusForbidden,
			header: headerOf(map[string]string{headerRemaining: "4999"}),
		},
		{name: "ordinary success", status: http.StatusOK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			base := &stubTransport{respond: func(int) *http.Response { return response(tc.status, tc.header) }}
			rt := newRateLimitTransport(base)
			rt.now = func() time.Time { return now }

			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, userURL, http.NoBody)
			if err != nil {
				t.Fatalf("building request: %v", err)
			}

			_, err = rt.RoundTrip(req) //nolint:bodyclose // the stub serves http.NoBody

			var limitErr *RateLimitError
			if got := errors.As(err, &limitErr); got != tc.wantLimit {
				t.Fatalf("RoundTrip() rate-limit error = %v (err %v), want %v", got, err, tc.wantLimit)
			}

			if !tc.wantLimit {
				return
			}

			if !limitErr.RetryAt.After(now) {
				t.Errorf("RetryAt = %v, want a time after %v", limitErr.RetryAt, now)
			}

			// A second call must not spend a request to relearn the same window.
			//nolint:bodyclose // the stub serves http.NoBody
			if _, err := rt.RoundTrip(req); !errors.As(err, &limitErr) {
				t.Fatalf("second RoundTrip() error = %v, want the recorded RateLimitError", err)
			}

			if base.calls != 1 {
				t.Errorf("base transport calls = %d, want 1", base.calls)
			}
		})
	}
}

func TestRateLimitTransportRetriesOnceTheWindowResets(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.September, 2, 3, 6, 0, 0, time.UTC)
	reset := now.Add(time.Minute)

	base := &stubTransport{respond: func(calls int) *http.Response {
		if calls == 1 {
			return response(http.StatusForbidden, headerOf(map[string]string{
				headerRemaining: "0",
				headerReset:     strconv.FormatInt(reset.Unix(), 10),
			}))
		}

		return response(http.StatusOK, nil)
	}}

	rt := newRateLimitTransport(base)
	clock := now
	rt.now = func() time.Time { return clock }

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, userURL, http.NoBody)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}

	//nolint:bodyclose // the stub serves http.NoBody
	if _, err := rt.RoundTrip(req); err == nil {
		t.Fatal("RoundTrip() error = nil, want a RateLimitError")
	}

	clock = reset.Add(time.Second)

	resp, err := rt.RoundTrip(req) //nolint:bodyclose // the stub serves http.NoBody
	if err != nil {
		t.Fatalf("RoundTrip() after reset error = %v, want success", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestRateLimitErrorNamesTheResetTime(t *testing.T) {
	t.Parallel()

	limitErr := &RateLimitError{
		Resource: "core",
		Limit:    5000,
		RetryAt:  time.Now().Add(11 * time.Minute),
	}

	for _, want := range []string{"core", "5000", "resets at"} {
		if !strings.Contains(limitErr.Error(), want) {
			t.Errorf("Error() = %q, want it to mention %s", limitErr.Error(), want)
		}
	}
}

// GitHub's pools are separate budgets, not slices of one, so exhausting core
// must not stop a GraphQL query that still has its own allowance.
func TestRateLimitTransportBlocksPerPool(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.September, 2, 4, 0, 0, 0, time.UTC)

	base := &stubTransport{respond: func(calls int) *http.Response {
		if calls == 1 {
			return response(http.StatusForbidden, headerOf(map[string]string{
				headerRemaining: "0",
				headerReset:     strconv.FormatInt(now.Add(time.Hour).Unix(), 10),
				headerResource:  "core",
			}))
		}

		return response(http.StatusOK, nil)
	}}

	rt := newRateLimitTransport(base)
	rt.now = func() time.Time { return now }

	restReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, userURL, http.NoBody)
	if err != nil {
		t.Fatalf("building REST request: %v", err)
	}

	//nolint:bodyclose // the stub serves http.NoBody
	if _, err := rt.RoundTrip(restReq); err == nil {
		t.Fatal("RoundTrip() error = nil, want the core pool exhausted")
	}

	gqlReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, gqlURL, http.NoBody)
	if err != nil {
		t.Fatalf("building GraphQL request: %v", err)
	}

	resp, err := rt.RoundTrip(gqlReq) //nolint:bodyclose // the stub serves http.NoBody
	if err != nil {
		t.Fatalf("GraphQL RoundTrip() error = %v, want it unaffected by the core pool", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("GraphQL status = %d, want 200", resp.StatusCode)
	}

	// The core pool stays blocked; only graphql was free.
	//nolint:bodyclose // the stub serves http.NoBody
	if _, err := rt.RoundTrip(restReq); err == nil {
		t.Error("second REST RoundTrip() error = nil, want the core pool still blocked")
	}
}

var errBoom = errors.New("connection reset")

type spyBody struct {
	readErr error
	closed  bool
}

func (b *spyBody) Read([]byte) (int, error) {
	if b.readErr != nil {
		return 0, b.readErr
	}

	return 0, io.EOF
}

func (b *spyBody) Close() error {
	b.closed = true

	return nil
}

func TestRateLimitTransportDrainsTheRejectedBody(t *testing.T) {
	t.Parallel()

	tests := []struct {
		body       *spyBody
		name       string
		wantClosed bool
		wantReadIn bool
	}{
		{name: "no body", body: nil},
		{name: "readable body is closed", body: &spyBody{}, wantClosed: true},
		{
			name: "read failure joins the limit error", body: &spyBody{readErr: errBoom},
			wantClosed: true, wantReadIn: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			base := &stubTransport{respond: func(int) *http.Response {
				resp := response(http.StatusTooManyRequests, headerOf(map[string]string{headerRetryAfter: "60"}))
				resp.Body = nil
				if tc.body != nil {
					resp.Body = tc.body
				}

				return resp
			}}
			rt := newRateLimitTransport(base)

			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, userURL, http.NoBody)
			if err != nil {
				t.Fatalf("building request: %v", err)
			}

			_, err = rt.RoundTrip(req) //nolint:bodyclose // the transport drains and closes the rejected body

			if _, ok := errors.AsType[*RateLimitError](err); !ok {
				t.Fatalf("RoundTrip() error = %v, want a RateLimitError", err)
			}

			if got := errors.Is(err, errBoom); got != tc.wantReadIn {
				t.Errorf("RoundTrip() error carries the read failure = %v, want %v", got, tc.wantReadIn)
			}

			if tc.body != nil && tc.body.closed != tc.wantClosed {
				t.Errorf("body closed = %v, want %v", tc.body.closed, tc.wantClosed)
			}
		})
	}
}
