package resilienthttp

import (
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (o Options) delay(n int, previous time.Duration, header string, now time.Time) (time.Duration, bool) {
	d := o.InitialDelay
	switch o.Backoff {
	case "linear":
		d = min(o.MaxDelay, d*time.Duration(n))
	case "exponential":
		for i := 1; i < n && d < o.MaxDelay; i++ {
			d = min(o.MaxDelay, d*2)
		}
	}
	switch o.Jitter {
	case "full":
		d = rand.N(d + 1)
	case "equal":
		d = d/2 + rand.N(d-d/2+1)
	case "decorrelated":
		upper := min(o.MaxDelay, 3*max(o.InitialDelay, previous))
		d = o.InitialDelay + rand.N(upper-o.InitialDelay+1)
	}
	header = strings.TrimSpace(header)
	if header == "" {
		return d, true
	}
	var wait time.Duration
	if t, err := http.ParseTime(header); err == nil {
		wait = t.Sub(now)
	} else {
		seconds, err := strconv.ParseUint(header, 10, 32)
		if err != nil || seconds > 86400 {
			return 0, false
		}
		wait = time.Duration(seconds) * time.Second
	}
	return max(d, wait), wait <= o.MaxRetryAfter
}
