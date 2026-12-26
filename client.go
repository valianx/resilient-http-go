// Package resilienthttp executes bounded HTTP requests with conservative retries.
package resilienthttp

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Options is copied by New. Callbacks and Transport must be concurrency-safe.
type Options struct {
	Transport                             http.RoundTripper
	Attempts                              int
	Timeout, Budget                       time.Duration
	MaxBytes                              int64
	InitialDelay, MaxDelay, MaxRetryAfter time.Duration
	Backoff, Jitter                       string
	Statuses                              []int
	// RetryWrites enables POST and PATCH only with a single Idempotency-Key.
	RetryWrites bool
	// Allow can veto a retry, never override safety gates.
	Allow   func(Event) bool
	Observe func(Event)
}
type Client struct{ cfg Options }
type Response struct {
	Status    int
	Header    http.Header
	Body      []byte
	Attempts  int
	RequestID string
}

// Event deliberately excludes URLs, headers, bodies and underlying error text.
type Event struct {
	Phase, RequestID, AttemptID, Class string
	Attempt, Status                    int
	Delay, Elapsed                     time.Duration
}
type Error struct {
	Event
	Kind  string
	cause error
}

func (e *Error) Error() string {
	return fmt.Sprintf("http %s: %s (status=%d attempts=%d)", e.Kind, e.Class, e.Status, e.Attempt)
}
func (e *Error) Unwrap() error { return e.cause }

func New(o Options) (*Client, error) {
	if o.Attempts == 0 {
		o.Attempts = 1
	}
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	if o.Budget == 0 {
		o.Budget = 30 * time.Second
	}
	if o.MaxBytes == 0 {
		o.MaxBytes = 1 << 20
	}
	if o.InitialDelay == 0 {
		o.InitialDelay = time.Second
	}
	if o.MaxDelay == 0 {
		o.MaxDelay = 30 * time.Second
	}
	if o.MaxRetryAfter == 0 {
		o.MaxRetryAfter = time.Minute
	}
	if o.Backoff == "" {
		o.Backoff = "exponential"
	}
	if o.Jitter == "" {
		o.Jitter = "full"
	}
	if o.Attempts < 1 || o.Attempts > 100 || o.Timeout < 0 || o.Budget < 0 || o.MaxBytes < 1 || o.MaxBytes > 1<<30 || o.InitialDelay < 0 || o.InitialDelay > o.MaxDelay || o.MaxDelay > 24*time.Hour || o.MaxRetryAfter < 0 || o.MaxRetryAfter > 24*time.Hour || !slices.Contains([]string{"linear", "constant", "exponential"}, o.Backoff) || !slices.Contains([]string{"full", "equal", "decorrelated", "none"}, o.Jitter) {
		return nil, errors.New("invalid retry options")
	}
	if o.Transport == nil {
		o.Transport = http.DefaultTransport
	}
	if o.Statuses == nil {
		o.Statuses = []int{408, 429, 500, 502, 503, 504}
	}
	o.Statuses = slices.Clone(o.Statuses)
	for _, s := range o.Statuses {
		if s < 400 || s > 599 {
			return nil, errors.New("invalid retry status")
		}
	}
	return &Client{o}, nil
}

func observe(fn func(Event), e Event) {
	if fn == nil {
		return
	}
	defer func() { _ = recover() }()
	fn(e)
}
func allowed(fn func(Event) bool, e Event) (ok bool) {
	if fn == nil {
		return true
	}
	defer func() { _ = recover() }()
	return fn(e)
}

func replayable(r *http.Request, writes bool) bool {
	if r.Body != nil && r.Body != http.NoBody && r.GetBody == nil {
		return false
	}
	switch r.Method {
	case "GET", "HEAD", "OPTIONS", "DELETE", "PUT", "":
		return true
	case "POST", "PATCH":
		var keys []string
		for name, values := range r.Header {
			if strings.EqualFold(name, "Idempotency-Key") {
				keys = append(keys, values...)
			}
			if strings.EqualFold(name, "X-Idempotency-Key") {
				return false
			}
		}
		return writes && len(keys) == 1 && strings.TrimSpace(keys[0]) != "" && !strings.ContainsAny(keys[0], ",\r\n")
	}
	return false
}

