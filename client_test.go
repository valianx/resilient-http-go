package resilienthttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSafety(t *testing.T) {
	for _, tc := range []struct {
		method, key    string
		writes, stream bool
		want           int
	}{
		{"POST", "", false, false, 1}, {"POST", "", true, false, 1}, {"POST", "abc", false, false, 1}, {"POST", "abc", true, true, 1}, {"POST", "abc", true, false, 2}, {"PATCH", "abc", true, false, 2}, {"PUT", "", false, false, 2}, {"GET", "", false, false, 2}, {"GET", "", false, true, 1},
	} {
		t.Run(tc.method, func(t *testing.T) {
			var calls atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				if string(b) != "payload" || r.Header.Get("Idempotency-Key") != tc.key {
					t.Error("changed request")
				}
				if calls.Add(1) == 1 {
					w.WriteHeader(503)
				}
			}))
			defer s.Close()
			c, e := New(Options{RetryWrites: tc.writes, Attempts: 3, InitialDelay: time.Millisecond})
			if e != nil {
				t.Fatal(e)
			}
			var body io.Reader = strings.NewReader("payload")
			if tc.stream {
				body = io.NopCloser(body)
			}
			r, _ := http.NewRequest(tc.method, s.URL, body)
			if tc.key != "" {
				r.Header.Set("Idempotency-Key", tc.key)
			}
			res, e := c.Do(r)
			if int(calls.Load()) != tc.want || (tc.want == 1 && e == nil) || (tc.want == 2 && (e != nil || res.Attempts != 2)) {
				t.Fatal(e, calls.Load())
			}
		})
	}
}

type round func(*http.Request) (*http.Response, error)

func (f round) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCancel(t *testing.T) {
	for _, phase := range []string{"before", "during", "retry"} {
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		c, _ := New(Options{Attempts: 3, Transport: round(func(r *http.Request) (*http.Response, error) {
			calls++
			if phase == "during" {
				cancel()
				<-r.Context().Done()
			}
			return nil, io.ErrUnexpectedEOF
		}), Observe: func(e Event) {
			if e.Phase == phase {
				cancel()
			}
		}})
		if phase == "before" {
			cancel()
		}
		r, _ := http.NewRequestWithContext(ctx, "GET", "http://example.test", nil)
		_, err := c.Do(r)
		cancel()
		if !errors.Is(err, context.Canceled) || calls > 1 || phase == "before" && calls != 0 {
			t.Fatal(phase, calls, err)
		}
	}
}

func TestRedactionAndHooks(t *testing.T) {
	var events []Event
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "private-value")
		http.Error(w, "private-value", 503)
	}))
	defer s.Close()
	c, _ := New(Options{Attempts: 2, InitialDelay: time.Millisecond, Observe: func(e Event) { events = append(events, e); panic("ignored") }})
	r, _ := http.NewRequest("GET", s.URL+"/private-value?token=private-value", nil)
	r.Header.Set("Authorization", "private-value")
	_, err := c.Do(r)
	var typed *Error
	if !errors.As(err, &typed) || typed.Status != 503 || typed.Attempt != 2 || len(events) != 6 || events[0].AttemptID == events[3].AttemptID || events[0].RequestID != events[3].RequestID {
		t.Fatal(err, events)
	}
	data, _ := json.Marshal([]any{err, events, err.Error()})
	if strings.Contains(string(data), "private-value") {
		t.Fatal("leak")
	}
}

func TestBounds(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	c, _ := New(Options{Jitter: "none", Attempts: 3})
	for _, h := range []string{"2", now.Add(2 * time.Second).Format(http.TimeFormat)} {
		if d, ok := c.cfg.delay(1, 0, h, now); !ok || d != 2*time.Second {
			t.Fatal(h, d)
		}
	}
	for _, h := range []string{"61", "999999999999999999999", "-1"} {
		if _, ok := c.cfg.delay(1, 0, h, now); ok {
			t.Fatal(h)
		}
	}
	if _, e := New(Options{Attempts: -1}); e == nil {
		t.Fatal("invalid config")
	}
	for _, tc := range []struct {
		status int
		class  string
	}{{200, "too-large"}, {401, "authentication"}, {429, "rate-limit"}, {503, "server"}} {
		c, _ := New(Options{MaxBytes: 1, Attempts: 3, Budget: 50 * time.Millisecond, InitialDelay: time.Second, Jitter: "none", Transport: round(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader("abc"))}, nil
		})})
		r, _ := http.NewRequest("GET", "https://example.test", nil)
		_, e := c.Do(r)
		var typed *Error
		if !errors.As(e, &typed) || typed.Attempt != 1 || typed.Class != tc.class {
			t.Fatal(e)
		}
	}
}
func TestTimeout(t *testing.T) {
	for _, method := range []string{"GET", "POST"} {
		calls := 0
		c, _ := New(Options{Attempts: 2, Timeout: 5 * time.Millisecond, InitialDelay: time.Millisecond, Transport: round(func(r *http.Request) (*http.Response, error) {
			calls++
			<-r.Context().Done()
			return nil, r.Context().Err()
		})})
		r, _ := http.NewRequest(method, "http://example.test", nil)
		_, e := c.Do(r)
		if !errors.Is(e, context.DeadlineExceeded) || method == "POST" && calls != 1 || method == "GET" && calls != 2 {
			t.Fatal(calls, e)
		}
	}
}
