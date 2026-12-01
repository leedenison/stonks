package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/require"
	"gopkg.in/dnaeon/go-vcr.v4/pkg/cassette"
)

const (
	barsHost = "bars.vcr"
	// The bars of path A are answered on dayA and those of path B on dayB. A
	// test pins both, and its own start day, so nothing follows the wall
	// clock.
	dayA = "Thu, 26 Nov 2026 19:00:00 GMT"
	dayB = "Tue, 01 Dec 2026 02:00:00 GMT"
)

// on is the instant of an ISO date.
func on(t *testing.T, day string) time.Time {
	t.Helper()
	v, err := time.Parse(time.DateOnly, day)
	require.NoError(t, err)
	return v
}

// bars is a provider of dated answers that counts its calls.
//
//	/eod/A, /eod/B    ISO dated bars, answered on dayA and dayB
//	/aggs/A           epoch millisecond bars, answered on dayA
//	/eod/UNDATED      ISO dated bars whose answer has no Date header
//	/eod/GONE         a 404 with no Date header
//	/eod/EMPTY        a 200 that lacks the dated member, with no Date header
//	/splits           an ISO dated split of the ticker in the query
//	/lookup/{ticker}  the date parameter it was asked for, of the two it knows
func bars(t *testing.T, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Date", dayA)
		body := ""
		switch r.URL.Path {
		case "/eod/A":
			body = `[{"date":"2026-11-24","close":1.50},{"date":"2026-11-25","close":2}]`
		case "/eod/B":
			w.Header().Set("Date", dayB)
			body = `[{"date":"2026-11-30","close":3}]`
		case "/aggs/A":
			body = `{"results":[{"t":1795496400000,"c":1.50},{"t":1795582800000,"c":2}],"status":"OK"}`
		case "/eod/UNDATED":
			w.Header()["Date"] = nil
			body = `[{"date":"2026-11-25","close":2}]`
		case "/eod/GONE":
			w.Header()["Date"] = nil
			http.Error(w, "Symbol not found", http.StatusNotFound)
			return
		case "/eod/EMPTY":
			w.Header()["Date"] = nil
			body = `{"status":"OK"}`
		case "/splits":
			ticker := "WMT"
			if r.URL.Query().Get("ticker") == "COST" {
				ticker = "COST"
			}
			body = `{"results":[{"execution_date":"2024-06-10","ticker":"` + ticker + `"}]}`
		default:
			switch r.URL.Query().Get("date") {
			case "2026-10-05":
				body = `{"asked":"2026-10-05"}`
			case "2026-10-08":
				body = `{"asked":"2026-10-08"}`
			default:
				http.Error(w, "date", http.StatusBadRequest)
				return
			}
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// barsConfig is a hosts file for bars at up, with every kind of date rule.
func barsConfig(up, dir string) config {
	return config{
		Anchor: day(time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)),
		Hosts: map[string]host{barsHost: {
			Upstream: up,
			Recorded: filepath.Join(dir, "recorded.yaml"),
			ResponseDates: []responseDate{
				{Path: "/eod/*", Member: "[].date", Format: formatDate},
				{Path: "/aggs/*", Member: "results[].t", Format: formatEpochMS},
				{Path: "/splits", Where: map[string]string{"ticker": "COST"}, Member: "results[].execution_date", Format: formatDate},
			},
			RequestDates: []requestDate{{Path: "/lookup/COST", Param: "date"}},
		}},
	}
}

// get sends a GET as the stack would, to hostname, and returns the response
// with its body read.
func get(t *testing.T, srv *httptest.Server, hostname, path string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	require.NoError(t, err)
	req.Host = hostname + ":8080"
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	text, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	return resp, string(text)
}

// TestResponseDatesFollowTheirRecording records each path on the day its
// answer states, then replays them all on 2026-12-06.
func TestResponseDatesFollowTheirRecording(t *testing.T) {
	var calls atomic.Int32
	cfg := barsConfig(bars(t, &calls).URL, t.TempDir())
	paths := []string{"/eod/A", "/aggs/A", "/eod/UNDATED", "/eod/GONE", "/eod/EMPTY", "/splits?ticker=COST", "/splits?ticker=WMT"}

	recordOn(t, cfg, on(t, "2026-11-26"), func(srv *httptest.Server) {
		for _, p := range paths {
			get(t, srv, barsHost, p)
		}
		if _, body := get(t, srv, barsHost, "/eod/A"); !strings.Contains(body, `"2026-11-25"`) {
			t.Errorf("answer on its recording day = %s, want it as sent", body)
		}
	})
	recordOn(t, cfg, on(t, "2026-12-01"), func(srv *httptest.Server) {
		get(t, srv, barsHost, "/eod/B")
	})

	replay := serveOn(t, "replay", cfg, on(t, "2026-12-06"))
	tests := []struct {
		name string
		path string
		code int
		want string
	}{
		{name: "an ISO date moves by the ten days since dayA", path: "/eod/A", code: http.StatusOK, want: `[{"close":1.50,"date":"2026-12-04"},{"close":2,"date":"2026-12-05"}]`},
		{name: "an epoch date moves by the same days", path: "/aggs/A", code: http.StatusOK, want: `{"results":[{"c":1.50,"t":1796360400000},{"c":2,"t":1796446800000}],"status":"OK"}`},
		{name: "a later recording moves by its own five days", path: "/eod/B", code: http.StatusOK, want: `[{"close":3,"date":"2026-12-05"}]`},
		{name: "a rule moves the answer its where names", path: "/splits?ticker=COST", code: http.StatusOK, want: `{"results":[{"execution_date":"2024-06-20","ticker":"COST"}]}`},
		{name: "and leaves the answer for another value", path: "/splits?ticker=WMT", code: http.StatusOK, want: `{"results":[{"execution_date":"2024-06-10","ticker":"WMT"}]}`},
		{name: "a refusal passes without a Date header", path: "/eod/GONE", code: http.StatusNotFound, want: "Symbol not found\n"},
		{name: "a body without the member passes without a Date header", path: "/eod/EMPTY", code: http.StatusOK, want: `{"status":"OK"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := get(t, replay, barsHost, tc.path)
			if resp.StatusCode != tc.code || body != tc.want {
				t.Errorf("GET %s = %d %s, want %d %s", tc.path, resp.StatusCode, body, tc.code, tc.want)
			}
			if resp.ContentLength != int64(len(body)) {
				t.Errorf("GET %s Content-Length = %d, want %d, the length of the moved body", tc.path, resp.ContentLength, len(body))
			}
		})
	}

	resp, body := get(t, replay, barsHost, "/eod/UNDATED")
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, "Date header") {
		t.Errorf("a dated answer without a Date header = %d %s, want a 502 naming the header", resp.StatusCode, body)
	}
}

// TestRecordReplaysMovedAndSavesAsSent checks that a recording run on a later
// day answers what the cassette holds moved, and writes the cassette back
// unchanged.
func TestRecordReplaysMovedAndSavesAsSent(t *testing.T) {
	var calls atomic.Int32
	cfg := barsConfig(bars(t, &calls).URL, t.TempDir())
	recordOn(t, cfg, on(t, "2026-11-26"), func(srv *httptest.Server) {
		get(t, srv, barsHost, "/eod/A")
	})
	recorded := cfg.Hosts[barsHost].Recorded
	saved := read(t, recorded)
	if !strings.Contains(saved, "2026-11-25") {
		t.Fatalf("recording does not hold the bar as sent:\n%s", saved)
	}

	recordOn(t, cfg, on(t, "2026-12-06"), func(srv *httptest.Server) {
		if _, body := get(t, srv, barsHost, "/eod/A"); !strings.Contains(body, `"2026-12-05"`) {
			t.Errorf("replayed while recording = %s, want the last bar on 2026-12-05", body)
		}
	})
	if calls.Load() != 1 {
		t.Errorf("upstream calls = %d, want 1: the second run replays", calls.Load())
	}
	if got := read(t, recorded); got != saved {
		t.Errorf("recording changed after a run that only replayed it:\n%s\nwant:\n%s", got, saved)
	}
}

// TestRequestDatesFollowTheAnchor records a lookup three days after the
// anchor day and replays it ten days after.
func TestRequestDatesFollowTheAnchor(t *testing.T) {
	var calls atomic.Int32
	cfg := barsConfig(bars(t, &calls).URL, t.TempDir())

	recordOn(t, cfg, on(t, "2026-11-29"), func(srv *httptest.Server) {
		if _, body := get(t, srv, barsHost, "/lookup/COST?date=2026-10-08"); body != `{"asked":"2026-10-05"}` {
			t.Errorf("named path forwarded %s, want the date as of the anchor day, 2026-10-05", body)
		}
		if _, body := get(t, srv, barsHost, "/lookup/META?date=2026-10-08"); body != `{"asked":"2026-10-08"}` {
			t.Errorf("another path forwarded %s, want the date as sent", body)
		}
	})
	if saved := read(t, cfg.Hosts[barsHost].Recorded); !strings.Contains(saved, "/lookup/COST?date=2026-10-05") {
		t.Errorf("recording does not hold the lookup as of the anchor day:\n%s", saved)
	}

	replay := serveOn(t, "replay", cfg, on(t, "2026-12-06"))
	tests := []struct {
		name string
		path string
		code int
	}{
		{name: "the named path matches ten days on", path: "/lookup/COST?date=2026-10-15", code: http.StatusOK},
		{name: "the named path as recorded no longer matches", path: "/lookup/COST?date=2026-10-08", code: http.StatusBadGateway},
		{name: "another path matches as sent", path: "/lookup/META?date=2026-10-08", code: http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if resp, body := get(t, replay, barsHost, tc.path); resp.StatusCode != tc.code {
				t.Errorf("GET %s = %d %s, want %d", tc.path, resp.StatusCode, body, tc.code)
			}
		})
	}
}

// TestAnchor checks the days the suite reads, and that a proxy started
// before its anchor day is refused.
func TestAnchor(t *testing.T) {
	cfg := config{Anchor: day(on(t, "2026-11-26"))}
	srv := serveOn(t, "replay", cfg, time.Date(2026, 12, 1, 23, 59, 0, 0, time.UTC))
	resp, body := get(t, srv, "any.vcr", "/anchor")
	if want := `{"anchor":"2026-11-26","today":"2026-12-01"}` + "\n"; resp.StatusCode != http.StatusOK || body != want {
		t.Errorf("GET /anchor = %d %s, want 200 %s", resp.StatusCode, body, want)
	}

	if _, err := newProxy("replay", cfg, func() time.Time { return on(t, "2026-11-25") }, nil); err == nil || !strings.Contains(err.Error(), "2026-11-26") {
		t.Errorf("newProxy() the day before the anchor day: error = %v, want one naming the anchor day", err)
	}
}

// TestLoadRefusesDateRules checks each way a date rule can be unusable.
func TestLoadRefusesDateRules(t *testing.T) {
	tests := []struct {
		name string
		file string
		want string
	}{
		{name: "no anchor", file: `{"hosts": {}}`, want: "anchor"},
		{name: "anchor that is not a date", file: `{"anchor": "26 Nov", "hosts": {}}`, want: "26 Nov"},
		{name: "unknown format", file: `{"anchor": "2026-11-26", "hosts": {"p.vcr": {"recorded": "r.yaml", "response_dates": [{"path": "/a", "member": "t", "format": "epoch_s"}]}}}`, want: "epoch_s"},
		{name: "member with an index", file: `{"anchor": "2026-11-26", "hosts": {"p.vcr": {"recorded": "r.yaml", "response_dates": [{"path": "/a", "member": "results[0].t", "format": "date"}]}}}`, want: "results[0].t"},
		{name: "empty member", file: `{"anchor": "2026-11-26", "hosts": {"p.vcr": {"recorded": "r.yaml", "response_dates": [{"path": "/a", "member": "", "format": "date"}]}}}`, want: "member"},
		{name: "response path with a class", file: `{"anchor": "2026-11-26", "hosts": {"p.vcr": {"recorded": "r.yaml", "response_dates": [{"path": "/a/[b", "member": "t", "format": "date"}]}}}`, want: "/a/[b"},
		{name: "request path without a slash", file: `{"anchor": "2026-11-26", "hosts": {"p.vcr": {"recorded": "r.yaml", "request_dates": [{"path": "a", "param": "date"}]}}}`, want: `"a"`},
		{name: "request date without a parameter", file: `{"anchor": "2026-11-26", "hosts": {"p.vcr": {"recorded": "r.yaml", "request_dates": [{"path": "/a"}]}}}`, want: "parameter"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "hosts.json")
			require.NoError(t, os.WriteFile(path, []byte(tc.file), 0o600))
			if _, err := load(path); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("load(%s) error = %v, want one naming %s", tc.file, err, tc.want)
			}
		})
	}
}

// lastDay is the latest date that rule names in body.
func lastDay(t *testing.T, rule responseDate, body string) time.Time {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(body))
	dec.UseNumber()
	var v any
	require.NoError(t, dec.Decode(&v))
	to, err := steps(rule.Member)
	require.NoError(t, err)
	var last time.Time
	each(v, to, func(leaf any) any {
		var d time.Time
		switch leaf := leaf.(type) {
		case string:
			d, err = time.Parse(time.DateOnly, leaf)
			require.NoError(t, err)
		case json.Number:
			ms, err := leaf.Int64()
			require.NoError(t, err)
			d = utcDay(time.UnixMilli(ms))
		}
		if d.After(last) {
			last = d
		}
		return leaf
	})
	return last
}

// relative lists, for each host, the rules that move the dates of a security
// that a relative spec states. Bars are left out, since they move for every
// security. Massive knows COST by its ticker and, for identifier events, by
// its composite FIGI.
var relative = map[string]host{
	"massive.vcr": {
		ResponseDates: []responseDate{
			{Path: "/vX/reference/tickers/BBG000F6H8W8/events", Member: "results.events[].date", Format: formatDate},
			{Path: "/stocks/v1/splits", Where: map[string]string{"ticker": "COST"}, Member: "results[].execution_date", Format: formatDate},
		},
		RequestDates: []requestDate{{Path: "/v3/reference/tickers/COST", Param: "date"}},
	},
}

// everySecurity lists, for each host, the rules that move the bars of every
// security.
var everySecurity = map[string][]responseDate{
	"massive.vcr": {{Path: "/v2/aggs/ticker/*/range/*/*/*/*", Member: "results[].t", Format: formatEpochMS}},
	"eodhd.vcr":   {{Path: "/api/eod/*", Member: "[].date", Format: formatDate}},
}

// TestShippedRulesNameRelativeSecurities checks that the hosts file moves the
// bars of every security and, beyond them, only the dates of a security that
// a relative spec states. A rule for any other security would move a date
// under an absolute spec.
func TestShippedRulesNameRelativeSecurities(t *testing.T) {
	cfg, err := load(shipped)
	require.NoError(t, err)
	for name, h := range cfg.Hosts {
		want := append(slices.Clone(everySecurity[name]), relative[name].ResponseDates...)
		if diff := cmp.Diff(want, h.ResponseDates, cmpopts.EquateEmpty()); diff != "" {
			t.Errorf("%s response dates (-want +got):\n%s", name, diff)
		}
		if diff := cmp.Diff(relative[name].RequestDates, h.RequestDates, cmpopts.EquateEmpty()); diff != "" {
			t.Errorf("%s request dates (-want +got):\n%s", name, diff)
		}
	}
}

// TestShippedRequestDates replays each recorded request that a request rule
// names. It sends the request five days after the anchor day, with its date
// moved as a relative spec moves it. A rule that matches no recorded request
// fails.
func TestShippedRequestDates(t *testing.T) {
	cfg, err := load(shipped)
	require.NoError(t, err)
	srv := serveOn(t, "replay", cfg, time.Time(cfg.Anchor).AddDate(0, 0, 5))
	for name, h := range cfg.Hosts {
		c, err := cassette.Load(strings.TrimSuffix(h.Recorded, ".yaml"))
		require.NoError(t, err)
		for _, rule := range h.RequestDates {
			asked := 0
			for _, i := range c.Interactions {
				u, err := url.Parse(i.Request.URL)
				require.NoError(t, err)
				q := u.Query()
				d, err := time.Parse(time.DateOnly, q.Get(rule.Param))
				if err != nil || !matches(rule.Path, u.Path) {
					continue
				}
				asked++
				q.Set(rule.Param, d.AddDate(0, 0, 5).Format(time.DateOnly))
				u.RawQuery = q.Encode()
				if resp, body := get(t, srv, name, u.RequestURI()); resp.StatusCode != i.Response.Code {
					t.Errorf("GET %s %s = %d %s, want the recorded %d", name, u.RequestURI(), resp.StatusCode, body, i.Response.Code)
				}
			}
			if asked == 0 {
				t.Errorf("%s: no recorded request carries %s on %s", name, rule.Param, rule.Path)
			}
		}
	}
}

// TestShippedResponseDates replays every dated answer in the e2e stack's
// cassettes on the anchor day and on two later days, the second across a
// year end and the leap day of 2028. Each series must end as many days
// before the start day as it ended before the day of its recording. Each
// rule of the hosts file must name at least one recorded answer.
func TestShippedResponseDates(t *testing.T) {
	cfg, err := load(shipped)
	require.NoError(t, err)
	anchor := time.Time(cfg.Anchor)

	for _, days := range []int{0, 5, 500} {
		start := anchor.AddDate(0, 0, days)
		t.Run(start.Format(time.DateOnly), func(t *testing.T) {
			srv := serveOn(t, "replay", cfg, start)
			for name, h := range cfg.Hosts {
				c, err := cassette.Load(strings.TrimSuffix(h.Recorded, ".yaml"))
				require.NoError(t, err)
				for _, rule := range h.ResponseDates {
					answers := 0
					for _, i := range c.Interactions {
						u, err := url.Parse(i.Request.URL)
						require.NoError(t, err)
						if i.Response.Code != http.StatusOK || !matches(rule.Path, u.Path) || !carries(u.Query(), rule.Where) {
							continue
						}
						recorded, err := http.ParseTime(i.Response.Headers.Get("Date"))
						require.NoError(t, err)
						answers++
						sent := lastDay(t, rule, i.Response.Body)
						if sent.IsZero() {
							continue
						}
						resp, body := get(t, srv, name, u.RequestURI())
						if resp.StatusCode != http.StatusOK {
							t.Fatalf("GET %s %s = %d %s", name, u.RequestURI(), resp.StatusCode, body)
						}
						lag := daysBetween(sent, utcDay(recorded))
						if got := daysBetween(lastDay(t, rule, body), start); got != lag {
							t.Errorf("%s %s ends %d days before %s, want %d as when it was recorded", name, u.Path, got, start.Format(time.DateOnly), lag)
						}
					}
					if answers == 0 {
						t.Errorf("%s: no recorded answer on %s", name, rule.Path)
					}
				}
			}
		})
	}
}
