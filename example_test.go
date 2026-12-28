package resilienthttp_test

import (
	"fmt"
	rh "github.com/valianx/resilient-http-go"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"
)

func ExampleClient_Do() {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	client, err := rh.New(rh.Options{Attempts: 2, InitialDelay: time.Millisecond})
	if err != nil {
		panic(err)
	}
	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		panic(err)
	}
	res, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	fmt.Println(res.Status, res.Attempts)
	// Output: 200 2
}