// Do takes ownership of req.Body. It buffers the response, never follows redirects
// and returns a sanitized *Error for every non-2xx response.
func (c *Client) Do(req *http.Request) (*Response, error) {
	if c == nil || c.cfg.Attempts == 0 {
		return nil, &Error{Kind: "setup", Event: Event{Phase: "failure", Class: "invalid"}}
	}
	o := c.cfg
	start := time.Now()
	ev := Event{RequestID: rand.Text()}
	fail := func(kind, class string, cause error) (*Response, error) {
		ev.Phase = "failure"
		ev.Class = class
		ev.Elapsed = time.Since(start)
		observe(o.Observe, ev)
		return nil, &Error{ev, kind, cause}
	}
	if req == nil {
		return fail("setup", "invalid", nil)
	}
	pending := req.Body
	defer func() {
		if pending != nil {
			pending.Close()
		}
	}()
	if req.URL == nil || req.URL.Host == "" || req.URL.User != nil || (req.URL.Scheme != "https" && req.URL.Scheme != "http") || req.RequestURI != "" {
		return fail("setup", "invalid", nil)
	}
	ctx, cancel := context.WithTimeout(req.Context(), o.Budget)
	defer cancel()
	req = req.Clone(ctx)
	safe := replayable(req, o.RetryWrites)
	var previous time.Duration
	for n := 1; n <= o.Attempts; n++ {
		if err := ctx.Err(); err != nil {
			return fail("network", classify(0, err), err)
		}
		ev = Event{Phase: "request", RequestID: ev.RequestID, AttemptID: rand.Text(), Attempt: n}
		r := req.Clone(ctx)
		if n > 1 && req.Body != nil && req.Body != http.NoBody {
			body, err := req.GetBody()
			if err != nil || body == nil {
				return fail("setup", "body", nil)
			}
			r.Body = body
		}
		pending = r.Body
		observe(o.Observe, ev)
		if err := ctx.Err(); err != nil {
			return fail("network", classify(0, err), err)
		}
		pending = nil
		res, status, after, err := c.attempt(r)
		ev.Elapsed = time.Since(start)
		ev.Status = status
		ev.Phase = "response"
		if err == nil && status >= 200 && status < 300 {
			observe(o.Observe, ev)
			res.Attempts = n
			res.RequestID = ev.RequestID
			return res, nil
		}
		kind := "response"
		retry := slices.Contains(o.Statuses, status)
		if err != nil {
			kind = "network"
			retry = transient(err)
			if errors.Is(err, errLarge) {
				kind = "response"
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
			retry = false
		}
		ev.Class = classify(status, err)
		observe(o.Observe, ev)
		if !safe || !retry || n == o.Attempts || !allowed(o.Allow, ev) {
			return fail(kind, ev.Class, publicCause(err))
		}
		delay, ok := o.delay(n, previous, after, time.Now())
		deadline, _ := ctx.Deadline()
		if !ok || time.Until(deadline) <= delay {
			return fail(kind, ev.Class, publicCause(err))
		}
		previous = delay
		ev.Phase = "retry"
		ev.Delay = delay
		observe(o.Observe, ev)
		select {
		case <-ctx.Done():
			return fail("network", classify(0, ctx.Err()), ctx.Err())
		case <-time.After(delay):
		}
	}
	panic("invalid client: use New")
}

var errLarge = errors.New("body limit exceeded")

func (c *Client) attempt(r *http.Request) (*Response, int, string, error) {
	ctx, cancel := context.WithTimeout(r.Context(), c.cfg.Timeout)
	defer cancel()
	res, err := c.cfg.Transport.RoundTrip(r.WithContext(ctx))
	if res != nil && res.Body != nil {
		defer res.Body.Close()
	}
	if ctx.Err() != nil {
		return nil, 0, "", ctx.Err()
	}
	if err != nil {
		return nil, 0, "", err
	}
	if res == nil || res.Body == nil {
		return nil, 0, "", errors.New("invalid response")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, res.StatusCode, res.Header.Get("Retry-After"), nil
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, c.cfg.MaxBytes+1))
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if int64(len(b)) > c.cfg.MaxBytes {
		err = errLarge
	}
	return &Response{Body: b, Header: res.Header.Clone(), Status: res.StatusCode}, res.StatusCode, "", err
}

func publicCause(err error) error {
	for _, e := range []error{context.Canceled, context.DeadlineExceeded, errLarge} {
		if errors.Is(err, e) {
			return e
		}
	}
	return nil
}
func transient(e error) bool {
	var ne net.Error
	return errors.Is(e, io.EOF) || errors.Is(e, io.ErrUnexpectedEOF) || errors.Is(e, context.DeadlineExceeded) || errors.As(e, &ne) && ne.Timeout()
}
func classify(status int, e error) string {
	switch {
	case errors.Is(e, context.Canceled):
		return "cancelled"
	case errors.Is(e, context.DeadlineExceeded) || status == 408:
		return "timeout"
	case errors.Is(e, errLarge):
		return "too-large"
	case e != nil:
		return "network"
	case status == 429:
		return "rate-limit"
	case status >= 500:
		return "server"
	case status == 401 || status == 403:
		return "authentication"
	case status == 404:
		return "not-found"
	case status == 422:
		return "validation"
	default:
		return "client"
	}
}
