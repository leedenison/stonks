package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The formats of a response date.
const (
	// formatDate is an ISO date, such as "2026-11-25".
	formatDate = "date"
	// formatEpochMS is a JSON number of milliseconds since the Unix epoch.
	formatEpochMS = "epoch_ms"
)

const msPerDay = 24 * 60 * 60 * 1000

// responseDate names one date in the body of a provider's answers.
type responseDate struct {
	// Path is a pattern for the URL path of the request. Each * matches
	// within one segment.
	Path string `json:"path"`
	// Where names query parameters the request must carry with these values.
	// It is for a provider that names the security in the query.
	Where map[string]string `json:"where"`
	// Member locates the date: member names joined by dots, with [] after a
	// name whose value is an array, as in "results[].t". A body that is an
	// array starts with [], as in "[].date".
	Member string `json:"member"`
	Format string `json:"format"`
}

// requestDate names one ISO date in the query of a request.
type requestDate struct {
	// Path is a pattern as in responseDate.
	Path  string `json:"path"`
	Param string `json:"param"`
}

// day reads an ISO date as the start of that UTC day.
type day time.Time

func (d *day) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := time.Parse(time.DateOnly, s)
	*d = day(v)
	return err
}

// utcDay is the start of the UTC day of t.
func utcDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// daysBetween is the whole days from the UTC day from to the UTC day to.
func daysBetween(from, to time.Time) int {
	return int(to.Sub(from) / (24 * time.Hour))
}

// pathPattern is what a rule's path may be: segments of literal text and *.
// path.Match reads other characters as syntax, and a pattern limited to these
// cannot be malformed.
var pathPattern = regexp.MustCompile(`^(/[^/\[\]\\?]*)+$`)

// step is one move along a member path: into the member Name, or into every
// element of an array when Each is set.
type step struct {
	Name string
	Each bool
}

// steps parses the Member of a responseDate.
func steps(member string) ([]step, error) {
	var out []step
	for _, part := range strings.Split(member, ".") {
		name, each := strings.CutSuffix(part, "[]")
		if strings.ContainsAny(name, "[]") || (name == "" && !each) {
			return nil, fmt.Errorf("member %q is not names joined by dots, with [] for an array", member)
		}
		if name != "" {
			out = append(out, step{Name: name})
		}
		if each {
			out = append(out, step{Each: true})
		}
	}
	return out, nil
}

// validate reports the first rule of h that cannot be applied.
func (h host) validate() error {
	for _, r := range h.ResponseDates {
		if !pathPattern.MatchString(r.Path) {
			return fmt.Errorf("response date path %q is not a pattern of segments and *", r.Path)
		}
		if _, err := steps(r.Member); err != nil {
			return err
		}
		if r.Format != formatDate && r.Format != formatEpochMS {
			return fmt.Errorf("response date format %q is neither %s nor %s", r.Format, formatDate, formatEpochMS)
		}
	}
	for _, r := range h.RequestDates {
		if !pathPattern.MatchString(r.Path) {
			return fmt.Errorf("request date path %q is not a pattern of segments and *", r.Path)
		}
		if r.Param == "" {
			return fmt.Errorf("request date on %s names no query parameter", r.Path)
		}
	}
	return nil
}

// matches reports whether pattern covers the URL path p. The pattern has
// passed validate, so path.Match cannot fail.
func matches(pattern, p string) bool {
	ok, _ := path.Match(pattern, p)
	return ok
}

// unshift moves each request date of rules in u back by days, the days since
// the anchor day. A recording therefore holds the request as of the anchor
// day, whenever it was made, and the e2e suite moves its own dates forward
// by the same days.
func unshift(u *url.URL, rules []requestDate, days int) {
	if days == 0 {
		return
	}
	for _, r := range rules {
		if !matches(r.Path, u.Path) {
			continue
		}
		q := u.Query()
		d, err := time.Parse(time.DateOnly, q.Get(r.Param))
		if err != nil {
			continue
		}
		q.Set(r.Param, d.AddDate(0, 0, -days).Format(time.DateOnly))
		u.RawQuery = q.Encode()
	}
}

// dated moves the response dates of rules forward in what next answers. Each
// answer moves by the days from its own recording to start, so a series that
// ended the day before it was recorded ends the day before start. An answer
// recorded today moves by nothing, so a recording appends on any day. The
// day of a recording is the Date header of its response, the only record of
// it that a cassette keeps.
type dated struct {
	rules []responseDate
	start time.Time
	next  http.RoundTripper
}

func (d dated) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := d.next.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	var rules []responseDate
	for _, r := range d.rules {
		if matches(r.Path, req.URL.Path) && carries(req.URL.Query(), r.Where) {
			rules = append(rules, r)
		}
	}
	if len(rules) == 0 {
		return resp, nil
	}
	body, err := io.ReadAll(resp.Body)
	if cerr := resp.Body.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	moved, err := d.move(body, rules, resp.Header.Get("Date"))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", req.URL.Path, err)
	}
	// The recorder hands out the header map its cassette holds, so the
	// length is restated on a copy.
	resp.Header = resp.Header.Clone()
	resp.Header.Set("Content-Length", strconv.Itoa(len(moved)))
	resp.ContentLength = int64(len(moved))
	resp.Body = io.NopCloser(bytes.NewReader(moved))
	return resp, nil
}

// carries reports whether q holds every parameter of where at its value.
func carries(q url.Values, where map[string]string) bool {
	for k, v := range where {
		if q.Get(k) != v {
			return false
		}
	}
	return true
}

// move returns body with the dates of rules moved forward to the start day.
// It returns body as it is when the body is not JSON or holds none of the
// dates. It fails when a date is there to move and recorded states no day.
func (d dated) move(body []byte, rules []responseDate, recorded string) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return body, nil
	}
	at, dateErr := http.ParseTime(recorded)
	// An answer recorded after the proxy started is fresh, and stays as sent.
	days := max(daysBetween(utcDay(at), d.start), 0)

	found := false
	for _, r := range rules {
		to, err := steps(r.Member)
		if err != nil {
			return nil, err
		}
		v = each(v, to, func(leaf any) any {
			out, ok := shift(leaf, r.Format, days)
			found = found || ok
			return out
		})
	}
	switch {
	case !found:
		return body, nil
	case dateErr != nil:
		return nil, errors.New("the answer holds a date to move and no Date header states its recording day")
	case days == 0:
		return body, nil
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// each replaces every value that path reaches in v with what f returns for
// it, and returns v. A value of another shape than path expects is left.
func each(v any, path []step, f func(any) any) any {
	if len(path) == 0 {
		return f(v)
	}
	switch s := path[0]; {
	case s.Each:
		if arr, ok := v.([]any); ok {
			for i := range arr {
				arr[i] = each(arr[i], path[1:], f)
			}
		}
	default:
		if obj, ok := v.(map[string]any); ok {
			if m, ok := obj[s.Name]; ok {
				obj[s.Name] = each(m, path[1:], f)
			}
		}
	}
	return v
}

// shift returns the date v moved forward by days, and whether v is a date in
// format.
func shift(v any, format string, days int) (any, bool) {
	switch format {
	case formatDate:
		s, ok := v.(string)
		if !ok {
			return v, false
		}
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			return v, false
		}
		return d.AddDate(0, 0, days).Format(time.DateOnly), true
	case formatEpochMS:
		n, ok := v.(json.Number)
		if !ok {
			return v, false
		}
		ms, err := n.Int64()
		if err != nil {
			return v, false
		}
		return json.Number(strconv.FormatInt(ms+int64(days)*msPerDay, 10)), true
	}
	return v, false
}
